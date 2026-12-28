package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rock-lab/fedlite"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitrepo"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/shortcuts"
)

const protocolVersion = 1

// Android release builds set this from the tag that was archived.
var mobileFedliteRelease string

type event map[string]any

type request struct {
	Git        ideGitInput         `json:"git"`
	TeamForm   teamForm            `json:"team_form"`
	ID         string              `json:"id"`
	Action     string              `json:"action"`
	Text       string              `json:"text"`
	Args       []string            `json:"args"`
	Name       string              `json:"name"`
	Path       string              `json:"path"`
	Secret     config.SecretBytes  `json:"secret,omitempty"`
	Mode       react.OperatingMode `json:"mode"`
	Password   string              `json:"password"`
	NoMemory   bool                `json:"no_memory"`
	Enabled    bool                `json:"enabled"`
	CallID     string              `json:"call_id"`
	Approved   bool                `json:"approved"`
	Operation  string              `json:"operation"`
	OAuthMode  string              `json:"oauth_mode,omitempty"`
	Agent      json.RawMessage     `json:"agent"`
	IsNew      bool                `json:"is_new"`
	OldName    string              `json:"old_name"`
	Filename   string              `json:"filename"`
	SourcePath string              `json:"source_path"`
	Data       string              `json:"data"`
	Config     string              `json:"config"`
	Settings   json.RawMessage     `json:"settings"`
	Value      string              `json:"value"`
	SessionID  string              `json:"session_id"`
	Workspace  string              `json:"workspace"`
	Revision   string              `json:"revision"`
	Cols       int                 `json:"cols"`
	Rows       int                 `json:"rows"`
	Page       int                 `json:"page"`
	WithMedia  bool                `json:"with_media"`
	Purge      bool                `json:"purge"`
}

func startupStatus() event {
	dataDir := config.DataDir()
	_, keyringErr := os.Lstat(filepath.Join(dataDir, "keystore.enc.json"))
	var preferences struct {
		UILanguage string `json:"ui_language"`
	}
	// Reading the lock screen's locale must leave a fresh installation untouched.
	if raw, err := os.ReadFile(filepath.Join(dataDir, "global_settings.json")); err == nil {
		_ = json.Unmarshal(raw, &preferences)
	}
	version := mobileFedliteRelease
	if version == "" {
		version = fedlite.Version()
	}
	return event{"needs_password_setup": os.IsNotExist(keyringErr), "protocol": protocolVersion, "version": version,
		"ui_language": preferences.UILanguage}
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
	// A decision may need another fetch. Keep the handshake and read-only
	// status available, but never switch teams or mutate state mid-resolution.
	var decision chan event
	var receipt event
	defer func() {
		cancel()
		if decision != nil {
			<-decision
		}
		if backend.mcpSetupDone != nil {
			<-backend.mcpSetupDone
		}
		if backend.reindexDone != nil {
			<-backend.reindexDone
		}
		if backend.embeddingDone != nil {
			<-backend.embeddingDone
		}
		if backend.compressDone != nil {
			<-backend.compressDone
		}
		stopTerminal(backend.terminal)
		for _, run := range backend.ideRuns {
			stopTerminal(run)
		}
		if backend.engine != nil {
			_ = backend.engine.Close()
			_ = backend.lock.Close()
			clear(backend.passwordHash[:])
		}
	}()
	ready := startupStatus()
	ready["type"] = "ready"
	emit(ready)

	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(input)
		defer func() { scanErr <- scanner.Err() }()
		scanner.Buffer(make([]byte, 4096), 24<<20)
		for scanner.Scan() {
			line := append([]byte(nil), scanner.Bytes()...)
			clear(scanner.Bytes())
			select {
			case lines <- line:
			case <-ctx.Done():
				clear(line)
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
		case reply := <-decision:
			decision = nil
			receipt = event{"decision_id": reply["decision_id"], "ok": reply["ok"], "code": reply["code"]}
			reply["status"] = backend.status()
			emit(reply)
		case line, ok := <-lines:
			if !ok {
				err := <-scanErr
				if err != nil {
					emit(event{"type": "error", "code": "read_failed", "detail": err.Error()})
				}
				return err
			}
			var req request
			err := json.Unmarshal(line, &req)
			clear(line)
			if err != nil {
				clear(req.Secret)
				emit(event{"type": "response", "ok": false, "code": "invalid_json"})
				continue
			}
			resolve := req.Action == "team_operation" && (req.Operation == "keep_local" || req.Operation == "keep_remote")
			var result event
			switch {
			case decision != nil && req.Action != "startup_status" && req.Action != "get_turn_status":
				result = failure("engine_busy", nil)
			case resolve:
				result = backend.authenticate(req)
				if result == nil {
					decision = make(chan event, 1)
					clear(req.Secret)
					safe := request{ID: req.ID, Action: req.Action, Operation: req.Operation, Path: req.Path, CallID: req.CallID, Approved: req.Approved}
					go func(r request, out chan<- event) {
						reply := backend.teamOperation(r)
						reply["type"], reply["action"], reply["id"], reply["decision_id"] = "response", r.Action, r.ID, r.CallID
						out <- reply
					}(safe, decision)
					continue
				}
			default:
				result = backend.handle(req)
				// Recover a dropped acknowledgement without repeating a destructive choice.
				if req.Action == "get_turn_status" && req.CallID != "" && result["ok"] == true && receipt["decision_id"] == req.CallID {
					result["decision_id"], result["ok"], result["code"] = req.CallID, receipt["ok"], receipt["code"]
				}
			}
			if resolve {
				result["decision_id"] = req.CallID
			}
			clear(req.Secret)
			result["type"] = "response"
			result["id"] = req.ID
			result["action"] = req.Action
			// The native unlock response precedes the renderer. Deliver the
			// one-shot notice only on responses the chat UI actually receives.
			switch req.Action {
			case "get_status", "get_turn_status", "get_current_chat", "switch_team", "save_team", "restore_team", "team_operation":
				if status, ok := result["status"].(event); ok && backend.engine != nil && result["ok"] == true {
					if names := backend.engine.Agents.TakeToolPolicyNotice(); names != "" {
						status["tool_policy_unavailable"] = names
					}
				}
			}
			emit(result)
		}
	}
}

