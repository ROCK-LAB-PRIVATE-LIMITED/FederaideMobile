package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/memory"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/session"
)

func (b *bridge) memorySnapshot() event {
	engine := b.engine
	name := engine.ActiveAgent().Name
	result := event{"ok": true, "skills": memory.ListPassiveSkillNames(engine.Paths, name),
		"is_nomem": engine.Sessions.IsNoMemory()}
	if engine.Sessions.IsNoMemory() {
		return result
	}
	status := engine.Memory.DiagnosticStatus()
	result["embedding"] = event{"provider": status.ResolvedProvider, "model": status.Model, "ready": status.Ready, "indexed": status.IndexedRows}

	dir := filepath.Join(engine.Paths.AgentsDir(), "memory", config.SafeAgentName(name))
	for key, filename := range map[string]string{"facts": "MEMORY.json", "preferences": "USER.json"} {
		var items []memory.Memorylet
		if raw, err := os.ReadFile(filepath.Join(dir, filename)); err == nil {
			if json.Unmarshal(raw, &items) == nil {
				result[key] = items
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "QUAGMIRES.md")); err == nil {
		result["quagmires"] = strings.TrimSpace(string(raw))
	}
	return result
}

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
		return b.loadedSession()
	}
	return failure("session_load_failed", nil)
}

func (b *bridge) resumeSession() event {
	// An Activity can reconnect to a bridge with a live turn. Keep that chat
	// intact rather than loading its saved history over the running agent.
	engine := b.engine
	current := b.currentChat()
	if engine.IsBusy() || len(current["messages"].([]event)) != 0 {
		return current
	}
	for _, entry := range b.sessions() {
		if entry.ID == b.engine.Sessions.CurrentSessionID() {
			continue
		}
		if err := b.engine.ResumeLast(1); err != nil {
			current["resume_failed"] = true
			return current
		}
		return b.loadedSession()
	}
	return current
}

func (b *bridge) loadedSession() event {
	// Replay the loaded owner's history even if the default never joined it.
	owner := b.engine.ActiveAgent()
	b.resetChatControls()
	result := b.chatForAgent(owner)
	active := b.engine.ActiveAgent()
	sessions := b.engine.Sessions
	if active.Name != owner.Name && len(sessions.GetHistory(active.Name)) == 0 {
		// Let the default continue this chat using Fedlite's intercom and
		// tool-visibility rules for agents joining an existing conversation.
		sessions.JoinConversation(owner.Name, active, b.engine.Agents.AllAgents())
	}
	return result
}

func (b *bridge) currentChat() event {
	return b.chatForAgent(b.engine.ActiveAgent())
}

func (b *bridge) chatForAgent(agent config.AgentConfig) event {
	history := b.engine.Sessions.GetHistory(agent.Name)
	settings := config.LoadGlobalSettings()
	messages := make([]event, 0, len(history))
	secrets, err := b.engine.Keystore.ManagedSecretFilter(b.engine.Paths.TeamDir())
	if err != nil {
		return event{"ok": true, "status": b.status(), "messages": messages}
	}
	for i := 0; i < len(history); i++ {
		message := history[i]
		message.Content = secrets.Redact(message.Content)
		switch message.Role {
		case "ai":
			calls := make(map[string]map[string]any)
			for _, call := range message.ToolCalls {
				calls[call.ID] = call.Args
			}
			for _, output := range message.ToolOutputs {
				if !session.PrivateInternalTools[output.Name] {
					safe := make(map[string]any)
					args := calls[output.ToolCallID]
					// Omit terminal replies and credentials from historical cards.
					for _, key := range []string{"command", "session_id", "tasks", "task_description", "stop_criteria", "worker_id", "filepath", "path", "search", "replace", "content", "query", "topic", "url", "target_team", "skill_name", "section", "wait_only", "send_eof", "terminate", "ask_user"} {
						if value, ok := args[key]; ok {
							safe[key] = value
						}
					}
					messages = append(messages, event{"type": "tool_call", "agent": agent.Name, "color": agent.Color, "tool_name": output.Name, "arguments": secrets.RedactArguments(safe)})
					content := output.Content
					if content == "" {
						content = output.CompressedContent
					}
					messages = append(messages, hideSearchResult(event{"type": "tool_result", "agent": agent.Name, "color": agent.Color, "tool_name": output.Name, "summary": secrets.Redact(content)}))
				}
				for _, remark := range output.UserRemarks {
					messages = append(messages, replayUserMessage(secrets.Redact(remark), settings))
				}
			}
			if content := affect.StripAffectTags(message.Content); strings.TrimSpace(content) != "" {
				messages = append(messages, event{"role": "agent", "header": agent.Name, "content": content, "color": agent.Color})
			}
		case "human":
			item := humanReplayMessage(message.Content, settings, b.engine)
			if item["role"] == "agent" {
				// Fedlite puts shared tool results immediately after the sender's reply in storage.
				// Replay them first, as they appeared during the turn.
				for i+1 < len(history) && history[i+1].Role == "human" {
					tool := humanReplayMessage(secrets.Redact(history[i+1].Content), settings, b.engine)
					if tool["type"] != "tool_result" || tool["agent"] != item["header"] {
						break
					}
					messages = appendHumanReplay(messages, tool)
					i++
				}
			}
			messages = appendHumanReplay(messages, item)
		}
	}
	return event{"ok": true, "status": b.status(), "messages": messages}
}

