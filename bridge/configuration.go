package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/gitrepo"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/mcp"
	"github.com/rock-lab/fedlite/internal/mesh"
	"github.com/rock-lab/fedlite/internal/teamgit"
)

func (b *bridge) saveAgent(req request) event {
	engine := b.engine
	var name struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(req.Agent, &name); err != nil || name.Name == "" {
		return failure("invalid_agent", nil)
	}
	running, queued, _, _ := engine.AgentTurnStatus()
	if slices.Contains(running, name.Name) || slices.Contains(queued, name.Name) {
		return failure("agent_in_use", nil)
	}
	agent, exists := engine.Agents.GetAgent(name.Name)
	if req.Action == "patch_agent_settings" && !exists {
		return failure("unknown_agent", nil)
	}
	if req.IsNew || !exists {
		agent = config.DefaultAgentConfig(name.Name)
	} else if req.OldName != "" && req.OldName != name.Name {
		return failure("agent_rename_unsupported", nil)
	}
	var form struct {
		SubagentMaxTokens *int              `json:"subagent_max_tokens"`
		APIKey            string            `json:"api_key"`
		BackupAPIKey      string            `json:"backup_api_key"`
		ToolPermissions   map[string]string `json:"tool_permissions"`
	}
	if json.Unmarshal(req.Agent, &agent) != nil || json.Unmarshal(req.Agent, &form) != nil ||
		strings.TrimSpace(agent.Model) == "" || strings.TrimSpace(agent.BaseURL) == "" {
		return failure("invalid_agent", nil)
	}
	if agent.AffectDurations != agent.AffectDurations.Effective() {
		return failure("invalid_agent", nil)
	}
	if (agent.AffectHistory != "ephemeral" && agent.AffectHistory != "persistent") || (agent.AffectPosition != "prefix" && agent.AffectPosition != "suffix") {
		return failure("invalid_agent", nil)
	}
	if agent.TimeoutSeconds != agent.RequestTimeoutSeconds() || len(strings.Fields(agent.ReasoningEffort)) > 1 {
		return failure("invalid_agent", nil)
	}
	switch strings.ToLower(strings.TrimSpace(agent.ReasoningEffort)) {
	case "":
		agent.ReasoningEffort = "none"
	case "none", "low", "medium", "high":
		agent.ReasoningEffort = strings.ToLower(strings.TrimSpace(agent.ReasoningEffort))
	default:
		agent.ReasoningEffort = strings.TrimSpace(agent.ReasoningEffort)
	}
	if form.SubagentMaxTokens != nil && *form.SubagentMaxTokens < config.MinSubagentMaxTokens {
		return failure("subagent_context_invalid", nil)
	}
	if req.OldName != "" && req.OldName != name.Name && !req.IsNew {
		return failure("agent_rename_unsupported", nil)
	}
	for tool, value := range form.ToolPermissions {
		var permission config.ToolPermission
		switch value {
		case "default":
			permission = config.ToolDefault
		case "safe":
			permission = config.ToolSafe
		case "disabled":
			permission = config.ToolDisabled
		default:
			return failure("invalid_agent", nil)
		}
		agent.SetToolPermission(tool, permission)
	}

	enableMobileDisplayByDefault(&agent)
	saveCredentials := func() error {
		primary := agent
		primary.UseBackup = false
		oauth := llm.IsChatGPTOAuthAgent(primary)
		if oauth {
			form.APIKey = llm.ChatGPTOAuthMarkerKey
		}
		clearMarker := !oauth && engine.Keystore.GetAgentAPIKey(agent.Name, false) == llm.ChatGPTOAuthMarkerKey
		if !oauth && form.APIKey == llm.ChatGPTOAuthMarkerKey {
			form.APIKey = ""
		}
		if form.APIKey != "" || clearMarker {
			if err := engine.Keystore.SetAgentAPIKey(agent.Name, false, form.APIKey); err != nil {
				return err
			}
		}
		if form.BackupAPIKey != "" {
			return engine.Keystore.SetAgentAPIKey(agent.Name, true, form.BackupAPIKey)
		}
		return nil
	}
	var err error
	if req.IsNew || !exists {
		err = engine.Agents.AddAgent(agent, saveCredentials)
	} else {
		if err = saveCredentials(); err == nil {
			err = engine.Agents.SaveAgent(agent)
		}
	}
	if err != nil {
		return failure("save_agent_failed", err)
	}
	if req.Action != "patch_agent_settings" || engine.ActiveAgent().Name == agent.Name {
		engine.SelectAgent(agent.Name)
	}
	return event{"ok": true, "status": b.status()}
}

