package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/react"
)

func TestResearchProgressSnapshots(t *testing.T) {
	s := backgroundSession{}
	s.appendItem(event{"type": "tool_call", "agent": "Rita", "tool_name": "perform_research"})
	var got event
	h := bridgeHooks{emit: func(e event) { got = e; s.researchProgress(e) }}
	p := react.SubagentProgress{Agent: "Rita", WorkerID: "A", ID: 7, ResearchTask: "Chemistry", EvidenceTokens: 2600, EvidenceTarget: 10000, Detail: "https://example.org/source?key=secret"}
	before := s.snapshot()
	for phase, label := range map[react.SubagentPhase]string{react.SubagentQueued: "queued", react.SubagentScreening: "screening", react.SubagentRetrying: "retrying", react.SubagentComplete: "complete", react.SubagentFailed: "failed"} {
		p.Phase = phase
		h.OnSubagentProgress(p)
		if got["phase"] != label || got["evidence_tokens"] != 2600 || got["evidence_target"] != 10000 || got["detail"] != "https://example.org/source" || got["research_task"] != "Chemistry" {
			t.Fatal(got)
		}
	}
	if before["items"].([]event)[0]["research"] != nil {
		t.Fatal("modified previous snapshot")
	}
	p.ID = 8
	p.WorkerID = "B"
	h.OnSubagentProgress(p)
	if len(s.items) != 1 || len(s.items[0]["research"].([]event)) != 2 {
		t.Fatal("lost or duplicated worker")
	}
	s.appendItem(event{"type": "tool_result", "agent": "Rita", "tool_name": "perform_research"})
	p.ID = 9
	h.OnSubagentProgress(p)
	if len(s.items[0]["research"].([]event)) != 2 {
		t.Fatal("late progress updated a finished call")
	}
}

func TestResearchSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	t.Cleanup(func() { config.SetDisableOSKeychain(false) })
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(event) {}}}
	send := func(action, body string) event {
		return b.handle(request{Action: action, Password: "test-password", Settings: json.RawMessage(body)})
	}
	if r := send("keyring_initialize", ""); r["ok"] != true {
		t.Fatal(r)
	}
	t.Cleanup(func() { b.engine.Close(); b.lock.Close() })
	if r := send("save_global_settings", `{"max_research_agents":6,"research_context_tokens":16000,"research_min_length":1800,"research_report_attempts":12}`); r["ok"] != true {
		t.Fatal(r)
	}
	if r := send("save_global_settings", `{"thinking_mode":"hide","interrupt_mode":"immediate","image_search_provider":"google"}`); r["ok"] != true {
		t.Fatal(r)
	}
	if gs := config.LoadGlobalSettings(); gs.ThinkingMode != "hide" || gs.InterruptMode != "immediate" || gs.ImageSearchProvider != "google" {
		t.Fatal("settings did not persist")
	}
	for _, bad := range []string{`{"thinking_mode":"later"}`, `{"interrupt_mode":"later"}`, `{"image_search_provider":"unknown"}`} {
		if r := send("save_global_settings", bad); r["code"] != "invalid_settings" {
			t.Fatal(r)
		}
	}
	if limit := ideLimitCommand("image_results 3"); limit["ok"] != true || config.ImageSearchCount.Value(config.LoadGlobalSettings().IDELimits, false) != 3 {
		t.Fatal(limit)
	}
	for _, v := range []string{`{"max_research_agents":11}`, `{"research_context_tokens":1}`, `{"research_min_length":32001}`, `{"research_report_attempts":9}`, `{"research_report_attempts":101}`} {
		if r := send("save_global_settings", v); r["code"] != "invalid_research_settings" {
			t.Fatal(r)
		}
	}
	gs := send("get_global_settings", "")["data"].(config.GlobalSettings)
	if gs.MaxResearchAgents != 6 || gs.ResearchContextTokens != 16000 || gs.ResearchMinLength != 1800 || gs.ResearchReportAttempts != 12 {
		t.Fatal("incorrect settings")
	}
	if err := b.engine.Agents.SaveAgent(config.DefaultAgentConfig("Rita")); err != nil {
		t.Fatal(err)
	}
	r := b.handle(request{Action: "get_agent", Name: "Rita", Password: "test-password"})
	if r["ok"] != true || !strings.Contains(strings.Join(r["tools"].([]string), ","), "perform_research") {
		t.Fatal("tool unavailable")
	}
}
