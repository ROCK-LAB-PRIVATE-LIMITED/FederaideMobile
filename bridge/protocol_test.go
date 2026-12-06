package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/memory"
)

func TestBridgeRequiresKeystorePasswordForEveryAction(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		memory.SetLocalEmbeddingsDisabled(false)
	})

	start := func() (*json.Encoder, *json.Decoder, func()) {
		t.Helper()
		input, client := io.Pipe()
		output, server := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer input.Close()
			defer server.Close()
			done <- serve(t.Context(), input, server)
		}()
		decoder := json.NewDecoder(output)
		var ready event
		if err := decoder.Decode(&ready); err != nil || ready["type"] != "ready" || ready["status"] != nil {
			t.Fatalf("expected a version-only announcement, got %v (%v)", ready, err)
		}
		return json.NewEncoder(client), decoder, func() {
			t.Helper()
			_ = client.Close()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			_ = output.Close()
		}
	}
	send := func(encoder *json.Encoder, decoder *json.Decoder, req request, code string) {
		t.Helper()
		req.ID = "test"
		if err := encoder.Encode(req); err != nil {
			t.Fatal(err)
		}
		for {
			var message event
			if err := decoder.Decode(&message); err != nil {
				t.Fatal(err)
			}
			if message["type"] != "response" {
				continue
			}
			if message["id"] != req.ID || message["ok"] != (code == "") || (code != "" && message["code"] != code) {
				t.Fatalf("%s: unexpected result %v, expected code %q", req.Action, message, code)
			}
			return
		}
	}

	encoder, decoder, stop := start()
	send(encoder, decoder, request{Action: "get_status"}, "authentication_required")
	send(encoder, decoder, request{Action: "terminal_open", Cols: 80, Rows: 24}, "authentication_required")
	send(encoder, decoder, request{Action: "input", Password: "wrong", Text: "hello"}, "authentication_required")
	if _, err := os.Stat(filepath.Join(home, ".fedlite")); !os.IsNotExist(err) {
		t.Fatalf("locked bridge created state: %v", err)
	}
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "test-password"}, "keyring_uninitialized")
	send(encoder, decoder, request{Action: "keyring_initialize", Password: "test-password"}, "")
	send(encoder, decoder, request{Action: "get_status"}, "authentication_required")
	send(encoder, decoder, request{Action: "set_mode", Password: "wrong", Mode: "EXECUTE"}, "authentication_failed")
	send(encoder, decoder, request{Action: "get_status", Password: "test-password"}, "")
	send(encoder, decoder, request{Action: "set_ui_language", Password: "test-password", Value: "bn"}, "")
	send(encoder, decoder, request{Action: "set_ui_language", Password: "test-password", Value: "invalid"}, "invalid_ui_language")
	if settings := config.LoadGlobalSettings(); settings.UILanguage != "bn" {
		t.Fatalf("language preference changed unexpectedly: %q", settings.UILanguage)
	}
	send(encoder, decoder, request{Action: "get_current_chat", Password: "test-password"}, "")
	send(encoder, decoder, request{Action: "save_agent_data", Password: "test-password", IsNew: true,
		Agent: json.RawMessage(`{"name":"OAuthTest","model":"test-model","base_url":"https://chatgpt.com/backend-api/codex","api_key":"CHATGPT_OAUTH_ACTIVE"}`)}, "")

	stop()

	readKeys := func() *config.Keystore {
		t.Helper()
		keys := config.NewKeystore(config.NewPaths(""), false)
		if err := keys.Unlock("test-password"); err != nil {
			t.Fatal(err)
		}
		return keys
	}
	keys := readKeys()
	if keys.GetAgentAPIKey("OAuthTest", false) != llm.ChatGPTOAuthMarkerKey {
		t.Fatal("OAuth marker missing after saving agent")
	}
	if err := keys.SetAgentAPIKey("OAuthTest", false, ""); err != nil {
		t.Fatal(err)
	}

	encoder, decoder, stop = start()
	send(encoder, decoder, request{Action: "keyring_initialize", Password: "replacement"}, "keyring_exists")
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "wrong"}, "authentication_failed")
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "test-password"}, "")
	stop()
	if readKeys().GetAgentAPIKey("OAuthTest", false) != llm.ChatGPTOAuthMarkerKey {
		t.Fatal("unlock did not repair existing OAuth agent")
	}

}
