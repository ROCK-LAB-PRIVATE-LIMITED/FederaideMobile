package main

import (
	"context"
	"errors"
	"time"

	"github.com/rock-lab/fedlite/internal/memory"
)

func (b *bridge) startReindex(fresh bool) event {
	engine := b.engine
	status := engine.Memory.DiagnosticStatus()
	if !status.Ready {
		return failure("reindex_not_ready", nil)
	}
	if b.embeddingPreparing() || !b.reindexPending.CompareAndSwap(false, true) {
		return failure("engine_busy", nil)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Hour)
	b.reindexCancel = cancel
	done := make(chan struct{})
	b.reindexDone = done
	dir := engine.Paths.SessionsDir()
	const agent, tool = "memory", "reindex_memory"
	b.hooks.emit(event{"type": "tool_call", "agent": agent, "tool_name": tool,
		"arguments": event{"model": status.Model, "provider": status.ResolvedProvider}, "started_at": time.Now().UnixMilli()})
	go func() {
		defer close(done)
		defer b.reindexPending.Store(false)
		defer cancel()
		result, err := engine.Memory.ReindexAllSessionsProgress(ctx, dir, status.Model, fresh, func(progress memory.ReindexProgress) {
			var deadline int64
			if progress.WaitSecs > 0 {
				deadline = time.Now().Add(time.Duration(progress.WaitSecs) * time.Second).UnixMilli()
			}
			b.hooks.emit(event{"type": "tool_wait", "agent": agent, "tool_name": tool, "kind": "reindex", "deadline": deadline,
				"progress": event{"done": progress.Done, "total": progress.Total, "preparing": progress.Preparing}})
		})
		finished := event{"type": "tool_result", "agent": agent, "tool_name": tool,
			"reindex": event{"done": result.Embedded + result.Skipped, "total": result.Total}}
		if err != nil {
			finished["type"] = "tool_error"
			finished["canceled"] = errors.Is(err, context.Canceled)
		}
		b.hooks.emit(finished)
	}()
	return event{"ok": true}
}

// Quiesce indexing before Fedlite reconnects its memory engine to another team.
func (b *bridge) stopReindex() {
	if b.reindexCancel != nil {
		b.reindexCancel()
		<-b.reindexDone
	}
}
