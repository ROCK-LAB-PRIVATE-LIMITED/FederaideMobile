package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/contractor"
	"github.com/rock-lab/fedlite/internal/memory"
	"github.com/rock-lab/fedlite/internal/react"
	"github.com/rock-lab/fedlite/internal/session"
)

func TestContractorSetupTestsGuestExecutableAndPinsProfile(t *testing.T) {
	b, events := automationTestBridge(t)
	executable, err := exec.LookPath("printf")
	if err != nil {
		t.Skip("printf is required for the local contractor fixture")
	}
	req := request{ID: "probe", Action: "contractor_save", Settings: json.RawMessage(
		`{"name":"smoke","executable":` + string(mustAutomationJSON(t, executable)) + `,"arguments":["%s\\n","{prompt}"],"format":"text"}`)}
	if result := b.contractors(req); result["code"] != "automation_test_required" {
		t.Fatal(result)
	}
	req.Action = "contractor_test"
	if result := b.contractors(req); result["pending"] != true {
		t.Fatal(result)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for req.CallID == "" {
		select {
		case result := <-events:
			if result["id"] == req.ID {
				if result["ok"] != true {
					t.Fatal(result)
				}
				req.CallID = result["proof"].(string)
			}
		case <-timer.C:
			t.Fatal("contractor setup never finished")
		}
	}
	req.Action = "contractor_save"
	tampered := req
	tampered.Settings = json.RawMessage(`{"name":"different","executable":` + string(mustAutomationJSON(t, executable)) + `,"format":"text"}`)
	if result := b.contractors(tampered); result["code"] != "automation_test_required" {
		t.Fatal(result)
	}
	if result := b.contractors(req); result["ok"] != true {
		t.Fatal(result)
	}
	if _, ok := config.Contractor("contractor_smoke"); !ok {
		t.Fatal("tested profile was not installed")
	}
	agent := b.handle(request{Action: "get_agent", Password: "automation-password", Name: "Rita"})
	if tools, ok := agent["tools"].([]string); !ok || !slices.Contains(tools, "contractor_smoke") {
		t.Fatalf("installed profile did not appear in agent permissions: %v", agent)
	}
}

func TestRemoveContractorRejectsAnOutdatedRevision(t *testing.T) {
	b, _ := automationTestBridge(t)
	settings := config.LoadGlobalSettings()
	profile := contractor.Profile{Name: "old", Format: "unsupported"}
	settings.Contractors = []contractor.Profile{profile}
	if err := config.SaveGlobalSettings(settings); err != nil {
		t.Fatal(err)
	}
	if listing := b.contractors(request{Action: "contractors_list"}); len(listing["profiles"].([]event)) != 1 {
		t.Fatal("saved profile was hidden from the manager")
	}
	req := request{Action: "contractor_remove", Name: profile.Name, Revision: "outdated"}
	if result := b.contractors(req); result["code"] != "automation_conflict" {
		t.Fatal(result)
	}
	req.Revision = profile.Fingerprint("")
	if result := b.contractors(req); result["ok"] != true || len(config.ConfiguredContractors()) != 0 {
		t.Fatalf("delete did not persist: %v", result)
	}
}

func TestScheduleWritesRequireSeparatePasswordAndExplicitGrants(t *testing.T) {
	b, events := automationTestBridge(t)
	team := b.engine.Paths.TeamDir()
	workspace := b.engine.Paths.WorkspaceDir()
	job := config.Schedule{Agent: "Rita", Prompt: "Look up the weather", Workspace: workspace,
		Date: "2099-01-01", Time: "12:00", Repeat: "once", Active: true, Tools: []string{"search_web"}}
	req := request{Action: "save_schedule", Path: team, Password: "automation-password", Settings: mustAutomationJSON(t, job)}
	if result := b.handle(req); result["code"] != "automation_password" {
		t.Fatal(result)
	}
	req.Secret = config.SecretBytes("wrong")
	if result := b.handle(req); result["code"] != "automation_password" {
		t.Fatal(result)
	}
	req.Secret = config.SecretBytes(req.Password)
	bad := job
	bad.Tools = []string{"run_terminal_command"}
	req.Settings = mustAutomationJSON(t, bad)
	if result := b.handle(req); result["code"] != "automation_invalid" {
		t.Fatal(result)
	}

	approved := make(chan bool, 1)
	proposer, ok := react.ScopeHooks(b.hooks, b.engine.Sessions.Scope()).(interface {
		ProposeSchedule(context.Context, string, string, time.Time, string) bool
	})
	if !ok {
		t.Fatal("the active runner cannot propose a schedule")
	}
	go func() {
		approved <- proposer.ProposeSchedule(t.Context(), "Rita", job.Prompt, time.Time{}, "once")
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for req.CallID == "" {
		select {
		case result := <-events:
			if result["type"] == "schedule_proposal" {
				req.CallID = result["call_id"].(string)
			}
		case <-timer.C:
			t.Fatal("no schedule proposal")
		}
	}
	if b.hooks.resolve(req.CallID, interactionReply{approved: true}) {
		t.Fatal("ordinary tool approval accepted a proposal")
	}
	req.Settings = mustAutomationJSON(t, job)
	if result := b.handle(req); result["ok"] != true {
		t.Fatal(result)
	}
	if !<-approved {
		t.Fatal("a saved proposal did not release the agent")
	}
	list := b.handle(request{Action: "get_schedules", Password: req.Password})
	tasks, ok := list["tasks"].([]config.Schedule)
	if !ok || len(tasks) != 1 || !slices.Equal(tasks[0].Tools, job.Tools) || tasks[0].Repeat != "once" {
		t.Fatalf("unexpected saved schedules: %v", list)
	}
	req.Action, req.Name = "delete_schedule", tasks[0].ID
	if result := b.handle(req); result["ok"] != true {
		t.Fatal(result)
	}
}

func automationTestBridge(t *testing.T) (*bridge, <-chan event) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		config.SetDefaultEmbeddingProvider("")
		memory.SetLocalEmbeddingsDisabled(false)
	})
	events := make(chan event, 64)
	b := &bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(message event) {
		select {
		case events <- message:
		case <-t.Context().Done():
		}
	}}}
	if result := b.handle(request{Action: "keyring_initialize", Password: "automation-password"}); result["ok"] != true {
		t.Fatalf("initialize bridge: %v", result)
	}
	t.Cleanup(func() {
		_ = b.engine.Close()
		_ = b.lock.Close()
	})
	if err := b.engine.Agents.SaveAgent(config.DefaultAgentConfig("Rita")); err != nil {
		t.Fatal(err)
	}
	return b, events
}

func mustAutomationJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBackgroundSessionKeepsTranscriptAndApprovalIsolated(t *testing.T) {
	b, events := automationTestBridge(t)
	sm := session.NewBackgroundSession(b.engine.Paths.Snapshot(), b.engine.DB, b.engine.Agents, b.engine.Memory, config.BackgroundStatePermissions{})
	got := make(chan string, 1)
	hooks := b.hooks.OpenBackgroundChat(sm, "Scheduled run", "Initial task", "Rita", true, func(text string) bool {
		got <- text
		return true
	})
	id := sm.CurrentSessionID()
	if result := b.background(request{Action: "background_send", SessionID: id, Value: id, Text: "wait until running"}); result["ok"] == true || result["value"] != id {
		t.Fatalf("queued interjection was accepted or lost its session: %v", result)
	}
	b.hooks.StartBackgroundChat(sm)
	hooks.OnAIMessageDelta("Rita", "Background only")
	before := b.background(request{Action: "background_sessions", SessionID: id})["sessions"].([]event)[0]["items"].([]event)
	hooks.OnAIMessageDelta("Rita", "Background only, longer")
	after := b.background(request{Action: "background_sessions", SessionID: id})["sessions"].([]event)[0]["items"].([]event)
	if len(after) != 1 || before[0]["seq"] != after[0]["seq"] || after[0]["content"] != "Background only, longer" {
		t.Fatalf("streaming changed the transcript item's identity: %v -> %v", before, after)
	}
	if result := b.background(request{Action: "background_send", SessionID: id, Value: id, Text: "Additional context"}); result["ok"] != true || result["value"] != id {
		t.Fatal(result)
	}
	if text := <-got; text != "Additional context" {
		t.Fatal(text)
	}
	b.hooks.active = make(map[string]chan interactionReply)
	decision := make(chan bool, 1)
	go func() {
		ok, _ := hooks.ConfirmToolExecution(t.Context(), "Rita", "scheduled_run", map[string]any{"prompt": "Initial task"})
		decision <- ok
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case message := <-events:
			if message["type"] == "ai_delta" || message["type"] == "confirm_tool" {
				t.Fatalf("background event escaped into the primary chat: %v", message)
			}
			if message["type"] != "background_notice" {
				continue
			}
			if message["state"] != "waiting" || message["session_id"] != id || message["team"] != sm.TeamDir() {
				t.Fatalf("wrong background notification: %v", message)
			}
			result := b.background(request{Action: "background_sessions", SessionID: id, Value: "selected"})
			if result["value"] != "selected" {
				t.Fatal("the selected background reply cannot be correlated")
			}
			sessions := result["sessions"].([]event)
			if sessions[0]["state"] != "waiting" {
				continue
			}
			pending := sessions[0]["pending"].([]event)
			if !b.hooks.resolve(pending[0]["call_id"].(string), interactionReply{approved: true}) {
				t.Fatal("could not approve the background interaction")
			}
			if !<-decision {
				t.Fatal("background interaction received the wrong decision")
			}
			b.hooks.CloseBackgroundChat(sm)
			for {
				select {
				case message = <-events:
					if message["type"] == "background_notice" {
						if message["state"] != "complete" || message["session_id"] != id {
							t.Fatalf("wrong completion notification: %v", message)
						}
						return
					}
				case <-timer.C:
					t.Fatal("completion notification did not arrive")
				}
			}
		case <-timer.C:
			t.Fatal("background session was never ready for approval")
		}
	}
}

