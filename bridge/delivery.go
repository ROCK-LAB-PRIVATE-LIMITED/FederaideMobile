package main

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/rock-lab/fedlite/internal/teamgit"
)

func (h *bridgeHooks) trackDelivery(id string, receipt <-chan time.Time) {
	finish := func(at time.Time) {
		msg := event{"type": "prompt_delivery", "delivery_id": id}
		if !at.IsZero() {
			msg["registered_at"] = at.UnixMilli()
		}
		h.emit(msg)
	}
	select {
	case at := <-receipt:
		finish(at)
	default:
		ctx := h.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		go func() {
			select {
			case at := <-receipt:
				finish(at)
			case <-ctx.Done():
			}
		}()
	}
}

// Keep the original snapshot (including the private remote URL) in Go.
type pendingMerge struct {
	id       string
	snapshot teamgit.Conflict
}

func (h *bridgeHooks) OnTeamGitConflict(c teamgit.Conflict) {
	h.mu.Lock()
	for i, p := range h.merges {
		if p.snapshot == c {
			h.mu.Unlock()
			return
		}
		if p.snapshot.Dir == c.Dir {
			h.merges[i] = pendingMerge{rand.Text(), c}
			h.mu.Unlock()
			h.emit(event{"type": "team_git_pending"})
			return
		}
	}
	h.merges = append(h.merges, pendingMerge{rand.Text(), c})
	h.mu.Unlock()
	h.emit(event{"type": "team_git_pending"})
}

func (b *bridge) pendingConflict() event {
	h := b.hooks
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.merges) == 0 {
		return nil
	}
	teams := b.teams()
	for len(h.merges) > 0 {
		p := h.merges[0]
		c := p.snapshot
		for _, team := range teams {
			if team["path"] == c.Dir {
				return event{"call_id": p.id, "path": c.Dir, "name": team["name"], "branch": c.Branch, "local": c.Local, "remote": c.Remote}
			}
		}
		h.merges = h.merges[1:]
	}
	return nil
}

func (h *bridgeHooks) takeConflict(req request) *teamgit.Conflict {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !req.Approved || len(h.merges) == 0 {
		return nil
	}
	p := h.merges[0]
	if p.id != req.CallID || p.snapshot.Dir != req.Path {
		return nil
	}
	h.merges = h.merges[1:]
	return &p.snapshot
}