type bridge struct {
	mcpSetupDone             chan struct{}
	contractorTesting        atomic.Bool
	testedContractor         atomic.Pointer[contractorProbeProof]
	ctx                      context.Context
	engine                   *orchestrator.Orchestrator
	hooks                    *bridgeHooks
	lock                     *os.File
	passwordHash             [sha256.Size]byte
	oauthPending             atomic.Bool
	gitPending               atomic.Bool
	terminal                 *mobileTerminal
	terminalSequence         uint64
	ideRuns                  map[string]*mobileTerminal
	ideUpload                *ideUpload
	compressPending          atomic.Bool
	compressCancel           context.CancelFunc
	compressDone             chan struct{}
	embeddingCancel          context.CancelFunc
	embeddingDone            chan struct{}
	reindexPending           atomic.Bool
	reindexCancel            context.CancelFunc
	reindexDone              chan struct{}
	videoVoiceMu             sync.Mutex
	videoVoiceContext        context.Context
	videoVoiceCancel         context.CancelFunc
	voiceJobs                chan struct{}
	voiceDrafts              voiceDraftStore
	voiceTranscriptionID     string
	voiceTranscriptionCancel context.CancelFunc
}

func (b *bridge) initializeMCP() {
	if err := b.installMobileDisplay(); err != nil {
		b.hooks.emit(event{"type": "warning", "code": "mcp_init_failed", "detail": err.Error()})
	}
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	defer cancel()
	if err := b.engine.InitMCP(ctx, true); err != nil {
		b.hooks.emit(event{"type": "warning", "code": "mcp_init_failed", "detail": err.Error()})
	}
}

