package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rock-lab/fedlite"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/react"
)

const protocolVersion = 1

type event map[string]any

type request struct {
	ID         string              `json:"id"`
	Action     string              `json:"action"`
	Text       string              `json:"text"`
	Name       string              `json:"name"`
	Path       string              `json:"path"`
	Mode       react.OperatingMode `json:"mode"`
	Password   string              `json:"password"`
	NoMemory   bool                `json:"no_memory"`
	CallID     string              `json:"call_id"`
	Approved   bool                `json:"approved"`
	Operation  string              `json:"operation"`
	Agent      json.RawMessage     `json:"agent"`
	IsNew      bool                `json:"is_new"`
	OldName    string              `json:"old_name"`
	Filename   string              `json:"filename"`
	SourcePath string              `json:"source_path"`
	Data       string              `json:"data"`
	Config     string              `json:"config"`
	Settings   json.RawMessage     `json:"settings"`
	Value      string              `json:"value"`
	Purge      bool                `json:"purge"`
}

func serve(ctx context.Context, input io.Reader, output io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	encoder := json.NewEncoder(output)
	var writeMu sync.Mutex
	var writeErr error
	emit := func(msg event) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if writeErr == nil {
			if writeErr = encoder.Encode(msg); writeErr != nil {
				cancel()
			}
		}
	}

	hooks := &bridgeHooks{ctx: ctx, emit: emit, active: make(map[string]chan interactionReply)}
	backend := bridge{ctx: ctx, hooks: hooks}
	defer func() {
		cancel()
		if backend.engine != nil {
			_ = backend.engine.Close()
			_ = backend.lock.Close()
			clear(backend.passwordHash[:])
		}
	}()
	emit(event{"type": "ready", "protocol": protocolVersion, "version": fedlite.Version()})

	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(input)
		defer func() { scanErr <- scanner.Err() }()
		scanner.Buffer(make([]byte, 4096), 24<<20)
		for scanner.Scan() {
			select {
			case lines <- append([]byte(nil), scanner.Bytes()...):
			case <-ctx.Done():
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			writeMu.Lock()
			err := writeErr
			writeMu.Unlock()
			return err
		case line, ok := <-lines:
			if !ok {
				err := <-scanErr
				if err != nil {
					emit(event{"type": "error", "code": "read_failed", "detail": err.Error()})
				}
				return err
			}
			var req request
			if err := json.Unmarshal(line, &req); err != nil {
				emit(event{"type": "response", "ok": false, "code": "invalid_json"})
				continue
			}
			result := backend.handle(req)
			result["type"] = "response"
			result["id"] = req.ID
			result["action"] = req.Action
			emit(result)
		}
	}
}

type bridge struct {
	ctx          context.Context
	engine       *orchestrator.Orchestrator
	hooks        *bridgeHooks
	lock         *os.File
	passwordHash [sha256.Size]byte
	oauthPending atomic.Bool
}

func (b *bridge) initializeMCP() {
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	defer cancel()
	if err := b.engine.InitMCP(ctx, false); err != nil {
		b.hooks.emit(event{"type": "warning", "code": "mcp_init_failed", "detail": err.Error()})
	}
}

type agentSummary struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Model string `json:"model"`
}

func (b *bridge) status() event {
	engine := b.engine
	agents := make([]agentSummary, 0)
	for _, agent := range engine.Agents.AllAgents() {
		agents = append(agents, agentSummary{Name: agent.Name, Color: agent.Color, Model: agent.Model})
	}
	running, queued, paused, busy := engine.AgentTurnStatus()
	sort.Strings(running)
	return event{
		"active_agent": engine.ActiveAgent().Name, "default_agent": engine.Agents.GetDefaultAgentName(),
		"agents": agents, "mode": engine.Mode(), "workspace": engine.Paths.WorkspaceDir(),
		"team": engine.Paths.TeamDir(), "locked": engine.Keystore.NeedsUnlock(),
		"needs_onboarding": len(agents) == 0, "is_nomem": engine.Sessions.IsNoMemory(),
		"running": running, "queued": queued, "paused": paused, "busy": busy,
	}
}

