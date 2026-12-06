package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
)

type savedSession struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	NoMemory bool   `json:"is_nomem"`
	modified time.Time
}

func (b *bridge) sessions() []savedSession {
	paths := b.engine.Paths
	names := b.engine.Sessions.GetSessionNameMap()
	byID := make(map[string]savedSession)
	for _, dir := range []string{paths.SessionsDir(), paths.NoMemSessionsDir()} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".json") || !strings.HasPrefix(name, "sess_") {
				continue
			}
			id, agent, ok := strings.Cut(strings.TrimPrefix(name, "sess_"), "_")
			noMemory := id == "nomem"
			if noMemory {
				id, agent, ok = strings.Cut(agent, "_")
				id = "nomem_" + id
			}
			if !ok || agent == "" {
				continue
			}
			id = "sess_" + id
			info, err := entry.Info()
			if err != nil || info.ModTime().Before(byID[id].modified) {
				continue
			}
			title := names[id]
			if title == "" {
				title = info.ModTime().Format("2006-01-02 15:04")
			}
			byID[id] = savedSession{ID: id, Name: title, Path: filepath.Join(dir, name), NoMemory: noMemory, modified: info.ModTime()}
		}
	}
	list := make([]savedSession, 0, len(byID))
	for _, entry := range byID {
		list = append(list, entry)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].modified.After(list[j].modified)
	})
	return list
}

func (b *bridge) loadSession(path string) event {
	for _, entry := range b.sessions() {
		if path != entry.Path {
			continue
		}
		if err := b.engine.LoadChatFile(path); err != nil {
			return failure("session_load_failed", err)
		}
		agent := b.engine.ActiveAgent()
		history := b.engine.Sessions.GetHistory(agent.Name)
		messages := make([]event, 0, len(history))
		for _, message := range history {
			switch message.Role {
			case "ai":
				messages = append(messages, event{"header": agent.Name, "content": message.Content, "color": agent.Color})
			case "human":
				messages = append(messages, event{"header": config.LoadGlobalSettings().UserName, "content": message.Content})
			}
		}
		return event{"ok": true, "status": b.status(), "messages": messages}
	}
	return failure("session_load_failed", nil)
}

func (b *bridge) teams() []event {
	registered := config.LoadGlobalSettings().RegisteredTeams
	paths := b.engine.Paths
	teams := make([]event, 0, len(registered))
	for _, team := range registered {
		dir := config.ExpandPath(team.Path)
		settings := paths.LoadTeamSettingsAt(dir)
		teams = append(teams, event{"name": team.Name, "path": dir, "remote_url": settings.RemoteURL, "is_active": dir == paths.TeamDir()})
	}
	return teams
}

// Match the active @ or @@ token without expanding the rest of the prompt.
func (b *bridge) suggestions(value string) event {
	offset := strings.LastIndexAny(value, " \t\r\n") + 1
	token := value[offset:]
	matches := make([]event, 0)
	if strings.HasPrefix(token, "@") {
		marker := "@"
		if strings.HasPrefix(token, "@@") {
			marker = "@@"
		}
		query := strings.ToLower(strings.TrimPrefix(token, marker))
		for _, agent := range b.engine.Agents.AllAgents() {
			if strings.HasPrefix(strings.ToLower(agent.Name), query) {
				matches = append(matches, event{"match": marker + agent.Name + " ", "desc": agent.Model})
			}
		}
	}
	return event{"ok": true, "prefix": value[:offset], "matches": matches}
}
