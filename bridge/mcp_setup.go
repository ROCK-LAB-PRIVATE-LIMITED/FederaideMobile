package main

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/mcp"
)

var mcpCredentialMarker = regexp.MustCompile(`(?i)(api[_ -]?key|token|password|secret|authorization|credential)\s*[:=]|bearer\s+|sk[-_][A-Za-z0-9]|-----begin|://[^\s/]+:[^\s/]+@`)

func (b *bridge) mcpSetupPending() bool {
	if b.mcpSetupDone == nil {
		return false
	}
	select {
	case <-b.mcpSetupDone:
		return false
	default:
		return true
	}
}

func (b *bridge) startMCPSetup(req request) event {
	if req.Action == "prepare_mcp_import" {
		return b.mcpSetup(req)
	}
	if b.mcpSetupPending() {
		return failure("engine_busy", nil)
	}
	done := make(chan struct{})
	b.mcpSetupDone = done
	go func() {
		result := b.mcpSetup(req)
		close(done)
		result["type"], result["action"], result["id"] = "response", req.Action, req.ID
		b.hooks.emit(result)
	}()
	return event{"ok": true, "pending": true}
}

// The draft call has no tools and sees only the operator's notes. The
// installed configuration, chat history, and managed secrets stay local.
func (b *bridge) mcpSetup(req request) event {
	engine := b.engine
	team := engine.Paths.TeamDir()
	if req.Path != team {
		return failure("mcp_setup_scope", nil)
	}
	text := strings.TrimSpace(req.Config)
	if text == "" || len(text) > 16000 {
		return failure("mcp_setup_invalid", nil)
	}
	switch req.Action {
	case "draft_mcp_import":
		filter, err := engine.Keystore.ManagedSecretFilter(team)
		if err != nil || strings.ContainsAny(text, "{}") || strings.Contains(text, "```") ||
			mcpCredentialMarker.MatchString(text) || filter.Contains(text) {
			return failure("mcp_setup_notes_only", nil)
		}
		ctx, cancel := context.WithTimeout(b.ctx, 60*time.Second)
		defer cancel()
		model, endpoint, auth := engine.LLMClient.ResolveEndpoint(engine.ActiveAgent())
		reply, err := engine.LLMClient.Invoke(ctx, llm.ChatRequest{Model: model, BaseURL: endpoint, APIKey: auth, MaxOutputTokens: 2000,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: "Convert the MCP installation notes to one JSON object with mcpServers and named definitions. Use only explicit inputs. A local server uses command, args, and optional env. A remote server uses url, optional type (sse or http), and optional headers. Never invent commands, endpoints, or credentials. Omit credential values. Return an empty mcpServers object if the notes omit required details. Output JSON only."},
				{Role: llm.RoleUser, Content: text},
			}})
		if err != nil || reply.OutputLimitReached || len(reply.ToolCalls) != 0 {
			return failure("mcp_setup_draft_failed", nil)
		}
		if engine.Paths.TeamDir() != team {
			return failure("mcp_setup_scope", nil)
		}
		text = reply.Content
	case "apply_mcp_import":
		if engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		ctx, cancel := context.WithTimeout(b.ctx, 120*time.Second)
		defer cancel()
		raw, err := engine.MCP.AddServers(ctx, team, text)
		if err != nil {
			return failure("mcp_setup_merge_failed", nil)
		}
		tools, err := engine.MCP.LoadToolsForTeam(ctx, team, true)
		names := make([]string, 0, len(tools))
		for _, tool := range tools {
			names = append(names, tool.Name)
		}
		return event{"ok": true, "config": raw, "team": team, "tools": names, "refresh_failed": err != nil}
	}
	candidate, err := mcp.PrepareImport(text)
	if err != nil {
		return failure("mcp_setup_invalid", nil)
	}
	return event{"ok": true, "candidate": candidate, "team": team}
}