func (b *bridge) mcpConfiguration(req request) event {
	manager := b.engine.MCP
	team := b.engine.Paths.TeamDir()
	if req.Action == "get_mcp_config" {
		raw, err := manager.LoadConfigRawForTeam(team)
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		return event{"ok": true, "config": raw, "team": team}
	}
	if b.engine.IsBusy() || b.mcpSetupPending() {
		return failure("engine_busy", nil)
	}
	if req.Path != team {
		return failure("mcp_setup_scope", nil)
	}
	if req.Action == "save_mcp_config" {
		merged, err := mobileDisplayConfig(req.Config)
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		if err := manager.SaveConfigRawForTeam(team, merged); err != nil {
			return failure("mcp_config_failed", err)
		}
	}
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	defer cancel()
	tools, err := manager.LoadToolsForTeam(ctx, team, true)
	if err != nil && req.Action != "save_mcp_config" {
		return failure("mcp_config_failed", err)
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return event{"ok": true, "tools": names, "refresh_failed": err != nil}
}

func (b *bridge) mcpCommands(req request) event {
	manager := b.engine.MCP
	if req.Action == "get_mcp_commands" {
		tools := make([]string, 0)
		for _, tool := range manager.AllTools() {
			tools = append(tools, tool.Name)
		}
		sort.Strings(tools)
		_, servers, _ := b.mcpServerDocument()
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)
		return event{"ok": true, "tools": tools, "servers": names}
	}

	if b.engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	if strings.TrimSpace(req.Name) == "" {
		return failure("mcp_config_failed", nil)
	}
	switch req.Operation {
	case "add", "del":
		team := b.engine.Paths.TeamDir()
		doc, servers, err := b.mcpServerDocument()
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		if req.Operation == "del" {
			delete(servers, req.Name)
		} else {
			if req.Text == "" {
				return failure("mcp_config_failed", nil)
			}
			server := mcp.ServerConfig{}
			if strings.HasPrefix(req.Text, "http://") || strings.HasPrefix(req.Text, "https://") {
				server.URL = req.Text
			} else {
				server.Command, server.Args = req.Text, req.Args
			}
			encoded, err := json.Marshal(server)
			if err != nil {
				return failure("mcp_config_failed", err)
			}
			servers[req.Name] = encoded
		}
		doc["mcpServers"], err = json.Marshal(servers)
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		updated, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		return b.mcpConfiguration(request{Action: "save_mcp_config", Path: team, Config: string(updated)})
	case "enable", "disable", "safe_allow", "safe_remove":
		if _, ok := manager.GetTool(req.Name); !ok {
			return failure("unknown_mcp_tool", nil)
		}
		agent := b.engine.ActiveAgent()
		if agent.Name == "" {
			return failure("unknown_agent", nil)
		}
		permission := agent.ConfiguredToolPermission(req.Name)
		switch req.Operation {
		case "enable":
			if permission == config.ToolDisabled {
				permission = config.ToolDefault
			}
		case "disable":
			permission = config.ToolDisabled
		case "safe_allow":
			permission = config.ToolSafe
		case "safe_remove":
			if permission == config.ToolSafe {
				permission = config.ToolDefault
			}
		}
		agent.SetToolPermission(req.Name, permission)
		if err := b.engine.Agents.SaveAgent(agent); err != nil {
			return failure("save_agent_failed", err)
		}
		b.engine.SelectAgent(agent.Name)
		return event{"ok": true}
	default:
		return failure("unknown_action", nil)
	}
}

func (b *bridge) mcpServerDocument() (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	raw, err := b.engine.MCP.LoadConfigRaw()
	if err != nil {
		return nil, nil, err
	}
	doc := make(map[string]json.RawMessage)
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, nil, err
		}
	}
	if doc == nil {
		doc = make(map[string]json.RawMessage)
	}
	servers := make(map[string]json.RawMessage)
	if encoded := doc["mcpServers"]; len(encoded) > 0 {
		if err := json.Unmarshal(encoded, &servers); err != nil {
			return nil, nil, err
		}
	}
	if servers == nil {
		servers = make(map[string]json.RawMessage)
	}
	return doc, servers, nil
}

