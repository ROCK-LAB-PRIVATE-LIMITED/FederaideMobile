package main

import (
	"context"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/i18n"
	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/session"
	"github.com/rock-lab/fedlite/internal/voxfederaide"
)

type interactionReply struct {
	approved bool
	text     string
	action   string
}

type bridgeHooks struct {
	merges             []pendingMerge
	scopeSession       func() string
	interactionOwner   *bridgeHooks
	proposals          map[string]scheduleProposal
	backgroundMu       sync.Mutex
	backgroundSessions map[string]*backgroundSession
	backgroundOrder    []string
	ctx                context.Context
	emit               func(event)
	nextID             atomic.Uint64
	mu                 sync.Mutex
	active             map[string]chan interactionReply
	paths              atomic.Pointer[config.Paths]
	terminalWatches    map[[2]string]func()
	voiceReplies       map[string]voiceReply
	voiceStreams       map[string]voiceStream
}

type voiceStream struct {
	text  string
	lines int
}

type voiceReply struct {
	text     string
	snapshot *affect.AffectSnapshot
}

var _ react.Hooks = (*bridgeHooks)(nil)

type bridgeTurnHooks interface {
	react.Hooks
	OnVoiceReply(config.AgentConfig, string, *affect.AffectSnapshot)
	OnTerminalFileChanges(string, string, string)
	OnSubagentProgress(react.SubagentProgress)
	OnToolPreview(string, string, string)
}

type scopedBridgeHooks struct{ *sessionEvents }

type sessionEvents struct {
	bridgeTurnHooks
	owner   *bridgeHooks
	session *session.SessionManager
}

func (h *bridgeHooks) ForSession(sm *session.SessionManager) react.Hooks {
	// Apply Fedlite's normal event guards, then expose the foreground
	// scheduling hook, which is outside the core Hooks interface.
	scoped := react.ScopeHooks(struct{ bridgeTurnHooks }{h}, sm)
	events := &sessionEvents{bridgeTurnHooks: scoped.(bridgeTurnHooks), owner: h, session: sm}
	if h.scopeSession == nil {
		return events
	}
	return &scopedBridgeHooks{events}
}

func (h *sessionEvents) OnProviderRetry(retry *react.ProviderRetry, waiting bool) {
	if h.session.IsCurrent() {
		h.owner.OnProviderRetry(retry, waiting)
	}
}

func (h *sessionEvents) OnAgentActivity(agent, phase string) {
	if h.session.IsCurrent() {
		h.owner.OnAgentActivity(agent, phase)
	}
}

func (h *bridgeHooks) OnAgentActivity(agent, phase string) {
	h.emit(event{"type": "agent_activity", "agent": agent, "phase": phase})
}

func (h *scopedBridgeHooks) ProposeSchedule(ctx context.Context, agent, prompt string, start time.Time, repeat string) bool {
	return h.session.IsCurrent() && h.owner.proposeSchedule(ctx, agent, prompt, start, repeat, h.session.TeamDir(), h.session.CurrentSessionID())
}

var searchThrottle = regexp.MustCompile("Throttling search to prevent abuse \\(sleeping ([0-9]+)s\\)")

func (h *bridgeHooks) OnTurnStart(agent string) {
	h.mu.Lock()
	delete(h.voiceReplies, agent)
	h.mu.Unlock()
	h.emit(event{"type": "turn_start", "at": time.Now().UnixMilli(), "agent": agent})
}

func (h *bridgeHooks) OnVoiceReply(agent config.AgentConfig, text string, snapshot *affect.AffectSnapshot) {
	h.mu.Lock()
	if h.voiceReplies == nil {
		h.voiceReplies = make(map[string]voiceReply)
	}
	h.voiceReplies[agent.Name] = voiceReply{voxfederaide.SpokenText(text), snapshot}
	h.mu.Unlock()
	h.emit(event{"type": "voice_reply", "agent": agent.Name, "content": text})
}

func (h *bridgeHooks) takeVoiceSnapshot(agent string, text string) *affect.AffectSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	reply := h.voiceReplies[agent]
	delete(h.voiceReplies, agent)
	if reply.text == text {
		return reply.snapshot
	}
	return nil
}

