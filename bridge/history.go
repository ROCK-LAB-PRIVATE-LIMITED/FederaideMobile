package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/session"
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
		return b.currentChat()
	}
	return failure("session_load_failed", nil)
}

func (b *bridge) currentChat() event {
	agent := b.engine.ActiveAgent()
	history := b.engine.Sessions.GetHistory(agent.Name)
	settings := config.LoadGlobalSettings()
	messages := make([]event, 0, len(history))
	for _, message := range history {
		switch message.Role {
		case "ai":
			calls := make(map[string]map[string]any)
			for _, call := range message.ToolCalls {
				calls[call.ID] = call.Args
			}
			for _, output := range message.ToolOutputs {
				if session.PrivateInternalTools[output.Name] {
					continue
				}
				safe := make(map[string]any)
				args := calls[output.ToolCallID]
				// Omit terminal replies and credentials from historical cards.
				for _, key := range []string{"command", "session_id", "tasks", "task_description", "stop_criteria", "worker_id", "filepath", "search", "replace", "content", "query", "url"} {
					if value, ok := args[key]; ok {
						safe[key] = value
					}
				}
				messages = append(messages, event{"type": "tool_call", "agent": agent.Name, "tool_name": output.Name, "arguments": safe})
				content := output.Content
				if content == "" {
					content = output.CompressedContent
				}
				messages = append(messages, event{"type": "tool_result", "agent": agent.Name, "color": agent.Color, "tool_name": output.Name, "summary": content})
			}
			if content := affect.StripAffectTags(message.Content); strings.TrimSpace(content) != "" {
				messages = append(messages, event{"role": "agent", "header": agent.Name, "content": content, "color": agent.Color})
			}
		case "human":
			appendHumanReplay(&messages, message.Content, settings, b.engine)
		}
	}
	return event{"ok": true, "status": b.status(), "messages": messages}
}

func appendHumanReplay(messages *[]event, content string, settings config.GlobalSettings, engine *orchestrator.Orchestrator) {
	if strings.HasPrefix(content, "<AGENT_INTERCOM") {
		open, rest, ok := strings.Cut(content, ">")
		if !ok {
			return
		}
		attr := `sender="`
		if strings.HasPrefix(open, "<AGENT_INTERCOM_TOOL_RESPONSE") {
			attr = `agent="`
		}
		_, sender, _ := strings.Cut(open, attr)
		sender, _, _ = strings.Cut(sender, `"`)
		agent, _ := engine.Agents.GetAgent(sender)
		if strings.HasPrefix(open, "<AGENT_INTERCOM_TOOL_RESPONSE") {
			_, name, _ := strings.Cut(open, `tool="`)
			name, _, _ = strings.Cut(name, `"`)
			switch name {
			case "run_terminal_command", "resume_terminal_command", "dispatch_subagent":
				*messages = append(*messages, event{"type": "tool_result", "agent": sender, "color": agent.Color,
					"tool_name": name, "summary": strings.TrimSpace(strings.TrimSuffix(rest, "</AGENT_INTERCOM_TOOL_RESPONSE>"))})
			}
			return
		}
		body := affect.StripAffectTags(strings.TrimSpace(strings.TrimSuffix(rest, "</AGENT_INTERCOM>")))
		if body != "" && sender != "" {
			*messages = append(*messages, event{"role": "agent", "header": sender, "content": body, "color": agent.Color})
		}
		return
	}
	*messages = append(*messages, event{"role": "user", "header": settings.UserName, "content": content, "color": settings.UserColor})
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
		if marker == "@" && offset == 0 {
			for _, target := range []string{"@team", "@room", "@resume"} {
				if strings.HasPrefix(target, "@"+query) {
					matches = append(matches, event{"match": target + " "})
				}
			}
		}
		for _, agent := range b.engine.Agents.AllAgents() {
			if strings.HasPrefix(strings.ToLower(agent.Name), query) {
				matches = append(matches, event{"match": marker + agent.Name + " ", "desc": agent.Model})
			}
		}
	}
	return event{"ok": true, "prefix": value[:offset], "matches": matches, "value": value}
}

// Fedlite hooks cap live summaries. Recover an exact matching report after
// the orchestrator has committed the full tool result to this conversation.
func (b *bridge) workerReport(req request) event {
	if req.SessionID != b.engine.Sessions.CurrentSessionID() || req.Text == "" {
		return failure("worker_report_unavailable", nil)
	}
	history := b.engine.Sessions.GetHistory(req.Name)
	for index := len(history) - 1; index >= 0; index-- {
		message := history[index]
		if message.Role != "ai" {
			continue
		}
		for _, output := range message.ToolOutputs {
			if output.Name == "dispatch_subagent" && strings.HasPrefix(output.Content, req.Text) {
				return event{"ok": true, "value": req.Value, "content": output.Content}
			}
		}
		// Only resolve results from the most recent assistant turn.
		break
	}
	return event{"ok": true, "value": req.Value}
}