func humanReplayMessage(content string, settings config.GlobalSettings, engine *orchestrator.Orchestrator) event {
	if strings.HasPrefix(content, "<AGENT_INTERCOM ") || strings.HasPrefix(content, "<AGENT_INTERCOM_TOOL_RESPONSE ") {
		open, rest, ok := strings.Cut(content, ">")
		if !ok {
			return nil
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
			return event{"type": "tool_result", "agent": sender, "color": agent.Color,
				"tool_name": name, "summary": strings.TrimSpace(strings.TrimSuffix(rest, "</AGENT_INTERCOM_TOOL_RESPONSE>"))}
		}
		body := affect.StripAffectTags(strings.TrimSpace(strings.TrimSuffix(rest, "</AGENT_INTERCOM>")))
		if body != "" && sender != "" {
			return event{"role": "agent", "header": sender, "content": body, "color": agent.Color}
		}
		return nil
	}
	return replayUserMessage(content, settings)
}

func appendHumanReplay(messages []event, item event) []event {
	if item == nil {
		return messages
	}
	if item["type"] == "tool_result" {
		switch item["tool_name"] {
		case "run_terminal_command", "resume_terminal_command", "resume_background_terminal", "background_terminal_job", "dispatch_subagent", "perform_research":
		default:
			return messages
		}
	}
	return append(messages, item)
}

func replayUserMessage(content string, settings config.GlobalSettings) event {
	body := session.StripUserPromptTime(content)
	msg := event{"role": "user", "header": settings.UserName, "content": body, "color": settings.UserColor}
	for _, layout := range []string{session.UserPromptTimeLayout, "[Time: 15:04 Date: 01/02/2006]\n"} {
		if at, err := time.ParseInLocation(layout, strings.TrimSuffix(content, body), time.Local); err == nil {
			msg["registered_at"] = at.UnixMilli()
			break
		}
	}
	return msg
}

func (b *bridge) teams() []event {
	registered := config.LoadGlobalSettings().RegisteredTeams
	paths := b.engine.Paths
	teams := make([]event, 0, len(registered))
	for _, team := range registered {
		dir := config.ExpandPath(team.Path)
		teams = append(teams, event{"name": team.Name, "path": dir, "is_active": dir == paths.TeamDir()})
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

var toolOutputImages = regexp.MustCompile(`\[ImageBase64:\s*[^\]]+\]`)
var toolOutputDataURLs = regexp.MustCompile(`data:image/[a-zA-Z]+;base64,[A-Za-z0-9+/=\s]{20,}`)
var toolMediaReferences = regexp.MustCompile(`\[(?:Attached Image|ImageBase64):\s*([^\]]+)\]`)

// Match the live hook's sanitized prefix once Fedlite has saved the result.
func (b *bridge) toolOutput(req request) event {
	result := event{"ok": true, "value": req.Value}
	if req.Operation == "search_web" || req.SessionID == "" || req.SessionID != b.engine.Sessions.CurrentSessionID() || req.Text == "" ||
		req.Operation == "" || session.PrivateInternalTools[req.Operation] {
		return result
	}
	history := b.engine.Sessions.GetHistory(req.Name)
	var match string
	var rawMatch string
	for index := len(history) - 1; index >= 0; index-- {
		message := history[index]
		if message.Role != "ai" {
			continue
		}
		for _, output := range message.ToolOutputs {
			if output.Name != req.Operation {
				continue
			}
			content := output.Content
			if output.CompressedContent != "" {
				content = output.CompressedContent
			}
			content = toolOutputImages.ReplaceAllString(content, "[ImageBase64: <data_transmitted>]")
			content = toolOutputDataURLs.ReplaceAllString(content, "<base64_data_omitted>")
			if !strings.HasPrefix(content, req.Text) {
				continue
			}
			if match != "" && match != content {
				return result
			}
			if match != "" && rawMatch != output.Content {
				return result
			}
			match = content
			rawMatch = output.Content
		}
	}
	if match != "" {
		result["content"] = match
		if rawMatch != "" && rawMatch != match {
			preview := toolOutputImages.ReplaceAllString(rawMatch, "")
			preview = toolOutputDataURLs.ReplaceAllString(preview, "")
			result["preview_text"] = recoveredOutputPreview(req.Operation, preview)
		}
		if req.WithMedia {
			var images []string
			for _, tag := range toolMediaReferences.FindAllStringSubmatch(rawMatch, -1) {
				images = append(images, strings.TrimSpace(tag[1]))
			}
			result["media"] = images
		}
	}
	return result
}

func recoveredOutputPreview(tool, text string) string {
	lines := 3
	switch tool {
	case "run_terminal_command", "resume_terminal_command", "resume_background_terminal", "background_terminal_job":
		lines = 1
		if strings.HasPrefix(text, "[TERMINAL PAUSED") {
			_, text, _ = strings.Cut(text, "\nIntermediate Output:\n")
			text, _, _ = strings.Cut(text, "\n\nCall ")
			text, _, _ = strings.Cut(text, "\n\nAvailable Actions:")
		}
		text = strings.TrimPrefix(text, "OUTPUT:\n")
		if before, after, ok := strings.Cut(text, "\nEXIT_ERROR:"); ok && !strings.Contains(strings.TrimRight(after, "\r\n"), "\n") {
			text = before
		}
	}
	text = strings.TrimRight(text, "\n\r")
	end := len(text)
	for range lines {
		at := strings.LastIndexByte(text[:end], '\n')
		if at < 0 {
			return text
		}
		end = at
	}
	return text[end+1:]
}