func (b *bridge) handle(req request) event {
	if err := b.authenticate(req); err != nil {
		return err
	}
	engine := b.engine
	switch req.Action {
	case "get_status", "ui_ready", "keyring_unlock", "keyring_initialize":
		return event{"ok": true, "status": b.status()}
	case "abort":
		engine.Abort()
		return event{"ok": true, "status": b.status()}
	case "tool_response":
		if !b.hooks.resolve(req.CallID, interactionReply{approved: req.Approved, text: req.Text, action: req.Operation}) {
			return failure("unknown_interaction", nil)
		}
		return event{"ok": true}
	}

	switch req.Action {
	case "input":
		switch strings.TrimSpace(req.Text) {
		case "/new", "/clear", "/clear_all":
			engine.ClearAllContexts(false)
			return event{"ok": true, "status": b.status(), "cleared": true}
		case "/new_nomem", "/clear_nomem":
			engine.ClearAllContexts(true)
			return event{"ok": true, "status": b.status(), "cleared": true}
		default:
			if err := engine.SubmitPrompt(req.Text); err != nil {
				return failure("prompt_failed", err)
			}
		}
	case "clear_all":
		engine.ClearAllContexts(req.NoMemory)
	case "select_agent":
		if !engine.SelectAgent(req.Name) {
			return failure("unknown_agent", nil)
		}
	case "get_agent":
		name := req.Name
		if name == "" {
			name = engine.ActiveAgent().Name
		}
		agent, ok := engine.Agents.GetAgent(name)
		if !ok {
			return failure("unknown_agent", nil)
		}
		names := []string{"dispatch_subagent", "read", "search_web", "fetch_url", "save_file", "edit_file", "renderpdf", "run_terminal_command", "resume_terminal_command"}
		for _, tool := range engine.MCP.AllTools() {
			names = append(names, tool.Name)
		}
		return event{"ok": true, "agent": agent, "tools": names}
	case "save_agent_data":
		return b.saveAgent(req)
	case "delete_agent":
		if engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		agent, ok := engine.Agents.GetAgent(req.Name)
		if !ok {
			return failure("unknown_agent", nil)
		}
		if len(engine.Agents.AllAgents()) == 1 {
			return failure("cannot_delete_last_agent", nil)
		}
		engine.Agents.DeleteAgent(agent.Name)
		if engine.ActiveAgent().Name == agent.Name {
			engine.SelectAgent(engine.Agents.AllAgents()[0].Name)
		}
		_ = engine.Keystore.SetAgentAPIKey(agent.Name, false, "")
		_ = engine.Keystore.SetAgentAPIKey(agent.Name, true, "")
	case "start_chatgpt_oauth":
		if !b.oauthPending.CompareAndSwap(false, true) {
			return failure("oauth_in_progress", nil)
		}
		go b.runOAuth()
	case "get_sessions":
		return event{"ok": true, "sessions": b.sessions()}
	case "load_session":
		return b.loadSession(req.Path)
	case "get_teams":
		teams := b.teams()
		for _, team := range teams {
			if req.Path != "" && team["path"] == req.Path {
				return event{"ok": true, "teams": teams, "editing_team": team}
			}
		}
		return event{"ok": true, "teams": teams}
	case "save_team", "delete_team":
		return b.manageTeam(req)
	case "get_suggestions":
		return b.suggestions(req.Value)
	case "switch_team":
		for _, team := range b.teams() {
			if team["path"] == req.Path {
				if err := engine.SwitchTeam(req.Path, ""); err != nil {
					return failure("switch_team_failed", err)
				}
				return event{"ok": true, "status": b.status()}
			}
		}
		return failure("switch_team_failed", nil)
	case "get_global_settings":
		return event{"ok": true, "data": config.LoadGlobalSettings()}
	case "save_global_settings":
		settings := config.LoadGlobalSettings()
		if err := json.Unmarshal(req.Settings, &settings); err != nil {
			return failure("invalid_settings", err)
		}
		if err := config.SaveGlobalSettings(settings); err != nil {
			return failure("save_settings_failed", err)
		}
	case "get_mcp_config", "save_mcp_config", "query_mcp_tools":
		return b.mcpConfiguration(req)
	case "list_workspace", "delete_workspace_item", "prepare_share", "save_attachment", "import_shared_file", "clear_workspace_cache":
		if engine.IsBusy() && req.Action == "delete_workspace_item" {
			return failure("engine_busy", nil)
		}
		return b.workspace(req)
	case "set_default_agent":
		if _, ok := engine.Agents.GetAgent(req.Name); !ok {
			return failure("unknown_agent", nil)
		}
		if err := engine.Agents.SetDefaultAgentName(req.Name); err != nil {
			return failure("set_default_agent_failed", err)
		}
	case "cycle_mode":
		engine.CycleMode()
	case "set_mode":
		switch req.Mode {
		case react.ModeSafe, react.ModeSemiAuto, react.ModeFullAuto:
			engine.SetMode(req.Mode)
		default:
			return failure("invalid_mode", nil)
		}
	case "set_directory":
		if engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		if req.Path == "" {
			return failure("invalid_workspace", nil)
		}
		path := req.Path
		if !filepath.IsAbs(path) && path != "~" && !strings.HasPrefix(path, "~/") {
			path = filepath.Join(engine.Paths.WorkspaceDir(), path)
		}
		path = config.ExpandPath(path)
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return failure("invalid_workspace", err)
		}
		engine.Paths.SetWorkspaceDir(path)
	default:
		return failure("unknown_action", nil)
	}
	return event{"ok": true, "status": b.status()}
}

func failure(code string, err error) event {
	msg := event{"ok": false, "code": code}
	if err != nil {
		msg["detail"] = err.Error()
	}
	return msg
}
