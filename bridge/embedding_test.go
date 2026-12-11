package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
)

type testHTTPTransport func(*http.Request) (*http.Response, error)

func (f testHTTPTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestEmbeddingCommandsAndSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("local")
	t.Cleanup(func() {
		config.SetDefaultEmbeddingProvider("")
		config.SetDisableOSKeychain(false)
	})
	events := make(chan event, 64)
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(msg event) { events <- msg }}}
	send := func(req request) event {
		t.Helper()
		req.Password = "test-password"
		return b.handle(req)
	}
	ok := func(req request) event {
		t.Helper()
		result := send(req)
		if result["ok"] != true {
			t.Fatalf("%s failed: %v", req.Action, result)
		}
		return result
	}
	wait := func(done <-chan struct{}) []event {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("operation did not finish")
		}
		var messages []event
		for {
			select {
			case msg := <-events:
				messages = append(messages, msg)
			default:
				return messages
			}
		}
	}
	hasEvent := func(messages []event, kind, key string, value any) bool {
		t.Helper()
		for _, msg := range messages {
			if msg["type"] == kind && msg[key] == value {
				return true
			}
		}
		return false
	}
	ok(request{Action: "keyring_initialize"})
	t.Cleanup(func() {
		_ = b.engine.Close()
		_ = b.lock.Close()
	})
	status := b.engine.Memory.DiagnosticStatus()
	if status.ResolvedProvider != "local" || status.Model != "sentence-transformers/all-MiniLM-L6-v2" || !status.Ready {
		t.Fatalf("unexpected embedding defaults: %+v", status)
	}

	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = testHTTPTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "huggingface.co":
			if !strings.Contains(req.URL.Path, status.Model+"/resolve/main/") {
				t.Errorf("unexpected model download URL %s", req.URL)
			}
			return &http.Response{StatusCode: 503, Status: "503 unavailable", Body: io.NopCloser(strings.NewReader(""))}, nil
		case "embedding-fixture.invalid":
			if req.URL.Path != "/v1/embeddings" || req.Header.Get("Authorization") != "Bearer test-embedding-key" {
				t.Error("embedding provider did not receive its configured endpoint or key")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
				`{"data":[{"index":0,"embedding":[1.0,0.5,0.25]}]}`))}, nil
		default:
			t.Errorf("unexpected network request to %s", req.URL)
			return nil, io.EOF
		}
	})
	ok(request{Action: "download_embedding"})
	messages := wait(b.embeddingDone)
	if !hasEvent(messages, "embedding_download", "file", "config.json") ||
		!hasEvent(messages, "embedding_download", "code", "embedding_download_failed") ||
		!hasEvent(messages, "embedding_prepare", "active", false) {
		t.Fatalf("download failure did not emit transfer and completion events: %v", messages)
	}

	if invalid := send(request{Action: "save_global_settings", Settings: json.RawMessage(`{"embedding_base_url":"https://token@example.com"}`)}); invalid["code"] != "invalid_embedding_url" {
		t.Fatalf("accepted a credential-bearing endpoint: %v", invalid)
	}
	settings, err := json.Marshal(map[string]string{"embedding_provider": "openai", "embedding_model": "fixture", "embedding_base_url": "https://embedding-fixture.invalid/v1"})
	if err != nil {
		t.Fatal(err)
	}
	ok(request{Action: "save_global_settings", Settings: settings})
	ok(request{Action: "save_embedding_key", Text: "test-embedding-key"})
	keyStatus := ok(request{Action: "get_embedding_key_status"})
	if keyStatus["has_key"] != true || len(keyStatus) != 2 {
		t.Fatalf("unexpected key status: %v", keyStatus)
	}
	dir := b.engine.Paths.SessionsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sess_saved_Rita.json")
	if err := os.WriteFile(path, []byte(`[{"role":"human","content":"The observatory has a blue roof."}]`), 0600); err != nil {
		t.Fatal(err)
	}
	ok(request{Action: "reindex_memory", Operation: "fresh"})
	messages = wait(b.reindexDone)
	if !hasEvent(messages, "tool_wait", "kind", "reindex") || !hasEvent(messages, "tool_result", "tool_name", "reindex_memory") {
		t.Fatalf("reindex did not report progress and success: %v", messages)
	}
	matches, err := b.engine.Memory.Search(t.Context(), "Rita", "What color is the observatory?", 1, "", nil)
	if err != nil || len(matches) != 1 || !strings.Contains(matches[0].Text, "blue roof") {
		t.Fatalf("semantic search did not find the indexed chat: %+v, %v", matches, err)
	}

	ok(request{Action: "compress"})
	messages = wait(b.compressDone)
	if !hasEvent(messages, "compression", "active", true) || !hasEvent(messages, "compression", "active", false) ||
		!hasEvent(messages, "log", "agent", b.engine.ActiveAgent().Name) {
		t.Fatalf("compression did not run through Fedlite and report activity: %v", messages)
	}
}
