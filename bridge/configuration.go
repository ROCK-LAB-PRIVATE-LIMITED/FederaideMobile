package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
)

func (b *bridge) saveAgent(req request) event {
	engine := b.engine
	if engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	var name struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(req.Agent, &name); err != nil || name.Name == "" {
		return failure("invalid_agent", nil)
	}
	agent, exists := engine.Agents.GetAgent(name.Name)
	if req.IsNew || !exists {
		agent = config.DefaultAgentConfig(name.Name)
	} else if req.OldName != "" && req.OldName != name.Name {
		return failure("agent_rename_unsupported", nil)
	}
	var secrets struct {
		APIKey       string `json:"api_key"`
		BackupAPIKey string `json:"backup_api_key"`
	}
	if json.Unmarshal(req.Agent, &agent) != nil || json.Unmarshal(req.Agent, &secrets) != nil ||
		strings.TrimSpace(agent.Model) == "" || strings.TrimSpace(agent.BaseURL) == "" {
		return failure("invalid_agent", nil)
	}
	if req.OldName != "" && req.OldName != name.Name && !req.IsNew {
		return failure("agent_rename_unsupported", nil)
	}
	saveCredentials := func() error {
		if secrets.APIKey != "" && secrets.APIKey != "CHATGPT_OAUTH_ACTIVE" {
			if err := engine.Keystore.SetAgentAPIKey(agent.Name, false, secrets.APIKey); err != nil {
				return err
			}
		}
		if secrets.BackupAPIKey != "" {
			return engine.Keystore.SetAgentAPIKey(agent.Name, true, secrets.BackupAPIKey)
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
	engine.SelectAgent(agent.Name)
	return event{"ok": true, "status": b.status()}
}

func (b *bridge) mcpConfiguration(req request) event {
	manager := b.engine.MCP
	if req.Action == "get_mcp_config" {
		raw, err := manager.LoadConfigRaw()
		if err != nil {
			return failure("mcp_config_failed", err)
		}
		return event{"ok": true, "config": raw}
	}
	if b.engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	if req.Action == "save_mcp_config" {
		if err := manager.SaveConfigRaw(req.Config); err != nil {
			return failure("mcp_config_failed", err)
		}
	}
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	defer cancel()
	tools, err := manager.LoadTools(ctx, true)
	if err != nil {
		return failure("mcp_config_failed", err)
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return event{"ok": true, "tools": names}
}

func (b *bridge) runOAuth() {
	defer b.oauthPending.Store(false)
	err := b.engine.OAuth.RunDeviceAuth(b.ctx, func(address, code string) {
		b.hooks.emit(event{"type": "oauth_prompt", "url": address, "user_code": code})
	})
	if err != nil {
		b.hooks.emit(event{"type": "oauth_result", "ok": false, "detail": err.Error()})
		return
	}
	b.hooks.emit(event{"type": "oauth_result", "ok": true})
}

func (b *bridge) manageTeam(req request) event {
	if b.engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	settings := config.LoadGlobalSettings()
	paths := b.engine.Paths
	dir := req.Path
	if req.Action == "save_team" {
		name := strings.TrimSpace(req.Name)
		if name == "" {
			return failure("invalid_team", nil)
		}
		if dir == "" {
			dir = config.SafeAgentName(name)
		}
		if !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "~/") {
			if !filepath.IsLocal(dir) || filepath.Clean(dir) == "." {
				return failure("invalid_team", nil)
			}
			dir = filepath.Join(config.SysDir(), "teams", dir)
		}
		dir = config.ExpandPath(dir)
		index := slices.IndexFunc(settings.RegisteredTeams, func(team config.TeamEntry) bool {
			return config.ExpandPath(team.Path) == dir
		})
		if index >= 0 {
			settings.RegisteredTeams[index].Name = name
		} else {
			settings.RegisteredTeams = append(settings.RegisteredTeams, config.TeamEntry{Name: name, Path: dir})
		}
		teamSettings := paths.LoadTeamSettingsAt(dir)
		teamSettings.TeamName = name
		if err := paths.SaveTeamSettingsAt(dir, teamSettings); err != nil {
			return failure("save_team_failed", err)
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
	if err := config.SaveGlobalSettings(settings); err != nil {
		return failure("save_team_failed", err)
	}
	return event{"ok": true, "teams": b.teams()}
}
