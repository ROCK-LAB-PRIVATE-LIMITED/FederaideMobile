package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/rock-lab/fedlite/internal/tools"
)

// The user's shell is independent of Fedlite's agent-owned terminal sessions.
type mobileTerminal struct {
	id    string
	label string
	pty   *tools.InteractivePTY
	input chan string
	done  chan struct{}

	mu         sync.Mutex
	workspace  string
	executable string
	stopDiff   func()
	cleanup    func()
	transcript []byte
	lastOutput time.Time
}

func (b *bridge) handleTerminal(req request) event {
	shell := b.terminal
	if shell != nil {
		select {
		case <-shell.done:
			b.terminal = nil
			shell = nil
		default:
		}
	}

	if req.Action == "terminal_open" {
		if shell != nil {
			if shell.attach(b.hooks.emit) {
				return event{"ok": true, "session_id": shell.id}
			}
		}
		command, err := mobileShellCommand(runtime.GOOS, os.Getenv("PREFIX"))
		if err != nil {
			return failure("terminal_open_failed", err)
		}
		if !validTerminalSize(req) {
			return failure("invalid_terminal_size", nil)
		}
		paths := b.engine.Paths
		pty, err := tools.StartInteractivePTY(command, []string{"TERM=xterm-256color", "SHELL=" + command[0]},
			paths.WorkspaceDir(), paths.TeamDir(), req.Cols, req.Rows)
		if err != nil {
			return failure("terminal_open_failed", err)
		}
		b.terminalSequence++
		shell = &mobileTerminal{id: strconv.FormatUint(b.terminalSequence, 10), pty: pty,
			input: make(chan string, 64), done: make(chan struct{}), workspace: paths.WorkspaceDir(), executable: command[0]}
		b.terminal = shell
		shell.attach(b.hooks.emit)
		shell.stopDiff = watchWorkspace(b.ctx, shell.workspace, func(changes []fileChange) {
			b.hooks.emit(event{"type": "shell_workspace_diff", "session_id": shell.id, "changes": changes})
		})
		go shell.run(b.hooks.emit)
		return event{"ok": true, "session_id": shell.id}
	}

	if shell == nil || req.SessionID != shell.id {
		return failure("terminal_session_closed", nil)
	}
	return terminalIO(shell, req)
}

func terminalIO(shell *mobileTerminal, req request) event {
	select {
	case <-shell.done:
		return failure("terminal_session_closed", nil)
	default:
	}
	switch req.Action {
	case "terminal_write":
		if len(req.Text) > 64<<10 || len(req.Data) > 64<<10 {
			return failure("terminal_input_too_large", nil)
		}
		input := req.Text
		if req.Data != "" {
			raw, err := base64.StdEncoding.DecodeString(req.Data)
			if err != nil {
				return failure("invalid_terminal_input", nil)
			}
			input = string(raw)
		}
		select {
		case shell.input <- input:
		default:
			return failure("terminal_input_busy", nil)
		}
	case "terminal_resize":
		if !validTerminalSize(req) {
			return failure("invalid_terminal_size", nil)
		}
		if err := shell.pty.Resize(req.Cols, req.Rows); err != nil {
			return failure("terminal_resize_failed", err)
		}
	case "terminal_close":
		stopTerminal(shell)
	}
	return event{"ok": true}
}

func mobileShellCommand(platform, prefix string) ([]string, error) {
	if platform == "android" {
		// Android also ships sh in /system/bin. The mobile shell must use
		// the app's Termux bootstrap, including its login environment.
		path := filepath.Join(prefix, "bin", "bash")
		if !filepath.IsAbs(prefix) {
			return nil, os.ErrNotExist
		}
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		return []string{path, "--login", "-i"}, nil
	}
	path, err := exec.LookPath("sh")
	return []string{path, "-i"}, err
}

func validTerminalSize(req request) bool {
	return req.Cols >= 2 && req.Cols <= 500 && req.Rows >= 2 && req.Rows <= 300
}

func (b *bridge) stopWorkspaceTerminals() {
	stopTerminal(b.terminal)
	b.terminal = nil
	for _, run := range b.ideRuns {
		stopTerminal(run)
	}
	clear(b.ideRuns)
}

func stopTerminal(shell *mobileTerminal) {
	if shell == nil {
		return
	}
	select {
	case <-shell.done:
		return
	default:
		shell.pty.Stop()
		_ = shell.pty.Close()
	}
}

func (shell *mobileTerminal) output(data []byte) event {
	return event{"type": "terminal_output", "session_id": shell.id, "data": base64.StdEncoding.EncodeToString(data)}
}

func (shell *mobileTerminal) attach(emit func(event)) bool {
	shell.mu.Lock()
	defer shell.mu.Unlock()
	select {
	case <-shell.done:
		return false
	default:
	}
	emit(event{"type": "terminal_started", "session_id": shell.id, "workspace": shell.workspace, "executable": shell.executable})
	for remaining := shell.transcript; len(remaining) > 0; {
		size := min(len(remaining), 8192)
		emit(shell.output(remaining[:size]))
		remaining = remaining[size:]
	}
	return true
}

func (shell *mobileTerminal) run(emit func(event)) {
	go func() {
		for {
			select {
			case <-shell.done:
				return
			case input := <-shell.input:
				if _, err := shell.pty.Write([]byte(input)); err != nil {
					return
				}
			}
		}
	}()

	buffer := make([]byte, 8192)
	for {
		n, err := shell.pty.Read(buffer)
		if n > 0 {
			const transcriptLimit = 256 << 10
			shell.mu.Lock()
			if excess := len(shell.transcript) + n - transcriptLimit; excess > 0 {
				copy(shell.transcript, shell.transcript[excess:])
				shell.transcript = shell.transcript[:len(shell.transcript)-excess]
			}
			shell.transcript = append(shell.transcript, buffer[:n]...)
			shell.lastOutput = time.Now()
			emit(shell.output(buffer[:n]))
			shell.mu.Unlock()
		}
		if err != nil {
			break
		}
	}

	// Closing the master also unblocks any pending writer.
	_ = shell.pty.Close()
	err := shell.pty.Wait()
	if shell.stopDiff != nil {
		shell.stopDiff()
	}
	if shell.cleanup != nil {
		shell.cleanup()
	}
	shell.mu.Lock()
	close(shell.done)
	emit(event{"type": "terminal_exited", "session_id": shell.id, "ok": err == nil})
	shell.mu.Unlock()
}
