package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/memory"
)

func (b *bridge) validateEmbeddingSettings(previous config.GlobalSettings, next *config.GlobalSettings) string {
	if previous.EmbeddingProvider == next.EmbeddingProvider && previous.EmbeddingModel == next.EmbeddingModel &&
		previous.EmbeddingBaseURL == next.EmbeddingBaseURL {
		return ""
	}
	if b.reindexPending.Load() || b.embeddingPreparing() {
		return "engine_busy"
	}
	next.EmbeddingProvider = strings.ToLower(strings.TrimSpace(next.EmbeddingProvider))
	switch next.EmbeddingProvider {
	case "disabled", "auto", "local", "gemini", "openai":
	default:
		return "invalid_embedding_provider"
	}
	next.EmbeddingModel = strings.TrimSpace(next.EmbeddingModel)
	next.EmbeddingBaseURL = strings.TrimSpace(next.EmbeddingBaseURL)
	if next.EmbeddingBaseURL != "" {
		u, err := url.Parse(next.EmbeddingBaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
			u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return "invalid_embedding_url"
		}
	}
	return ""
}

func (b *bridge) embeddingPreparing() bool {
	if b.embeddingDone == nil {
		return false
	}
	select {
	case <-b.embeddingDone:
		return false
	default:
		return true
	}
}

func (b *bridge) downloadEmbedding(operation string) event {
	if operation == "stop" {
		if b.embeddingCancel != nil {
			b.embeddingCancel()
		}
		return event{"ok": true}
	}
	if operation != "" {
		return failure("invalid_embedding_operation", nil)
	}
	engine := b.engine.Memory
	status := engine.DiagnosticStatus()
	if !status.Ready || status.ResolvedProvider != "local" {
		return failure("embedding_local_required", nil)
	}
	if b.embeddingPreparing() || b.reindexPending.Load() {
		return failure("engine_busy", nil)
	}

	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Hour)
	b.embeddingCancel = cancel
	done := make(chan struct{})
	b.embeddingDone = done
	b.hooks.emit(event{"type": "embedding_prepare", "active": true, "model": status.Model})
	go func() {
		defer close(done)
		defer cancel()

		// A small inference uses Fedlite's normal download, conversion and cache path.
		// EmbedText does not write this probe into memory.
		_, err := engine.EmbedText(ctx, "Embedding model readiness check.", status.Model)
		code := ""
		switch {
		case errors.Is(err, context.Canceled):
			code = "embedding_canceled"
		case err != nil:
			code = "embedding_prepare_failed"
		}
		b.hooks.emit(event{"type": "embedding_prepare", "active": false, "model": status.Model, "code": code})
	}()
	return event{"ok": true}
}

func (h *bridgeHooks) OnEmbeddingDownload(progress memory.EmbeddingDownload) {
	code := ""
	switch {
	case errors.Is(progress.Err, context.Canceled):
		code = "embedding_canceled"
	case progress.Err != nil:
		code = "embedding_download_failed"
	}
	h.emit(event{"type": "embedding_download", "model": progress.Model, "file": progress.File,
		"index": progress.Index, "files": progress.Files, "bytes": progress.Bytes, "total": progress.Total,
		"done": progress.Done, "code": code})
}
