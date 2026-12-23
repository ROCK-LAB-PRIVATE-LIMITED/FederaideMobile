package main

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/session"
)

var errProposalExpired = errors.New("schedule proposal is no longer active")

type scheduleProposal struct {
	ctx           context.Context
	team, session string
	result        chan bool
	contractor    *react.ContractorScheduleDraft
}

func (h *bridgeHooks) ProposeSchedule(ctx context.Context, agent, prompt string, start time.Time, repeat string) bool {
	paths := h.paths.Load()
	if paths == nil || h.scopeSession == nil {
		return false
	}
	return h.proposeSchedule(ctx, agent, prompt, start, repeat, paths.TeamDir(), h.scopeSession())
}

func (h *bridgeHooks) proposeSchedule(ctx context.Context, agent, prompt string, start time.Time, repeat, team, sessionID string) bool {
	if ctx.Err() != nil {
		return false
	}
	proposal := scheduleProposal{ctx: ctx, team: team, session: sessionID, result: make(chan bool, 1)}
	if draft, ok := react.ProposedContractorSchedule(ctx); ok {
		proposal.contractor = &draft
	}
	id := strconv.FormatUint(h.nextID.Add(1), 10)
	h.mu.Lock()
	if h.proposals == nil {
		h.proposals = make(map[string]scheduleProposal)
	}
	h.proposals[id] = proposal
	h.mu.Unlock()
	if start.IsZero() {
		start = time.Now().Add(time.Minute)
	}
	message := event{"type": "schedule_proposal", "call_id": id, "team": proposal.team, "session_id": proposal.session,
		"agent_name": agent, "prompt": prompt, "date_str": start.Format("2006-01-02"), "time_str": start.Format("15:04"), "repeat": repeat}
	if draft := proposal.contractor; draft != nil {
		message["contractor_resume"], message["workspace"], message["automatic"] = draft.Resume, draft.Workspace, true
	}
	h.emit(message)
	select {
	case saved := <-proposal.result:
		return saved
	case <-ctx.Done():
		h.declineProposal(id)
		h.emit(event{"type": "schedule_proposal_cancelled", "call_id": id})
		return false
	case <-h.ctx.Done():
		h.declineProposal(id)
		return false
	}
}

func (h *bridgeHooks) saveProposal(id, team, currentSession string, job config.Schedule, save func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	proposal, ok := h.proposals[id]
	if !ok || proposal.team != team || proposal.session != currentSession || proposal.ctx.Err() != nil {
		return errProposalExpired
	}
	if draft := proposal.contractor; draft != nil {
		if job.ContractorResume == nil || *job.ContractorResume != draft.Resume || job.Workspace != draft.Workspace {
			return errProposalExpired
		}
	} else if job.ContractorResume != nil {
		return errProposalExpired
	}
	if err := save(); err != nil {
		return err
	}
	delete(h.proposals, id)
	proposal.result <- true
	return nil
}

func (h *bridgeHooks) declineProposal(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if proposal, ok := h.proposals[id]; ok {
		delete(h.proposals, id)
		proposal.result <- false
	}
}

type backgroundSession struct {
	id, team, title, agent, prompt, state string
	send                                  func(string) bool
	items                                 []event
	nextItem                              uint64
	pending                               map[string]event
}

func (s *backgroundSession) appendItem(item event) {
	s.nextItem++
	item["seq"] = s.nextItem
	s.items = append(s.items, item)
	if len(s.items) > 160 {
		s.items = append([]event(nil), s.items[len(s.items)-160:]...)
	}
}

// Coalesce live progress on its owning tool call. Snapshots share previous
// events, so replace the call and its worker slice rather than mutating them.
func (s *backgroundSession) researchProgress(item event) {
	if item["evidence_target"] == nil && !(item["worker"] == "Report" && item["phase"] == "reporting") {
		return
	}
	for i := len(s.items) - 1; i >= 0; i-- {
		call := s.items[i]
		if call["agent"] != item["agent"] || call["tool_name"] != "perform_research" {
			continue
		}
		if call["type"] != "tool_call" {
			return
		}
		rows, _ := call["research"].([]event)
		next := append([]event(nil), rows...)
		index := len(next)
		for j, row := range next {
			if row["worker_progress_id"] == item["worker_progress_id"] {
				index = j
				break
			}
		}
		if index == len(next) {
			next = append(next, item)
		} else {
			next[index] = item
		}
		updated := maps.Clone(call)
		updated["research"] = next
		s.items[i] = updated
		return
	}
}

func (s *backgroundSession) snapshot() event {
	items := append([]event{}, s.items...)
	pending := make([]event, 0, len(s.pending))
	for _, item := range s.pending {
		pending = append(pending, item)
	}
	state := s.state
	if len(pending) > 0 {
		state = "waiting"
	}
	return event{"id": s.id, "title": s.title, "agent": s.agent, "prompt": s.prompt,
		"state": state, "items": items, "pending": pending}
}