func (h *bridgeHooks) OnSubagentProgress(progress react.SubagentProgress) {
	var phase string
	switch progress.Phase {
	case react.SubagentQueued:
		phase = "queued"
	case react.SubagentThinking:
		phase = "thinking"
	case react.SubagentTool:
		phase = "tool"
	case react.SubagentReporting:
		phase = "reporting"
	case react.SubagentScreening:
		phase = "screening"
	case react.SubagentComplete:
		phase = "complete"
	case react.SubagentFailed:
		phase = "failed"
	case react.SubagentRetrying:
		phase = "retrying"
	case react.SubagentDone:
		phase = "done"
	default:
		return
	}
	msg := event{"type": "subagent_progress", "worker": progress.WorkerID, "worker_progress_id": strconv.FormatUint(progress.ID, 10),
		"agent": progress.Agent, "phase": phase, "tool_name": progress.Tool, "remaining": progress.RemainingPct}
	if progress.EvidenceTarget > 0 {
		msg["research_task"] = progress.ResearchTask
		msg["evidence_tokens"] = progress.EvidenceTokens
		msg["evidence_target"] = progress.EvidenceTarget
		detail := progress.Detail
		if u, err := url.Parse(detail); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
			detail = u.String()
		}
		msg["detail"] = detail
	}
	h.emit(msg)
}

func (h *bridgeHooks) OnTurnEnd(agent string) {
	h.finishTerminalWatch(agent, "run_terminal_command")
	h.finishTerminalWatch(agent, "resume_terminal_command")
	h.finishTerminalWatch(agent, "resume_background_terminal")
	h.emit(event{"type": "turn_end", "at": time.Now().UnixMilli(), "agent": agent})
}

func (h *bridgeHooks) OnLog(agent, text string) {
	if agent == "SECURITY" && (text == gitauth.PublicTeam.Error() || text == gitauth.UnknownTeam.Error()) {
		h.emit(event{"type": "notice", "content": text, "error": true})
		return
	}
	workerTool := i18n.Tf("log_subagent_tool", "Subagent tool: %s", "")
	if tool, ok := strings.CutPrefix(text, workerTool); ok {
		h.emit(event{"type": "worker_tool", "agent": agent, "tool_name": tool})
		return
	}
	prefix := i18n.Tf("log_exec_error", "Execution Error (%s): %v", agent, "")
	if strings.HasPrefix(text, prefix) || text == i18n.Tf("log_oauth_required_for", "ChatGPT OAuth authentication required for %s. Run /oauth first. Task cancelled.", agent) {
		h.emit(event{"type": "notice", "content": text, "error": true})
		return
	}
	if seconds, ok := strings.CutPrefix(text, "[TERM_WAIT] "); ok {
		if delay, err := strconv.Atoi(strings.TrimSpace(seconds)); err == nil && delay > 0 {
			h.emit(event{"type": "tool_wait", "agent": agent, "kind": "terminal", "deadline": time.Now().Add(time.Duration(delay) * time.Second).UnixMilli()})
			return
		}
	}
	if match := searchThrottle.FindStringSubmatch(text); match != nil {
		if delay, err := strconv.Atoi(match[1]); err == nil && delay > 0 {
			h.emit(event{"type": "tool_wait", "agent": agent, "tool_name": "search_web", "kind": "cooldown",
				"deadline": time.Now().Add(time.Duration(delay) * time.Second).UnixMilli()})
			return
		}
	}
	if strings.HasPrefix(text, "Searching for: ") {
		h.emit(event{"type": "tool_wait", "agent": agent, "tool_name": "search_web", "kind": "cooldown", "deadline": 0})
	}
	h.emit(event{"type": "log", "agent": agent, "content": text})
}

func (h *bridgeHooks) OnProviderRetry(retry *react.ProviderRetry, waiting bool) {
	h.emit(event{"type": "provider_retry", "retry_id": strconv.FormatInt(retry.Deadline.UnixNano(), 10),
		"agent": retry.Agent, "reason": retry.Reason, "attempt": retry.Attempt, "total": retry.Total,
		"deadline": retry.Deadline.UnixMilli(), "waiting": waiting})
}

