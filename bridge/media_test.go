package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/tools"
)

func TestChatMediaReadsWorkspaceImagesAndRejectsOutsideFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	work := filepath.Join(dir, "workspace")
	if err := os.Mkdir(work, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(work, "image.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	paths := config.NewPaths(work)
	b := bridge{engine: &orchestrator.Orchestrator{Paths: paths}}
	success := b.chatMedia(request{Path: "image.png", Value: "asset", Workspace: work})
	if success["ok"] != true || success["value"] != "asset" || !strings.HasPrefix(success["data"].(string), "data:image/png;base64,") {
		t.Fatalf("workspace image was not returned: %v", success)
	}
	if failure := b.chatMedia(request{Path: "image.png", Workspace: dir}); failure["ok"] != false {
		t.Fatalf("stale workspace accepted: %v", failure)
	}
	outside := filepath.Join(dir, "outside.png")
	if err := os.Rename(filepath.Join(work, "image.png"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "image.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := chatMediaPath(work, "image.png", false); err == nil {
		t.Fatal("path outside the workspace accepted")
	}
}

func TestFedliteCountdownHooksEmitDeadlines(t *testing.T) {
	var events []event
	hooks := bridgeHooks{ctx: context.Background(), emit: func(msg event) { events = append(events, msg) }}
	hooks.OnLog("Rita", "[TERM_WAIT] 30")
	hooks.OnLog("Rita", "Throttling search to prevent abuse (sleeping 7s)")
	hooks.OnLog("Rita", "Searching for: test")
	retry := &react.ProviderRetry{Agent: "Rita", Reason: "rate limit", Deadline: time.Now().Add(time.Minute), Attempt: 2, Total: 3}
	b, _ := automationTestBridge(t)
	hooks.scopeSession = b.engine.Sessions.CurrentSessionID
	scoped := react.ScopeHooks(&hooks, b.engine.Sessions.Scope()).(interface {
		OnProviderRetry(*react.ProviderRetry, bool)
		OnAgentActivity(string, string)
	})
	scoped.OnProviderRetry(retry, true)
	scoped.OnProviderRetry(retry, false)
	scoped.OnAgentActivity("Rita", "compression")
	scoped.OnAgentActivity("Rita", "")
	if len(events) != 8 || events[6]["type"] != "agent_activity" || events[6]["phase"] != "compression" || events[7]["phase"] != "" {
		t.Fatalf("activity: %v", events)
	}
	if events[0]["type"] != "tool_wait" || events[0]["kind"] != "terminal" || events[0]["deadline"].(int64) <= time.Now().UnixMilli() {
		t.Fatalf("terminal wait: %v", events[0])
	}
	if events[1]["tool_name"] != "search_web" || events[2]["deadline"] != 0 {
		t.Fatalf("search cooldown: %v", events[1:3])
	}
	if events[4]["retry_id"] != events[5]["retry_id"] || events[4]["waiting"] != true || events[5]["waiting"] != false {
		t.Fatalf("retry lifecycle: %v", events[4:])
	}
}

func TestChatMediaRoutesPDFAndRendersWithFedliteWorker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	const name = "Report #1.pdf"
	content := strings.Repeat("বাংলা পাঠ · हिन्दी पाठ · $\\frac{a}{b}$ and $\\sqrt{x}$.\n\n", 72)
	tools.RenderMarkdownToPDF(t.Context(), work, content, "", name, "", []string{"bn", "hi"}, nil)
	canonical, err := filepath.EvalSymlinks(filepath.Join(work, name))
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(pdf, []byte("/Subtype /Type3")) < 2 {
		t.Fatal("multilingual PDF is missing its embedded fonts")
	}
	paths := config.NewPaths(work)
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: paths}}
	native := b.chatMedia(request{Path: name, Operation: "pdf", Workspace: work, Value: "native"})
	if native["ok"] != true || native["pdf_path"] != canonical || native["page"] != 0 {
		t.Fatalf("native PDF route: %v", native)
	}
	recovered := b.chatMedia(request{Path: name, Operation: "pdf_recovery", Workspace: work, Page: 1, Value: "recovery"})
	if recovered["ok"] != true || recovered["value"] != "recovery" ||
		!strings.HasPrefix(recovered["data"].(string), "data:image/png;base64,") {
		t.Fatalf("bridge PDF recovery: %v", recovered)
	}
	output := t.TempDir()
	if code := tools.RunPDFRenderWorker([]string{canonical, output, "200", "12000000", "2", "2", "1", "1", output}); code != 0 {
		t.Fatalf("Fedlite PDF worker failed: %d", code)
	}
	page, err := os.Open(filepath.Join(output, "page-0002.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	image, err := png.Decode(page)
	if err != nil {
		t.Fatal(err)
	}
	ink := false
	for y := 0; y < image.Bounds().Dy() && !ink; y++ {
		for x := 0; x < image.Bounds().Dx(); x++ {
			r, _, _, _ := image.At(x, y).RGBA()
			if r < 0xaaa0 {
				ink = true
				break
			}
		}
	}
	if !ink {
		t.Fatal("rendered PDF page was blank")
	}
	if _, err := os.Stat(filepath.Join(output, "page-0001.png")); !os.IsNotExist(err) {
		t.Fatalf("worker renders only the requested page: %v", err)
	}
}

func TestChatMediaLoadsWorkspaceWOFF(t *testing.T) {
	work := t.TempDir()
	for _, font := range []struct{ path, signature, mime string }{
		{"body.woff", "wOFF", "font/woff"},
		{"header.woff2", "wOF2", "font/woff2"},
	} {
		if err := os.WriteFile(filepath.Join(work, font.path), []byte(font.signature), 0600); err != nil {
			t.Fatal(err)
		}
		b := bridge{engine: &orchestrator.Orchestrator{Paths: config.NewPaths(work)}}
		result := b.chatMedia(request{Path: font.path, Operation: "font", Workspace: work})
		if result["ok"] != true || !strings.HasPrefix(result["data"].(string), "data:"+font.mime+";base64,") {
			t.Fatalf("font response: %v", result)
		}
	}
}
