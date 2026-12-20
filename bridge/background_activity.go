package main

import (
	"sort"
	"time"

	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/tools"
)

type backgroundActivityItem struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	State string `json:"state"`
}

func (b *bridge) backgroundActivity(req request) event {
	team := b.engine.Paths.TeamDir()
	items := make([]backgroundActivityItem, 0)
	for _, id := range tools.ActiveBackgroundTerminalIDs(team) {
		items = append(items, backgroundActivityItem{ID: id, Kind: "terminal", Name: id, State: "running"})
	}
	for _, job := range react.ActiveContractors(team) {
		state := "running"
		if job.Waiting {
			state = "waiting"
		}
		items = append(items, backgroundActivityItem{ID: job.ID, Kind: "contractor", Name: job.Name, State: state})
	}
	now := time.Now()
	items = appendShellActivity(items, b.terminal, "shell", now)
	for _, run := range b.ideRuns {
		items = appendShellActivity(items, run, "execution", now)
	}

	h := b.hooks
	h.backgroundMu.Lock()
	for _, chat := range h.backgroundSessions {
		if chat.team != team || chat.state == "complete" {
			continue
		}
		state := chat.state
		if len(chat.pending) != 0 {
			state = "waiting"
		}
		items = append(items, backgroundActivityItem{ID: chat.id, Kind: "chat", Name: chat.title, State: state})
	}
	h.backgroundMu.Unlock()

	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].ID < items[j].ID
	})
	return event{"ok": true, "team": team, "value": req.Value, "items": items}
}

func appendShellActivity(items []backgroundActivityItem, shell *mobileTerminal, kind string, now time.Time) []backgroundActivityItem {
	if shell == nil {
		return items
	}
	select {
	case <-shell.done:
		return items
	default:
	}
	shell.mu.Lock()
	recent := !shell.lastOutput.IsZero() && now.Sub(shell.lastOutput) < 3*time.Second
	shell.mu.Unlock()
	state := "quiet"
	if shell.pty != nil && shell.pty.HasForegroundJob() {
		state = "running"
	} else if recent {
		state = "output"
	}
	return append(items, backgroundActivityItem{ID: shell.id, Kind: kind, Name: shell.label, State: state})
}