func (h *bridgeHooks) OpenBackgroundChat(sm *session.SessionManager, title, prompt, agent string, queued bool, send func(string) bool) react.Hooks {
	id, team := sm.CurrentSessionID(), sm.TeamDir()
	s := &backgroundSession{id: id, team: team, title: title, agent: agent, prompt: prompt,
		state: "running", send: send, pending: make(map[string]event)}
	if queued {
		s.state = "queued"
	}
	h.backgroundMu.Lock()
	if h.backgroundSessions == nil {
		h.backgroundSessions = make(map[string]*backgroundSession)
	}
	h.backgroundSessions[id] = s
	h.backgroundOrder = append(h.backgroundOrder, id)
	h.backgroundMu.Unlock()
	h.emit(event{"type": "background_changed", "team": team})
	child := &bridgeHooks{ctx: h.ctx, interactionOwner: h, emit: func(item event) {
		h.backgroundMu.Lock()
		notify := false
		switch item["type"] {
		case "confirm_tool", "confirm_team_dispatch", "clarification", "terminal_input":
			call, _ := item["call_id"].(string)
			notify = len(s.pending) == 0
			s.pending[call] = item
		case "interaction_cancelled":
			call, _ := item["call_id"].(string)
			delete(s.pending, call)
		case "ai_delta":
			if n := len(s.items); n > 0 && s.items[n-1]["type"] == "ai_delta" && s.items[n-1]["agent"] == item["agent"] {
				item["seq"] = s.items[n-1]["seq"]
				s.items[n-1] = item
			} else {
				s.appendItem(item)
			}
		case "subagent_progress":
			s.researchProgress(item)
		case "tool_preview":
			if n := len(s.items); n > 0 && s.items[n-1]["type"] == "tool_preview" && s.items[n-1]["tool_name"] == item["tool_name"] && s.items[n-1]["agent"] == item["agent"] {
				item["seq"] = s.items[n-1]["seq"]
				s.items[n-1] = item
			} else {
				s.appendItem(item)
			}
		case "tool_call", "tool_result", "tool_error", "log", "notice", "ai_start", "ai_end":
			s.appendItem(item)
		}
		h.backgroundMu.Unlock()
		if notify {
			h.emit(event{"type": "background_notice", "team": team, "session_id": id, "agent": agent, "state": "waiting"})
		}
		switch item["type"] {
		case "voice_reply", "voice_paragraphs":
			h.emit(item)
		case "interaction_cancelled":
			h.emit(item)
			h.emit(event{"type": "background_changed", "team": team})
		default:
			h.emit(event{"type": "background_changed", "team": team})
		}
	}}
	// Leave scopeSession unset for background agents. They cannot propose schedules.
	return child
}

func (h *bridgeHooks) StartBackgroundChat(sm *session.SessionManager) {
	h.markBackground(sm, "running")
}

func (h *bridgeHooks) CloseBackgroundChat(sm *session.SessionManager) {
	h.markBackground(sm, "complete")
}

func (h *bridgeHooks) markBackground(sm *session.SessionManager, state string) {
	h.backgroundMu.Lock()
	var completed string
	if s := h.backgroundSessions[sm.CurrentSessionID()]; s != nil {
		if state == "complete" && s.state != "complete" {
			completed = s.agent
		}
		s.state = state
		if state == "complete" {
			clear(s.pending)
			s.send = nil
		}
	}
	for len(h.backgroundOrder) > 24 {
		removed := false
		for i, id := range h.backgroundOrder {
			if h.backgroundSessions[id].state == "complete" {
				delete(h.backgroundSessions, id)
				copy(h.backgroundOrder[i:], h.backgroundOrder[i+1:])
				h.backgroundOrder = h.backgroundOrder[:len(h.backgroundOrder)-1]
				removed = true
				break
			}
		}
		if !removed {
			break
		}
	}
	h.backgroundMu.Unlock()
	if completed != "" {
		h.emit(event{"type": "background_notice", "team": sm.TeamDir(), "session_id": sm.CurrentSessionID(), "agent": completed, "state": "complete"})
	}
	h.emit(event{"type": "background_changed", "team": sm.TeamDir()})
}

func (h *bridgeHooks) clearBackgroundInteraction(call string) {
	h.backgroundMu.Lock()
	var team string
	for _, s := range h.backgroundSessions {
		if _, ok := s.pending[call]; ok {
			delete(s.pending, call)
			team = s.team
			break
		}
	}
	h.backgroundMu.Unlock()
	if team != "" {
		h.emit(event{"type": "background_changed", "team": team})
	}
}

func (b *bridge) background(req request) event {
	team := b.engine.Paths.TeamDir()
	h := b.hooks
	h.backgroundMu.Lock()
	defer h.backgroundMu.Unlock()
	if req.Action == "background_send" {
		s := h.backgroundSessions[req.SessionID]
		text := strings.TrimSpace(req.Text)
		if s == nil || s.team != team || s.state != "running" || s.send == nil || text == "" || len(text) > 8192 || !s.send(text) {
			result := failure("automation_invalid", nil)
			result["value"] = req.Value
			return result
		}
		s.appendItem(event{"type": "user", "content": b.engine.RedactChatText(text)})
		return event{"ok": true, "value": req.Value}
	}
	var sessions []event
	for i := len(h.backgroundOrder) - 1; i >= 0; i-- {
		s := h.backgroundSessions[h.backgroundOrder[i]]
		if s.team == team {
			item := s.snapshot()
			if req.SessionID != s.id {
				delete(item, "items")
				delete(item, "pending")
			}
			sessions = append(sessions, item)
		}
	}
	return event{"ok": true, "team": team, "sessions": sessions, "value": req.Value}
}
