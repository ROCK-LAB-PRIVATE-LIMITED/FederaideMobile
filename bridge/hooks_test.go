package main

import (
	"context"
	"testing"
	"time"
)

func TestInteractionsRouteRepliesAndCancelIndependently(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events := make(chan event, 3)
	hooks := &bridgeHooks{
		ctx: ctx, emit: func(msg event) { events <- msg },
		active: make(map[string]chan interactionReply),
	}

	terminalCtx, cancelTerminal := context.WithCancel(ctx)
	defer cancelTerminal()
	terminal := make(chan string, 1)
	clarification := make(chan string, 1)
	go func() {
		action, _ := hooks.RequestTerminalInput(terminalCtx, "one", "command", "session", "prompt", true)
		terminal <- action
	}()
	go func() { clarification <- hooks.RequestClarification(ctx, "two", "Which option?", []string{"answer"}) }()

	readEvent := func() event {
		t.Helper()
		select {
		case msg := <-events:
			return msg
		case <-ctx.Done():
			t.Fatal("timed out waiting for an event")
			return nil
		}
	}
	ids := make(map[string]string)
	for range 2 {
		msg := readEvent()
		ids[msg["type"].(string)] = msg["call_id"].(string)
	}
	terminalID, clarificationID := ids["terminal_input"], ids["clarification"]
	if terminalID == "" || clarificationID == "" || terminalID == clarificationID {
		t.Fatalf("expected distinct interaction IDs, got %v", ids)
	}

	if !hooks.resolve(clarificationID, interactionReply{approved: true, text: "answer"}) {
		t.Fatal("clarification reply not accepted")
	}
	if hooks.resolve(clarificationID, interactionReply{approved: true, text: "duplicate"}) {
		t.Fatal("duplicate reply accepted")
	}
	cancelTerminal()
	msg := readEvent()
	if msg["type"] != "interaction_cancelled" || msg["call_id"] != terminalID {
		t.Fatalf("unexpected cancellation event: %v", msg)
	}
	select {
	case got := <-clarification:
		if got != "answer" {
			t.Fatalf("clarification received %q", got)
		}
	case <-ctx.Done():
		t.Fatal("clarification did not complete")
	}
	select {
	case got := <-terminal:
		if got != "abort" {
			t.Fatalf("cancelled terminal received %q", got)
		}
	case <-ctx.Done():
		t.Fatal("terminal interaction did not complete")
	}
	if hooks.resolve(terminalID, interactionReply{approved: true, action: "input"}) {
		t.Fatal("reply accepted after cancellation")
	}
}