func (b *bridge) runOAuth(mode string, inChat bool) {
	defer b.oauthPending.Store(false)
	err := b.engine.OAuth.RunAuth(b.ctx, mode, func(address, code string) {
		b.hooks.emit(event{"type": "oauth_prompt", "url": address, "user_code": code, "in_chat": inChat})
	})
	if err != nil {
		b.hooks.emit(event{"type": "oauth_result", "ok": false, "detail": err.Error(), "in_chat": inChat})
		return
	}
	b.hooks.emit(event{"type": "oauth_result", "ok": true, "in_chat": inChat})
}

func (b *bridge) manageTeam(req request) event {
	if b.engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	settings := config.LoadGlobalSettings()
	paths := b.engine.Paths
	dir := req.Path
	switchActive := false
	var moveTo string
	if req.Action == "save_team" || req.Action == "restore_team" || req.Action == "check_team_folder" {
		name := strings.TrimSpace(req.Name)
		if req.Action == "restore_team" {
			if req.TeamForm.Remote == "" {
				return failure("team_restore_failed", nil)
			}
			if name == "" && dir != "" {
				name = filepath.Base(dir)
			}
			// The restored repository owns its charter.
			req.TeamForm.Identity = nil
		}
		if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
			return failure("invalid_team", nil)
		}
		if dir == "" {
			if req.SourcePath != "" {
				return failure("team_folder_unavailable", nil)
			}
			dir = config.SafeAgentName(name)
		}
		if !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "~/") {
			if !filepath.IsLocal(dir) || filepath.Clean(dir) == "." {
				return failure("invalid_team", nil)
			}
			dir = filepath.Join(config.SysDir(), "teams", dir)
		}
		dir = config.ExpandPath(dir)
		if req.TeamForm.Identity != nil && len(*req.TeamForm.Identity) > 1<<20 {
			return failure("save_team_failed", nil)
		}
		index := slices.IndexFunc(settings.RegisteredTeams, func(team config.TeamEntry) bool {
			return config.ExpandPath(team.Path) == dir
		})
		if req.SourcePath != "" {
			source := config.ExpandPath(req.SourcePath)
			original := slices.IndexFunc(settings.RegisteredTeams, func(team config.TeamEntry) bool {
				return config.ExpandPath(team.Path) == source
			})
			if original < 0 || req.Action == "restore_team" {
				return failure("invalid_team", nil)
			}
			if source != dir {
				if index >= 0 {
					return failure("team_folder_registered", nil)
				}
				info, err := os.Lstat(dir)
				if os.IsNotExist(err) {
					moveTo = dir
				} else if err != nil || !info.IsDir() {
					return failure("team_folder_unavailable", nil)
				} else {
					switchActive = source == paths.TeamDir()
				}
			}
			index = original
		} else if index >= 0 {
			return failure("team_folder_registered", nil)
		}
		source := ""
		if index >= 0 {
			source = config.ExpandPath(settings.RegisteredTeams[index].Path)
		}
		movingFrom := ""
		if moveTo != "" {
			movingFrom = source
		}
		if !uniqueTeamTagExcept(settings.RegisteredTeams, dir, movingFrom) {
			return failure("team_tag_collision", nil)
		}
		if config.TeamConflict(settings.RegisteredTeams, name, dir, source) {
			return failure("team_name_conflict", nil)
		}
		mode := ""
		if source != "" && source != dir {
			mode = "rebind"
			if moveTo != "" {
				mode = "move"
			}
		}
		if req.Action == "check_team_folder" {
			return event{"ok": true, "folder_mode": mode, "path": dir, "source_path": source}
		}
		if req.Operation != mode {
			return failure("team_folder_changed", nil)
		}
		entry := config.TeamEntry{Name: name, Path: dir}
		// Apply edits to the source before moving it. The core owns the move,
		// including local key bindings and the active database connections.
		if moveTo != "" {
			dir = source
		}
		if index >= 0 {
			settings.RegisteredTeams[index] = entry
		} else {
			settings.RegisteredTeams = append(settings.RegisteredTeams, entry)
		}
		submitted := req.TeamForm
		if submitted.Remote == "" && (submitted.GitPAT != "" || submitted.GitUser != "") {
			submitted.Remote, _ = teamgit.TeamGitRemote(paths, nil, dir)
		}
		checked, denied := checkTeamAccess(submitted)
		if denied != nil {
			return denied
		}
		if req.Action == "save_team" && req.TeamForm.Remote != "" && strings.TrimSpace(req.TeamForm.GitPAT) == "" {
			previous, _ := teamgit.TeamGitRemote(paths, nil, dir)
			target, _ := gitauth.ValidateRemoteURL(req.TeamForm.Remote)
			if previous != "" && previous != target {
				return failure("team_token_required", nil)
			}
		}
		if req.Action == "restore_team" {
			if !termuxGitAvailable() {
				return failure("team_git_missing", nil)
			}
			if index >= 0 {
				return failure("team_folder_registered", nil)
			}
			if err := cloneTeam(dir, req.TeamForm, func() {
				b.hooks.emit(event{"type": "error", "code": "ide_git_credential_alert"})
			}); err != nil {
				if _, blocked := err.(gitauth.AccessError); blocked {
					return accessFailure(err)
				}
				return failure("team_restore_failed", nil)
			}
		}
		teamSettings := paths.LoadTeamSettingsAt(dir)
		previousSettings := teamSettings
		teamSettings.TeamName = name
		if err := paths.SaveTeamSettingsAt(dir, teamSettings); err != nil {
			return failure("save_team_failed", nil)
		}
		if err := b.saveTeamDetails(dir, req.TeamForm); err != nil {
			return failure("save_team_failed", nil)
		}
		// The credentials have already been scoped. A settings-only update
		// through the upstream helpers leaves those keyring entries intact.
		if req.TeamForm.Remote != "" {
			if err := checked.Save(paths, nil, "", nil, dir); err != nil {
				return failure("save_team_failed", nil)
			}
		}
		if req.TeamForm.Relay != "" {
			if err := mesh.SaveRelayRemote(paths, nil, req.TeamForm.Relay, "", nil, dir); err != nil {
				return failure("save_team_failed", nil)
			}
		}
		if f := req.TeamForm; f.WorkspaceRemote != "" || f.WorkspaceUser != "" || f.WorkspacePAT != "" {
			url := f.WorkspaceRemote
			if url == "" {
				url = paths.LoadTeamSettingsAt(dir).WorkspaceRemote
			}
			if url == "" || !termuxGitAvailable() {
				return failure("workspace_git_failed", nil)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			saveRemote := gitrepo.SaveWorkspaceRemote
			if req.Action == "save_team" && teamSettings.WorkspaceRemote == "" {
				saveRemote = gitrepo.SetupWorkspaceRemote
			}
			if err := saveRemote(ctx, paths, b.engine.Keystore, dir, url, f.WorkspaceUser, []byte(f.WorkspacePAT)); err != nil {
				return failure("workspace_git_failed", nil)
			}
		}
		if moveTo != "" {
			if dir == paths.TeamDir() {
				b.stopReindex()
			}
			if err := b.engine.MoveTeamFolder(dir, moveTo, settings); err != nil {
				if _, statErr := os.Stat(dir); statErr == nil {
					_ = paths.SaveTeamSettingsAt(dir, previousSettings)
				}
				return failure("team_move_failed", nil)
			}
			dir = moveTo
		}
	} else {
		if dir == "" || req.Purge {
			return failure("invalid_team", nil)
		}
		dir = config.ExpandPath(dir)
		if dir == paths.TeamDir() {
			return failure("active_team", nil)
		}
		settings.RegisteredTeams = slices.DeleteFunc(settings.RegisteredTeams, func(team config.TeamEntry) bool {
			return config.ExpandPath(team.Path) == dir
		})
	}
	if switchActive {
		b.stopReindex()
		if err := b.engine.SwitchTeam(dir, ""); err != nil {
			return failure("switch_team_failed", err)
		}
		settings.ActiveTeamDir = dir
		b.stopWorkspaceTerminals()
		b.resetChatControls()
	}
	if moveTo == "" {
		if err := config.SaveGlobalSettings(settings); err != nil {
			return failure("save_team_failed", nil)
		}
	}
	if switchActive {
		b.initializeMCP()
	}
	teams := b.teams()
	if req.Action == "save_team" || req.Action == "restore_team" {
		for _, team := range teams {
			if team["path"] == dir {
				result := event{"ok": true, "teams": teams, "editing_team": b.teamDetails(team)}
				if switchActive || moveTo != "" && dir == paths.TeamDir() {
					result["cleared"], result["status"] = switchActive, b.status()
				}
				return result
			}
		}
	}
	return event{"ok": true, "teams": teams}
}