func (h *bridgeHooks) OnAIMessageStart(agent, color string) {
	h.mu.Lock()
	delete(h.voiceStreams, agent)
	h.mu.Unlock()
	h.emit(event{"type": "ai_start", "agent": agent, "color": color})
}

func (h *bridgeHooks) OnAIMessageDelta(agent, fullText string) {
	h.emit(event{"type": "ai_delta", "agent": agent, "content": fullText})
	h.emitVoiceParagraphs(agent, fullText, false)
}

func (h *bridgeHooks) OnAIMessageEnd(agent string) {
	h.mu.Lock()
	stream := h.voiceStreams[agent]
	h.mu.Unlock()
	h.emitVoiceParagraphs(agent, stream.text, true)
	h.emit(event{"type": "ai_end", "agent": agent})
}

func (h *bridgeHooks) emitVoiceParagraphs(agent, text string, final bool) {
	h.mu.Lock()
	stream := h.voiceStreams[agent]
	if !final {
		if h.voiceStreams == nil {
			h.voiceStreams = make(map[string]voiceStream)
		}
		seen := min(len(stream.text), len(text))
		stream.text = text
		h.voiceStreams[agent] = stream
		if !strings.ContainsAny(text[seen:], "\r\n") {
			h.mu.Unlock()
			return
		}
	}
	parts := speechParagraphs(text, final)
	var fresh []string
	if len(parts) > stream.lines {
		fresh = parts[stream.lines:]
		stream.lines = len(parts)
	}
	if final {
		delete(h.voiceStreams, agent)
	} else {
		h.voiceStreams[agent] = stream
	}
	h.mu.Unlock()
	if len(fresh) != 0 {
		h.emit(event{"type": "voice_paragraphs", "agent": agent, "paragraphs": fresh})
	}
}

func (h *bridgeHooks) OnThought(agent, thought string) {
	h.emit(event{"type": "thought", "agent": agent, "content": thought})
}

func (h *bridgeHooks) OnToolCall(agent, color, name string, args map[string]any) {
	if session.PrivateInternalTools[name] {
		return
	}
	if isMobileDisplayTool(name) {
		args = displayToolArguments(args)
	}
	message := event{"type": "tool_call", "agent": agent, "color": color, "tool_name": name, "arguments": args, "started_at": time.Now().UnixMilli()}
	if paths := h.paths.Load(); paths != nil && name == "save_file" {
		path, _ := args["filepath"].(string)
		message["before"] = editableDiffText(paths.WorkspaceDir(), path)
	}
	h.emit(message)
	if name == "run_terminal_command" || name == "resume_terminal_command" || name == "resume_background_terminal" {
		h.startTerminalWatch(agent, name)
	}
}

func (h *bridgeHooks) OnToolResult(agent, color, name, summary string) {
	if session.PrivateInternalTools[name] {
		return
	}
	h.finishTerminalWatch(agent, name)
	h.emit(hideSearchResult(event{"type": "tool_result", "agent": agent, "color": color, "tool_name": name, "summary": summary,
		"finished_at": time.Now().UnixMilli()}))
}

func (h *bridgeHooks) OnToolError(agent, color, name, summary string) {
	if session.PrivateInternalTools[name] {
		return
	}
	h.finishTerminalWatch(agent, name)
	h.emit(hideSearchResult(event{"type": "tool_error", "agent": agent, "color": color, "tool_name": name, "summary": summary,
		"finished_at": time.Now().UnixMilli()}))
}

// Search results belong in the agent's context, outside presentation events.
func hideSearchResult(item event) event {
	if item["tool_name"] == "search_web" {
		summary, _ := item["summary"].(string)
		summary = strings.TrimSpace(summary)
		item["search_failed"] = item["type"] == "tool_error" || strings.HasPrefix(summary, "Search failed:") ||
			strings.HasPrefix(summary, "Error:") || strings.HasPrefix(summary, "Error ")
		delete(item, "summary")
	}
	return item
}

