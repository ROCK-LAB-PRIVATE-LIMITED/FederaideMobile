//go:build !windows

package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/tools"
)

func TestTerminalPersistsAcrossWritesAndReattach(t *testing.T) {
	dir := t.TempDir()
	path, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	pty, err := tools.StartInteractivePTY([]string{path, "-i"}, nil, dir, dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	shell := &mobileTerminal{id: "1", pty: pty, input: make(chan string, 64), done: make(chan struct{}), workspace: dir}
	t.Cleanup(func() { stopTerminal(shell) })
	events := make(chan event, 64)
	emit := func(message event) {
		select {
		case events <- message:
		case <-t.Context().Done():
		}
	}
	b := bridge{terminal: shell, hooks: &bridgeHooks{emit: emit}}
	go shell.run(emit)

	send := func(req request) {
		t.Helper()
		req.SessionID = shell.id
		if result := b.handleTerminal(req); result["ok"] != true {
			t.Fatalf("%s: %v", req.Action, result)
		}
	}
	await := func(kind, needle string) {
		t.Helper()
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		var output strings.Builder
		for {
			select {
			case message := <-events:
				if message["type"] != kind {
					continue
				}
				if kind != "terminal_output" {
					return
				}
				data, err := base64.StdEncoding.DecodeString(message["data"].(string))
				if err != nil {
					t.Fatal(err)
				}
				output.Write(data)
				if strings.Contains(output.String(), needle) {
					return
				}
			case <-timeout.C:
				t.Fatalf("waiting for %s containing %q, saw %q", kind, needle, output.String())
			}
		}
	}

	send(request{Action: "terminal_write", Text: "cd /; export MOBILE_PTY_TEST=retained\n"})
	send(request{Action: "terminal_write", Text: "printf 'state=%s:%s\\n' \"$PWD\" \"$MOBILE_PTY_TEST\"\n"})
	await("terminal_output", "state=/:retained")

	send(request{Action: "terminal_resize", Cols: 90, Rows: 30})
	send(request{Action: "terminal_write", Text: "stty size\n"})
	await("terminal_output", "30 90")

	send(request{Action: "terminal_open", Cols: 90, Rows: 30})
	await("terminal_started", "")
	await("terminal_output", "state=/:retained")

	send(request{Action: "terminal_write", Text: "exit\n"})
	await("terminal_exited", "")
	if result := b.handleTerminal(request{Action: "terminal_write", SessionID: shell.id}); result["code"] != "terminal_session_closed" {
		t.Fatalf("exited session: %v", result)
	}
}

func TestAndroidShellUsesTermuxBash(t *testing.T) {
	prefix := t.TempDir()
	if _, err := mobileShellCommand("android", prefix); err == nil {
		t.Fatal("missing Termux shell unexpectedly fell back to another shell")
	}
	bash := filepath.Join(prefix, "bin", "bash")
	if err := os.MkdirAll(filepath.Dir(bash), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bash, nil, 0755); err != nil {
		t.Fatal(err)
	}
	args, err := mobileShellCommand("android", prefix)
	if err != nil || !slices.Equal(args, []string{bash, "--login", "-i"}) {
		t.Fatalf("Termux shell: %v, %v", args, err)
	}
}

func TestWorkspaceDiffStartsFromCurrentFileContents(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.txt", "already edited\n")
	write(".env", "token=test-fixture\n")
	start := snapshotWorkspace(dir, nil)
	write("notes.txt", "changed by terminal\n")
	write(".env", "token=updated-fixture\n")
	diff := compareWorkspace(start, snapshotWorkspace(dir, start))
	if len(diff) != 1 || diff[0].Path != "notes.txt" || diff[0].Before != "already edited\n" ||
		diff[0].After != "changed by terminal\n" {
		t.Fatalf("unexpected workspace diff: %v", diff)
	}
}
