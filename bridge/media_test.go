package main

import (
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