func (h *bridgeHooks) OnTerminalFileChanges(agent, name, changes string) {
	h.emit(event{"type": "terminal_file_changes", "agent": agent, "tool_name": name, "content": changes})
}

func (h *bridgeHooks) startTerminalWatch(agent, name string) {
	paths := h.paths.Load()
	if paths == nil {
		return
	}
	key := [2]string{agent, name}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.terminalWatches == nil {
		h.terminalWatches = make(map[[2]string]func())
	}
	if h.terminalWatches[key] == nil {
		h.terminalWatches[key] = watchWorkspace(h.ctx, paths.WorkspaceDir(), func(changes []fileChange) {
			h.emit(event{"type": "tool_workspace_diff", "agent": agent, "tool_name": name, "changes": changes})
		})
	}
}

func (h *bridgeHooks) finishTerminalWatch(agent, name string) {
	key := [2]string{agent, name}
	h.mu.Lock()
	stop := h.terminalWatches[key]
	delete(h.terminalWatches, key)
	h.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (h *bridgeHooks) ConfirmToolExecution(ctx context.Context, agent, name string, args map[string]any) (bool, string) {
	if isMobileDisplayTool(name) {
		args = displayToolArguments(args)
	}
	message := event{"type": "confirm_tool", "agent": agent, "tool_name": name, "arguments": args}
	if paths := h.paths.Load(); paths != nil && name == "save_file" {
		path, _ := args["filepath"].(string)
		message["before"] = editableDiffText(paths.WorkspaceDir(), path)
	}
	reply := h.ask(ctx, message)
	return reply.approved, reply.text
}

func (h *bridgeHooks) RequestClarification(ctx context.Context, agent, question string, options []string) string {
	reply := h.ask(ctx, event{"type": "clarification", "agent": agent, "question": question, "options": options})
	if !reply.approved {
		return ""
	}
	return reply.text
}

func (h *bridgeHooks) RequestTerminalInput(ctx context.Context, agent, command, sessionID, prompt string, secret bool) (string, string) {
	reply := h.ask(ctx, event{
		"type": "terminal_input", "agent": agent, "command": command,
		"session_id": sessionID, "prompt": prompt, "secret": secret,
	})
	if !reply.approved {
		return "abort", ""
	}
	switch reply.action {
	case "input", "send":
		return "send", reply.text
	case "delegate", "abort":
		return reply.action, reply.text
	default:
		return "abort", ""
	}
}

func (h *bridgeHooks) ConfirmTeamDispatch(ctx context.Context, sender, instruction string, attachments []string) bool {
	return h.ask(ctx, event{
		"type": "confirm_team_dispatch", "sender": sender, "instruction": instruction, "attachments": attachments,
	}).approved
}

func (h *bridgeHooks) ask(ctx context.Context, message event) interactionReply {
	if ctx.Err() != nil || h.ctx.Err() != nil {
		return interactionReply{}
	}
	owner := h.interactionOwner
	if owner == nil {
		owner = h
	}
	id := strconv.FormatUint(owner.nextID.Add(1), 10)
	reply := make(chan interactionReply, 1)
	owner.mu.Lock()
	owner.active[id] = reply
	owner.mu.Unlock()
	defer func() {
		owner.mu.Lock()
		delete(owner.active, id)
		owner.mu.Unlock()
		if owner != h {
			owner.clearBackgroundInteraction(id)
		}
	}()

	message["call_id"] = id
	h.emit(message)
	select {
	case result := <-reply:
		if ctx.Err() == nil && h.ctx.Err() == nil {
			return result
		}
	case <-ctx.Done():
	case <-h.ctx.Done():
	}
	h.emit(event{"type": "interaction_cancelled", "call_id": id})
	return interactionReply{}
}

func (h *bridgeHooks) resolve(callID string, reply interactionReply) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	waiting, ok := h.active[callID]
	if ok {
		delete(h.active, callID)
		waiting <- reply
	}
	return ok
}

func (h *bridgeHooks) OnToolPreview(agent, tool, text string) {
	if tool != "search_web" && !session.PrivateInternalTools[tool] {
		h.emit(event{"type": "tool_preview", "agent": agent, "tool_name": tool, "text": text})
	}
}