// Only explicit, non-secret settings belong in slash suggestions. Never embed
// AgentConfig here: status events also reach clients outside the edit dialog.
type agentSlashValues struct {
	config.AffectDurations
	AffectHistory   string  `json:"affect_history"`
	AffectPosition  string  `json:"affect_position"`
	Emotions        bool    `json:"enable_emotions"`
	Expressiveness  string  `json:"emotional_expressiveness"`
	Sensitivity     float64 `json:"emotional_sensitivity"`
	Resilience      float64 `json:"mood_resilience"`
	Temperature     float64 `json:"temperature"`
	Context         int     `json:"max_tokens"`
	SubagentContext int     `json:"subagent_max_tokens"`
	Origin          string  `json:"base_url,omitempty"`
	Streaming       *bool   `json:"enable_streaming"`
	Timeout         int     `json:"timeout"`
	Reasoning       string  `json:"reasoning_effort"`
	Pronouns        string  `json:"pronouns"`
	Backup          bool    `json:"use_backup"`
	DisableTools    bool    `json:"disable_all_tools"`
	Vision          bool    `json:"is_capable_vision"`
}

func slashValues(a config.AgentConfig) agentSlashValues {
	values := agentSlashValues{
		AffectDurations: a.AffectDurations.Effective(),
		AffectHistory:   a.AffectHistory, AffectPosition: a.AffectPosition, Emotions: a.EnableEmotions, Expressiveness: a.EmotionalExpressiveness, Sensitivity: a.EmotionalSensitivity,
		Resilience: a.MoodResilience, Temperature: a.Temperature, Context: a.MaxTokens, SubagentContext: a.SubagentContextLimit(),
		Timeout: a.RequestTimeoutSeconds(), Streaming: a.EnableStreaming, Reasoning: a.ReasoningEffort, Pronouns: a.Pronouns,
		Backup: a.UseBackup, DisableTools: a.DisableAllTools, Vision: a.IsCapableVision,
	}
	if u, err := url.Parse(a.BaseURL); err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") {
		values.Origin = u.Scheme + "://" + u.Host
	}
	return values
}

type agentSummary struct {
	Slash       agentSlashValues `json:"slash"`
	Name        string           `json:"name"`
	Color       string           `json:"color"`
	Model       string           `json:"model"`
	ActiveModel string           `json:"active_model"`
	Persona     string           `json:"onboarding_persona,omitempty"`
}

func (b *bridge) status() event {
	engine := b.engine
	agents := make([]agentSummary, 0)
	for _, agent := range engine.Agents.AllAgents() {
		agents = append(agents, agentSummary{Slash: slashValues(agent), Name: agent.Name, Color: agent.Color, Model: agent.Model, ActiveModel: agent.ActiveModel(), Persona: agent.OnboardingPersona})
	}
	_, steps, _, _ := engine.QueueDisplay()
	// Keep the legacy pending queue for existing consumers. The renderer uses
	// a single timeline snapshot for both activity and turn positions.
	running, timeline, paused, busy := engine.QueueTimeline()
	rows := make([]event, 0, len(timeline))
	for _, step := range timeline {
		names := make([]string, len(step.Members))
		active := make([]bool, len(step.Members))
		for i, member := range step.Members {
			names[i], active[i] = member.Name, member.Active
		}
		rows = append(rows, event{"path": step.Path, "names": names, "parallel": step.Parallel, "review": step.Review, "executing": active})
	}
	queue := make([]event, 0, len(steps))
	var queued []string
	for _, step := range steps {
		queue = append(queue, event{"path": step.Path, "names": step.Names, "parallel": step.Parallel, "review": step.Review, "active": step.Active})
		if !step.Active {
			queued = append(queued, step.Names...)
		}
	}
	sort.Strings(running)
	pending, waitingTool, scheduled := engine.SteeringStatus()
	return event{
		"active_agent": engine.ActiveAgent().Name, "default_agent": engine.Agents.GetDefaultAgentName(),
		"agents": agents, "mode": engine.Mode(), "workspace": engine.Paths.WorkspaceDir(),
		"team": engine.Paths.TeamDir(), "locked": engine.Keystore.NeedsUnlock(),
		"needs_onboarding": len(agents) == 0, "is_nomem": engine.Sessions.IsNoMemory(),
		"team_git_conflict": b.pendingConflict(), "waiting_agent": scheduled, "pending_steering": pending, "waiting_tool": waitingTool,
		"running": running, "queue_timeline": rows, "queue_steps": queue, "queued": queued, "paused": paused, "busy": busy,
		"session_id": engine.Sessions.CurrentSessionID(),
	}
}

