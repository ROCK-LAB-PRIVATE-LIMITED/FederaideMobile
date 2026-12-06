package main

import (
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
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
	hooks.OnProviderRetry(retry, true)
	hooks.OnProviderRetry(retry, false)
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

func TestChatMediaRendersFallbackPDFPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	const name = "Report #1.pdf"
	content := strings.Repeat("A line in the PDF preview test.\n\n", 72)
	tools.RenderMarkdownToPDF(t.Context(), work, content, "", name, "", nil, nil)
	canonical, err := filepath.EvalSymlinks(filepath.Join(work, name))
	if err != nil {
		t.Fatal(err)
	}
	paths := config.NewPaths(work)
	b := bridge{engine: &orchestrator.Orchestrator{Paths: paths}}
	native := b.chatMedia(request{Path: name, Operation: "pdf", Workspace: work, Value: "native"})
	if native["ok"] != true || native["pdf_path"] != canonical || native["page"] != 0 {
		t.Fatalf("native PDF route: %v", native)
	}
	fallback := b.chatMedia(request{Path: name, Operation: "pdf_fallback", Page: 1, Workspace: work, Value: "fallback"})
	if fallback["ok"] != true || fallback["value"] != "fallback" || fallback["total"].(int) < 2 {
		t.Fatalf("fallback PDF route: %v", fallback)
	}
	data := strings.TrimPrefix(fallback["data"].(string), "data:image/jpeg;base64,")
	image, err := jpeg.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil || image.Bounds().Dx() != fallback["width"] || image.Bounds().Dy() != fallback["height"] {
		t.Fatalf("fallback renderer returned an invalid image: %v", err)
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
	bad := b.chatMedia(request{Path: name, Operation: "pdf_fallback", Page: 100, Workspace: work, Value: "bad"})
	if bad["ok"] != false || bad["value"] != "bad" || !strings.Contains(bad["detail"].(string), "page 101") {
		t.Fatalf("out-of-range PDF page: %v", bad)
	}
}