func TestMCPJSONEditorReadsAndSavesActualTeamConfig(t *testing.T) {
	b, _ := automationTestBridge(t)
	team := b.engine.Paths.TeamDir()
	const raw = `{"mcpServers":{"private":{"url":"https://example.test/mcp","disabled":true,"headers":{"Authorization":"fixture-original"}}}}`
	if err := b.engine.MCP.SaveConfigRawForTeam(team, raw); err != nil {
		t.Fatal(err)
	}
	result := b.mcpConfiguration(request{Action: "get_mcp_config"})
	if result["ok"] != true || result["config"] != raw || result["team"] != team {
		t.Fatal("the editor did not receive the actual current team config")
	}
	updated := strings.ReplaceAll(raw, "fixture-original", "fixture-updated")
	result = b.mcpConfiguration(request{Action: "save_mcp_config", Path: team + "-different", Config: updated})
	if result["code"] != "mcp_setup_scope" {
		t.Fatal("the editor accepted a save for the wrong team")
	}
	result = b.mcpConfiguration(request{Action: "save_mcp_config", Path: team, Config: updated})
	if result["ok"] != true {
		t.Fatalf("the editor could not save: %v", result["code"])
	}
	installed, err := b.engine.MCP.LoadConfigRawForTeam(team)
	if err != nil || !strings.Contains(installed, "fixture-updated") || strings.Contains(installed, "fixture-original") {
		t.Fatal("the editor did not save the edited credential in the keyring config")
	}
}

func TestMCPSetupValidatesWithoutSavingAndMergesOnlyOnApply(t *testing.T) {
	b, events := automationTestBridge(t)
	team := b.engine.Paths.TeamDir()
	const original = `{"mcpServers":{"existing":{"command":"/missing/existing-mcp"}}}`
	if err := b.engine.MCP.SaveConfigRawForTeam(team, original); err != nil {
		t.Fatal(err)
	}
	req := request{Action: "draft_mcp_import", Path: team, Config: "Install the example server. API KEY: fixture-secret"}
	if result := b.mcpSetup(req); result["code"] != "mcp_setup_notes_only" {
		t.Fatalf("credential-bearing notes passed validation: %v", result)
	}
	const notes = "Set up a server named fresh with the executable /missing/new-mcp. It uses EXAMPLE_API_KEY."
	transport := http.DefaultTransport
	defer func() { http.DefaultTransport = transport }()
	http.DefaultTransport = testHTTPTransport(func(request *http.Request) (*http.Response, error) {
		var payload struct {
			Messages []struct{ Role, Content string }
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil ||
			len(payload.Messages) != 2 || payload.Messages[1].Role != "user" ||
			payload.Messages[1].Content != notes || !strings.Contains(payload.Messages[0].Content, "empty string") || len(payload.Tools) != 0 {
			t.Fatalf("MCP drafting sent extra context or tools: %+v", payload)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"mcpServers\":{\"fresh\":{\"command\":\"/missing/new-mcp\",\"env\":{\"EXAMPLE_API_KEY\":\"\"}}}}"}}]}`))}, nil
	})
	req.Config = notes
	draft := b.mcpSetup(req)
	if draft["ok"] != true || !strings.Contains(draft["candidate"].(string), `"EXAMPLE_API_KEY": ""`) {
		t.Fatalf("model draft was not previewed: %v", draft)
	}
	req.Action, req.Config = "prepare_mcp_import", `{"fresh":{"command":"/missing/new-mcp"}}`
	if result := b.mcpSetup(req); result["ok"] != true || !strings.Contains(result["candidate"].(string), "fresh") {
		t.Fatalf("invalid prepared candidate: %v", result)
	}
	if installed, _ := b.engine.MCP.LoadConfigRawForTeam(team); installed != original {
		t.Fatal("preparing a candidate modified the installed config")
	}
	req.Action, req.Config = "apply_mcp_import", `{"Existing":{"command":"/missing/replacement-mcp"}}`
	if result := b.mcpSetup(req); result["code"] != "mcp_setup_merge_failed" {
		t.Fatalf("duplicate server name was accepted: %v", result)
	}
	req.ID, req.Config = "mcp-merge", `{"fresh":{"command":"/missing/new-mcp"}}`
	if result := b.startMCPSetup(req); result["pending"] != true {
		t.Fatalf("refresh blocked the bridge: %v", result)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case result := <-events:
			if result["id"] != req.ID {
				continue
			}
			installed, _ := b.engine.MCP.LoadConfigRawForTeam(team)
			if result["ok"] != true || !strings.Contains(installed, "existing") || !strings.Contains(installed, "fresh") {
				t.Fatalf("reviewed server was not merged with existing configuration: %v", result)
			}
			return
		case <-timer.C:
			t.Fatal("MCP setup never reported completion")
		}
	}
}