func (b *bridge) handle(req request) event {
	// A recreated Activity may attach to a bridge that already announced readiness.
	if req.Action == "startup_status" {
		result := startupStatus()
		result["ok"] = true
		return result
	}
	if req.Action == "keyring_generate" {
		return generateKeyringPassword()
	}
	if err := b.authenticate(req); err != nil {
		return err
	}
	engine := b.engine
	switch req.Action {
	case "contractors_list", "contractor_test", "contractor_save", "contractor_remove":
		result := b.contractors(req)
		result["value"] = req.Value
		return result
	case "get_schedules", "schedule_tools", "save_schedule", "delete_schedule":
		result := b.schedules(req)
		result["value"] = req.Value
		return result
	case "dispatch_policy_peers", "dispatch_policy_get", "dispatch_policy_save":
		result := b.dispatchPolicy(req)
		result["value"] = req.Value
		return result
	case "decline_schedule":
		b.hooks.declineProposal(req.CallID)
		return event{"ok": true}
	case "background_sessions", "background_send":
		return b.background(req)
	case "background_activity":
		return b.backgroundActivity(req)
	case "voice_set_enabled":
		b.setVideoVoiceEnabled(req.Enabled)
		return event{"ok": true}
	case "voice_get", "voice_save", "voice_speak", "voice_models", "voice_transcribe", "voice_transcribe_cancel",
		"voice_preview", "voice_draft", "voice_draft_replay", "voice_draft_accept", "voice_draft_discard":
		return b.voice(req)
	case "keyring_unlock":
		if req.Operation == "resume" {
			result := b.resumeSession()
			result["resumed_chat"] = true
			return result
		}
		return event{"ok": true, "status": b.status()}
	case "get_status":
		status := b.status()
		status["function_keys"] = shortcuts.FunctionKeys()
		return event{"ok": true, "status": status}
	case "get_turn_status", "ui_ready", "keyring_reset", "keyring_initialize":
		return event{"ok": true, "status": b.status()}
	case "appearance_download_font", "appearance_list_fonts", "appearance_get", "appearance_set_theme", "appearance_set_fonts", "appearance_save_custom":
		result := b.appearance(req)
		result["value"] = req.Value
		return result
	case "download_embedding":
		return b.downloadEmbedding(req.Operation)
	case "get_embedding_key_status":
		return event{"ok": true, "has_key": engine.Keystore.GetEmbeddingAPIKey() != ""}
	case "save_embedding_key":
		if b.reindexPending.Load() {
			return failure("engine_busy", nil)
		}
		if err := engine.Keystore.SetEmbeddingAPIKey(req.Text); err != nil {
			return failure("embedding_key_failed", nil)
		}
		return event{"ok": true}
	case "chat_media":
		return b.chatMedia(req)
	case "terminal_open", "terminal_write", "terminal_resize", "terminal_close":
		return b.handleTerminal(req)
	case "ide_git":
		result := b.ideGit(req)
		result["value"] = req.Value
		return result
	case "ide_limits", "ide_save_part", "ide_open", "ide_save", "ide_mkdir", "ide_copy", "ide_share", "ide_zip", "ide_paste", "ide_delete", "ide_clear_exports", "ide_get_settings", "ide_save_settings", "ide_run", "ide_write", "ide_resize", "ide_stop":
		result := b.ide(req)
		if req.Action == "ide_open" && result["ok"] == true {
			result["limits"] = mobileLimitValues(config.LoadGlobalSettings().IDELimits)
		}
		result["value"] = req.Value
		return result
	case "send_steering_now":
		if req.SessionID != engine.Sessions.CurrentSessionID() || req.Path != engine.Paths.TeamDir() {
			return failure("steering_context_changed", nil)
		}
		sent := engine.SendSteeringNow()
		return event{"ok": true, "sent": sent, "status": b.status()}
	case "abort":
		if b.embeddingCancel != nil {
			b.embeddingCancel()
		}
		if b.compressCancel != nil {
			b.compressCancel()
		}
		if b.reindexCancel != nil {
			b.reindexCancel()
		}
		engine.Abort()
		return event{"ok": true, "status": b.status()}
	case "tool_response":
		if !b.hooks.resolve(req.CallID, interactionReply{approved: req.Approved, text: req.Text, action: req.Operation}) {
			return failure("unknown_interaction", nil)
		}
		return event{"ok": true}
	}

	if b.compressPending.Load() {
		switch req.Action {
		case "input", "clear_all", "load_session", "switch_team", "set_directory",
			"consolidate", "save_agent_data", "patch_agent_settings", "delete_agent":
			return failure("engine_busy", nil)
		}
	}

	switch req.Action {
	case "video_settings":
		return b.videoSettings(req.Text)
	case "input":
		switch strings.TrimSpace(req.Text) {
		case "/new":
			return b.startFreshChat(false)
		case "/new_nomem":
			return b.startFreshChat(true)
		default:
			user := replayUserMessage(engine.RedactChatText(req.Text), config.LoadGlobalSettings())
			user["type"] = "message_block"
			user["is_markdown"] = true
			id := rand.Text()
			delete(user, "registered_at")
			user["delivery_id"] = id
			b.hooks.emit(user)
			receipt, err := engine.SubmitTrackedChatPrompt(req.Text, nil, nil)
			if err != nil {
				b.hooks.emit(event{"type": "prompt_delivery", "delivery_id": id})
				return failure("prompt_failed", err)
			}
			b.hooks.trackDelivery(id, receipt)
		}
	case "clear_all":
		return b.startFreshChat(req.NoMemory)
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
		names := []string{"dispatch_subagent", "perform_research", "read", "search_web", "search_web_images", "docx", "xlsx", "pptx", "fetch_url", "save_file", "edit_file", "renderpdf", "send_team_dispatch", "run_terminal_command", "resume_terminal_command", "background_terminal_job", "resume_background_terminal"}
		names = append(names, "propose_schedule", "propose_mcp")
		for _, profile := range config.Contractors() {
			names = append(names, profile.ToolName())
		}
		mcpTools := make(map[string]event)
		for _, tool := range engine.MCP.AllTools() {
			names = append(names, tool.Name)
			mcpTools[tool.Name] = event{"server": tool.ServerName, "name": tool.RemoteName}
		}
		names, activeSkills := b.activeSkillTools(agent.Name, names)
		permissions := make(map[string]string, len(names))
		for _, name := range names {
			switch agent.ConfiguredToolPermission(name) {
			case config.ToolDisabled:
				permissions[name] = "disabled"
			case config.ToolSafe:
				permissions[name] = "safe"
			default:
				permissions[name] = "default"
			}
		}
		agent.SubagentMaxTokens = agent.SubagentContextLimit()
		return event{"ok": true, "agent": agent, "tools": names, "tool_permissions": permissions, "mcp_tools": mcpTools, "active_skills": activeSkills}
	case "save_agent_data", "patch_agent_settings":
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
		if err := engine.Agents.DeleteAgent(agent.Name); err != nil {
			return failure("delete_agent_failed", err)
		}
		if engine.ActiveAgent().Name == agent.Name {
			engine.SelectAgent(engine.Agents.AllAgents()[0].Name)
		}
		_ = engine.Keystore.SetAgentAPIKey(agent.Name, false, "")
		_ = engine.Keystore.SetAgentAPIKey(agent.Name, true, "")
	case "start_chatgpt_oauth":
		if !b.oauthPending.CompareAndSwap(false, true) {
			return failure("oauth_in_progress", nil)
		}
		go b.runOAuth(req.OAuthMode, req.Operation == "chat")
	case "get_sessions":
		return event{"ok": true, "sessions": b.sessions()}
	case "load_session":
		return b.loadSession(req.Path)
	case "get_teams", "edit_team":
		teams := b.teams()
		for _, team := range teams {
			if req.Path != "" && team["path"] == req.Path || req.Action == "edit_team" && req.Path == "" && team["is_active"] == true {
				return event{"ok": true, "teams": teams, "editing_team": b.teamDetails(team), "value": req.Value}
			}
		}
		return event{"ok": true, "teams": teams, "value": req.Value}
	case "team_operation":
		result := b.teamOperation(req)
		if req.Operation == "keep_local" || req.Operation == "keep_remote" {
			result["decision_id"] = req.CallID
			result["status"] = b.status()
		}
		return result
	case "workspace_allowlist":
		if args := strings.Fields(req.Text); len(args) != 0 {
			if len(args) == 1 && strings.EqualFold(args[0], "reset") {
				args = nil
			}
			if err := gitrepo.SetWorkspaceAllowlist(engine.Paths, engine.Paths.TeamDir(), args); err != nil {
				return failure("workspace_allowlist_invalid", nil)
			}
		}
		return event{"ok": true, "rules": strings.Join(gitrepo.WorkspaceAllowlist(engine.Paths.LoadTeamSettings()), " ")}

	case "check_team_folder":
		result := b.manageTeam(req)
		result["value"] = req.Value
		return result
	case "check_team_access":
		_, result := checkTeamAccess(req.TeamForm)
		if result == nil {
			result = event{"ok": true}
		}
		result["value"] = req.Value
		return result
	case "save_team", "restore_team", "delete_team":
		result := b.manageTeam(req)
		if result["ok"] != true || req.Action == "delete_team" || req.SourcePath != "" {
			return result
		}
		edit, _ := result["editing_team"].(event)
		dir, _ := edit["path"].(string)
		if dir == "" {
			return failure("switch_team_failed", nil)
		}
		switched := b.activateTeam(dir)
		if switched["ok"] != true {
			return switched
		}
		result["status"], result["cleared"] = switched["status"], true
		result["teams"] = b.teams()
		edit["is_active"] = true
		return result
	case "get_suggestions":
		return b.suggestions(req.Value)
	case "switch_team":
		return b.activateTeam(req.Path)
	case "get_inner_life":
		result := b.innerLife(req)
		result["value"] = req.Value
		return result
	case "get_tool_output":
		return b.toolOutput(req)
	case "get_skills":
		return b.skillList()
	case "managed_secrets_list", "managed_secrets_save", "managed_secrets_delete", "managed_secrets_purge":
		return b.managedSecrets(req)
	case "get_memory":
		return b.memorySnapshot()
	case "compress":
		if engine.IsBusy() || !b.compressPending.CompareAndSwap(false, true) {
			return failure("engine_busy", nil)
		}
		ctx, cancel := context.WithCancel(b.ctx)
		b.compressCancel = cancel
		done := make(chan struct{})
		b.compressDone = done
		b.hooks.emit(event{"type": "compression", "active": true})
		go func() {
			defer close(done)
			defer b.compressPending.Store(false)
			defer cancel()
			defer b.hooks.emit(event{"type": "compression", "active": false})
			if ctx.Err() != nil {
				return
			}
			if err := engine.CompressActiveAgent(ctx); err != nil && ctx.Err() == nil {
				b.hooks.emit(event{"type": "error", "code": "compress_failed", "detail": err.Error()})
			}
		}()
		return event{"ok": true}
	case "reindex_memory":
		if req.Operation == "stop" {
			if b.reindexCancel != nil {
				b.reindexCancel()
			}
			return event{"ok": true}
		}
		return b.startReindex(req.Operation == "fresh")
	case "list_mcp_tools", "reload_mcp":
		var loaded []string
		if req.Action == "reload_mcp" {
			result := b.mcpConfiguration(request{Action: "query_mcp_tools", Path: engine.Paths.TeamDir()})
			if result["ok"] != true {
				return result
			}
			loaded = result["tools"].([]string)
		} else {
			for _, tool := range engine.MCP.AllTools() {
				loaded = append(loaded, tool.Name)
			}
		}
		sort.Strings(loaded)
		return event{"ok": true, "content": strings.Join(loaded, "\n")}
	case "consolidate":
		if err := engine.ConsolidateMemories(); err != nil {
			return failure("consolidate_failed", err)
		}
	case "get_current_chat":
		return b.currentChat()
	case "set_ui_language":
		if engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		settings := config.LoadGlobalSettings()
		switch req.Value {
		case "en", "bn", "hi":
			settings.UILanguage = req.Value
		case "system":
			settings.UILanguage = ""
		default:
			return failure("invalid_ui_language", nil)
		}
		if err := config.SaveGlobalSettings(settings); err != nil {
			return failure("save_settings_failed", err)
		}
		settings.MeshRelayURL = ""
		return event{"ok": true, "data": settings}
	case "get_global_settings":
		settings := config.LoadGlobalSettings()
		settings.MeshRelayURL = ""
		return event{"ok": true, "data": settings}
	case "save_global_settings":
		previous := config.LoadGlobalSettings()
		settings := previous
		relay := settings.MeshRelayURL
		if err := json.Unmarshal(req.Settings, &settings); err != nil {
			return failure("invalid_settings", err)
		}
		if (settings.ThinkingMode != "compact" && settings.ThinkingMode != "hide" && settings.ThinkingMode != "show") ||
			(settings.InterruptMode != "steer" && settings.InterruptMode != "immediate") ||
			(settings.ImageSearchProvider != "openverse" && settings.ImageSearchProvider != "google") {
			return failure("invalid_settings", nil)
		}
		if settings.MaxResearchAgents < 1 || settings.MaxResearchAgents > 10 ||
			settings.ResearchContextTokens < 2048 || settings.ResearchContextTokens > 128000 ||
			settings.ResearchMinLength < 256 || settings.ResearchMinLength > 32000 ||
			settings.ResearchReportAttempts < 10 || settings.ResearchReportAttempts > 100 {
			return failure("invalid_research_settings", nil)
		}
		settings.MeshRelayURL = relay
		settings.Contractors = previous.Contractors
		if code := b.validateEmbeddingSettings(previous, &settings); code != "" {
			return failure(code, nil)
		}
		if err := config.SaveGlobalSettings(settings); err != nil {
			return failure("save_settings_failed", err)
		}
		settings.MeshRelayURL = ""
		return event{"ok": true, "data": settings}
	case "get_mcp_commands", "mcp_command":
		return b.mcpCommands(req)
	case "get_mcp_config", "save_mcp_config", "query_mcp_tools":
		return b.mcpConfiguration(req)
	case "prepare_mcp_import", "draft_mcp_import", "apply_mcp_import":
		return b.startMCPSetup(req)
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
		if req.Operation == "device_authorized" &&
			(req.Path != engine.Paths.TeamDir() || req.SessionID != engine.Sessions.CurrentSessionID() || req.Text != string(engine.Mode())) {
			return failure("mode_context_changed", nil)
		}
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
		previous := engine.Paths.WorkspaceDir()
		if req.Workspace != "" && req.Workspace != previous {
			return failure("ide_workspace_changed", nil)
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
		if err := b.updateDisplayWorkspace(); err != nil {
			engine.Paths.SetWorkspaceDir(previous)
			return failure("workspace_failed", err)
		}
	default:
		return failure("unknown_action", nil)
	}
	return event{"ok": true, "status": b.status()}
}

func (b *bridge) startFreshChat(noMemory bool) event {
	engine := b.engine
	engine.ClearAllContexts(noMemory)
	b.resetChatControls()
	return event{"ok": true, "status": b.status(), "cleared": true}
}

func (b *bridge) resetChatControls() {
	b.engine.SetMode(react.ModeSafe)
	// SelectAgent preserves the valid selection when a stored default is missing.
	b.engine.SelectAgent(b.engine.Agents.GetDefaultAgentName())
}

func failure(code string, err error) event {
	msg := event{"ok": false, "code": code}
	if err != nil {
		msg["detail"] = err.Error()
	}
	return msg
}

func (b *bridge) activateTeam(dir string) event {
	for _, team := range b.teams() {
		if team["path"] != dir {
			continue
		}
		b.stopReindex()
		if err := b.engine.SwitchTeam(dir, ""); err != nil {
			return failure("switch_team_failed", err)
		}
		b.stopWorkspaceTerminals()
		b.resetChatControls()
		b.initializeMCP()
		return event{"ok": true, "status": b.status(), "cleared": true}
	}
	return failure("switch_team_failed", nil)
}
