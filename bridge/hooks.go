package main

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/rock-lab/fedlite/internal/react"
)

type interactionReply struct {
	approved bool
	text     string
	action   string
}

type bridgeHooks struct {
	ctx    context.Context
	emit   func(event)
	nextID atomic.Uint64
	mu     sync.Mutex
	active map[string]chan interactionReply
}

var _ react.Hooks = (*bridgeHooks)(nil)

func (h *bridgeHooks) OnTurnStart(agent string) {
	h.emit(event{"type": "turn_start", "agent": agent})
}

func (h *bridgeHooks) OnTurnEnd(agent string) {
	h.emit(event{"type": "turn_end", "agent": agent})
}

func (h *bridgeHooks) OnLog(agent, text string) {
	h.emit(event{"type": "log", "agent": agent, "content": text})
}

func (h *bridgeHooks) OnAIMessageStart(agent, color string) {
	h.emit(event{"type": "ai_start", "agent": agent, "color": color})
}

func (h *bridgeHooks) OnAIMessageDelta(agent, fullText string) {
	h.emit(event{"type": "ai_delta", "agent": agent, "content": fullText})
}

func (h *bridgeHooks) OnAIMessageEnd(agent string) {
	h.emit(event{"type": "ai_end", "agent": agent})
}

func (h *bridgeHooks) OnThought(agent, thought string) {
	h.emit(event{"type": "thought", "agent": agent, "content": thought})
}

func (h *bridgeHooks) OnToolCall(agent, color, name string, args map[string]any) {
	h.emit(event{"type": "tool_call", "agent": agent, "color": color, "tool_name": name, "arguments": args})
}

func (h *bridgeHooks) OnToolResult(agent, color, name, summary string) {
	h.emit(event{"type": "tool_result", "agent": agent, "color": color, "tool_name": name, "summary": summary})
}

func (h *bridgeHooks) OnToolError(agent, color, name, summary string) {
	h.emit(event{"type": "tool_error", "agent": agent, "color": color, "tool_name": name, "summary": summary})
}

func (h *bridgeHooks) OnTerminalFileChanges(agent, name, changes string) {
	h.emit(event{"type": "terminal_file_changes", "agent": agent, "tool_name": name, "content": changes})
}

func (h *bridgeHooks) ConfirmToolExecution(ctx context.Context, agent, name string, args map[string]any) (bool, string) {
	reply := h.ask(ctx, event{"type": "confirm_tool", "agent": agent, "tool_name": name, "arguments": args})
	return reply.approved, reply.text
}

func (h *bridgeHooks) RequestClarification(ctx context.Context, agent string, options []string) string {
	reply := h.ask(ctx, event{"type": "clarification", "agent": agent, "options": options})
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
	case "input", "delegate", "abort":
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
	id := strconv.FormatUint(h.nextID.Add(1), 10)
	reply := make(chan interactionReply, 1)
	h.mu.Lock()
	h.active[id] = reply
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.active, id)
		h.mu.Unlock()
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
