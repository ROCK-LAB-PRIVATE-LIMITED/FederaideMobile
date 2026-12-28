package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/memory"
	"github.com/rock-lab/fedlite/internal/react"
)

type heldProvider struct{ release chan struct{} }

func (p heldProvider) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "fixture.invalid" {
		return nil, io.EOF
	}
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-p.release:
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"finished"},"finish_reason":"stop"}]}`))}, nil
	}
}

func TestChatSwitchResetsDefaultAgentAndMode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		config.SetDefaultEmbeddingProvider("")
		memory.SetLocalEmbeddingsDisabled(false)
	})

	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(event) {}}}
	send := func(req request) event {
		t.Helper()
		req.Password = "test-password"
		result := b.handle(req)
		if result["ok"] != true {
			t.Fatalf("%s failed: %v", req.Action, result)
		}
		return result
	}
	send(request{Action: "keyring_initialize"})
	t.Cleanup(func() {
		_ = b.engine.Close()
		_ = b.lock.Close()
	})
	for _, name := range []string{"Preferred", "Other"} {
		if err := b.engine.Agents.SaveAgent(config.DefaultAgentConfig(name)); err != nil {
			t.Fatal(err)
		}
	}
	tools := send(request{Action: "get_agent", Name: "Preferred"})["tools"].([]string)
	for _, name := range []string{"docx", "xlsx", "pptx", "search_web_images", "perform_research"} {
		if !slices.Contains(tools, name) {
			t.Fatalf("missing permission control for %s", name)
		}
	}
	if got := b.handle(request{Action: "send_steering_now", Password: "test-password", SessionID: "stale", Path: b.engine.Paths.TeamDir()}); got["code"] != "steering_context_changed" {
		t.Fatal(got)
	}
	ack := send(request{Action: "send_steering_now", SessionID: b.engine.Sessions.CurrentSessionID(), Path: b.engine.Paths.TeamDir()})
	if ack["sent"] != false || ack["status"].(event)["pending_steering"] != 0 {
		t.Fatal(ack)
	}
	tests := []struct {
		req      request
		noMemory bool
	}{
		{request{Action: "clear_all"}, false},
		{request{Action: "clear_all", NoMemory: true}, true},
		{request{Action: "input", Text: "/new"}, false},
		{request{Action: "input", Text: "/new_nomem"}, true},
	}
	send(request{Action: "select_agent", Name: "Other"})
	status := send(request{Action: "set_default_agent", Name: "Preferred"})["status"].(event)
	if status["active_agent"] != "Other" || status["default_agent"] != "Preferred" {
		t.Fatalf("setting the default should not switch the current agent: %v", status)
	}

	if result := send(request{Action: "get_agent", Name: "Preferred"}); result["agent"].(config.AgentConfig).SubagentMaxTokens != config.DefaultSubagentMaxTokens {
		t.Fatalf("default worker context limit was not reported: %v", result)
	}
	send(request{Action: "patch_agent_settings", Agent: json.RawMessage(`{"name":"Preferred","subagent_max_tokens":16000}`)})
	if result := send(request{Action: "get_agent", Name: "Preferred"}); result["agent"].(config.AgentConfig).SubagentMaxTokens != 16000 {
		t.Fatalf("worker context limit was not saved: %v", result)
	}
	bad := b.handle(request{Action: "patch_agent_settings", Password: "test-password",
		Agent: json.RawMessage(`{"name":"Preferred","subagent_max_tokens":999}`)})
	if bad["code"] != "subagent_context_invalid" {
		t.Fatalf("invalid worker context limit accepted: %v", bad)
	}
	for _, tc := range tests {
		send(request{Action: "select_agent", Name: "Other"})
		send(request{Action: "set_mode", Mode: react.ModeFullAuto})
		previous := b.engine.Sessions.CurrentSessionID()
		result := send(tc.req)
		status := result["status"].(event)
		if result["cleared"] != true || status["active_agent"] != "Preferred" || status["mode"] != react.ModeSafe || status["is_nomem"] != tc.noMemory || status["session_id"] == previous {
			t.Errorf("%+v did not start a fresh chat with the default: %v", tc.req, result)
		}
	}

	for _, saved := range []struct {
		dir, id, timestamp string
		noMemory           bool
	}{
		{b.engine.Paths.SessionsDir(), "sess_123", "[Time: 03:42]", false},
		{b.engine.Paths.NoMemSessionsDir(), "sess_nomem_456", "[Time: 23:59 Date: 12/13/2026]", true},
	} {
		path := filepath.Join(saved.dir, saved.id+"_Other.json")
		userText := saved.timestamp + "\nSaved question"
		carry, err := json.Marshal([]map[string]string{
			{"role": "human", "content": userText}, {"role": "ai", "content": "Saved answer"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, carry, 0600); err != nil {
			t.Fatal(err)
		}
		send(request{Action: "select_agent", Name: "Other"})
		send(request{Action: "set_mode", Mode: react.ModeSemiAuto})
		result := send(request{Action: "load_session", Path: path})
		status := result["status"].(event)
		if status["session_id"] != saved.id || status["is_nomem"] != saved.noMemory ||
			status["active_agent"] != "Preferred" || status["mode"] != react.ModeSafe {
			t.Fatalf("saved chat did not reset its controls: %v", status)
		}
		messages := result["messages"].([]event)
		if len(messages) != 2 || messages[0]["content"] != "Saved question" ||
			messages[1]["header"] != "Other" || messages[1]["content"] != "Saved answer" {
			t.Fatalf("saved chat lost its transcript: %v", messages)
		}
		history := b.engine.Sessions.GetHistory("Preferred")
		if len(history) != 3 || history[1].Content != userText || !strings.Contains(history[2].Content, "Saved answer") {
			t.Fatalf("default agent did not join the restored chat: %v", history)
		}
		scopedMode := request{Action: "set_mode", Mode: react.ModeFullAuto, Operation: "device_authorized",
			Password: "test-password", Path: status["team"].(string), SessionID: "previous-chat", Text: string(react.ModeSafe)}
		if result := b.handle(scopedMode); result["code"] != "mode_context_changed" || b.engine.Mode() != react.ModeSafe {
			t.Fatalf("authorization for another chat changed the mode: %v", result)
		}
		scopedMode.SessionID = saved.id
		scopedMode.Text = string(react.ModeSemiAuto)
		if result := b.handle(scopedMode); result["code"] != "mode_context_changed" || b.engine.Mode() != react.ModeSafe {
			t.Fatalf("authorization for another mode changed the mode: %v", result)
		}
		scopedMode.Text = string(react.ModeSafe)
		if result := send(scopedMode); result["status"].(event)["mode"] != react.ModeFullAuto {
			t.Fatalf("matching authorization did not set Full Auto: %v", result)
		}
		send(request{Action: "select_agent", Name: "Other"})
		send(request{Action: "set_mode", Mode: react.ModeSemiAuto})
		status = send(request{Action: "get_current_chat"})["status"].(event)
		if status["active_agent"] != "Other" || status["mode"] != react.ModeSemiAuto {
			t.Fatalf("refreshing the same chat reset its controls: %v", status)
		}
	}

	send(request{Action: "clear_all"})
	recent := filepath.Join(b.engine.Paths.SessionsDir(), "sess_resume_Other.json")
	if err := os.WriteFile(recent, []byte(`[{"role":"human","content":"Resume question"},{"role":"ai","content":"Resume answer"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if now := time.Now().Add(time.Minute); os.Chtimes(recent, now, now) != nil {
		t.Fatal("could not date the resume fixture")
	}
	ordinary := send(request{Action: "keyring_unlock"})
	if ordinary["resumed_chat"] != nil || ordinary["status"].(event)["session_id"] == "sess_resume" {
		t.Fatal("ordinary unlock unexpectedly resumed a saved chat")
	}
	resumed := send(request{Action: "keyring_unlock", Operation: "resume"})
	resumedStatus := resumed["status"].(event)
	resumedMessages := resumed["messages"].([]event)
	if resumed["resumed_chat"] != true || resumedStatus["session_id"] != "sess_resume" ||
		resumedStatus["active_agent"] != "Preferred" || resumedStatus["mode"] != react.ModeSafe ||
		len(resumedMessages) != 2 || resumedMessages[1]["content"] != "Resume answer" {
		t.Fatalf("resume did not restore the latest saved conversation: %v", resumed)
	}

	path := filepath.Join(b.engine.Paths.SessionsDir(), "sess_789_Other.json")
	if err := os.WriteFile(path, []byte(`[{"role":"ai","content":"Finished","tool_outputs":[
		{"name":"fetch_url","content":"Page content","user_remarks":["Check the figures","<AGENT_INTERCOM literal remark>"]},
		{"name":"get_toolresult","content":"Private tool content","user_remarks":["Summarize instead"]}
	]}]`), 0600); err != nil {
		t.Fatal(err)
	}
	messages := send(request{Action: "load_session", Path: path})["messages"].([]event)
	if len(messages) != 6 || messages[0]["type"] != "tool_call" ||
		messages[1]["type"] != "tool_result" || messages[1]["summary"] != "Page content" ||
		messages[5]["role"] != "agent" || messages[5]["content"] != "Finished" {
		t.Fatalf("saved remarks should appear between the tool result and reply: %v", messages)
	}
	for i, text := range []string{"Check the figures", "<AGENT_INTERCOM literal remark>", "Summarize instead"} {
		if message := messages[i+2]; message["role"] != "user" || message["content"] != text {
			t.Fatalf("remark %d did not replay as user text: %v", i, message)
		}
	}

	t.Run("replays shared tool calls before their answer", func(t *testing.T) {
		path := filepath.Join(b.engine.Paths.SessionsDir(), "sess_790_Preferred.json")
		if err := os.WriteFile(path, []byte(`[
			{"role":"human","content":"Question"},
			{"role":"human","content":"<AGENT_INTERCOM sender=\"Other\">\nShared answer\n</AGENT_INTERCOM>"},
			{"role":"human","content":"<AGENT_INTERCOM_TOOL_RESPONSE agent=\"Other\" tool=\"run_terminal_command\">\nFirst result\n</AGENT_INTERCOM_TOOL_RESPONSE>"},
			{"role":"human","content":"<AGENT_INTERCOM_TOOL_RESPONSE agent=\"Other\" tool=\"fetch_url\">\nHidden result\n</AGENT_INTERCOM_TOOL_RESPONSE>"},
			{"role":"human","content":"<AGENT_INTERCOM_TOOL_RESPONSE agent=\"Other\" tool=\"dispatch_subagent\">\nSecond result\n</AGENT_INTERCOM_TOOL_RESPONSE>"},
			{"role":"human","content":"Follow-up"}
		]`), 0600); err != nil {
			t.Fatal(err)
		}
		loaded := b.handle(request{Action: "load_session", Path: path, Password: "test-password"})
		messages, _ := loaded["messages"].([]event)
		if len(messages) != 5 || messages[0]["content"] != "Question" ||
			messages[1]["summary"] != "First result" || messages[2]["summary"] != "Second result" ||
			messages[3]["content"] != "Shared answer" || messages[4]["content"] != "Follow-up" {
			t.Fatalf("unexpected replay order: %v", loaded)
		}
	})

	t.Run("refreshes supplemental relationship axes from the team folder", func(t *testing.T) {
		agent, _ := b.engine.Agents.GetAgent("Other")
		agent.EnableEmotions = true
		agent.Pronouns = "she/her"
		if err := b.engine.Agents.SaveAgent(agent); err != nil {
			t.Fatal(err)
		}
		query := request{Action: "get_inner_life", Name: agent.Name, Value: "inspector_refresh", Password: "test-password"}
		data := b.handle(query)["data"].(event)
		relationships := data["relationships"].([]event)
		if len(relationships) == 0 || relationships[0]["is_user"] != true {
			t.Fatal("the user should be the first relationship")
		}
		axisIDs := func(data event) map[string]bool {
			visible := make(map[string]bool)
			for _, relation := range data["relationships"].([]event) {
				for _, axis := range relation["axes"].([]innerLifeAxis) {
					visible[axis.ID] = true
				}
			}
			return visible
		}
		visible := axisIDs(data)
		if data["enabled"] != true || data["yearning"] != false || visible["romance"] || visible["sexual_desire"] {
			t.Fatalf("unexpected initial affect state: %v", data["enabled"])
		}
		override := filepath.Join(b.engine.Paths.TeamDir(), "affect", agent.Name+".json")
		if err := config.AtomicWriteFile(override, []byte(`{"axes":[
			{"id":"romance","label":"Romance","layer_group":"relational"},
			{"id":"sexual_desire","label":"Desire","layer_group":"relational"}
		]}`), 0600); err != nil {
			t.Fatal(err)
		}
		data = b.handle(query)["data"].(event)
		visible = axisIDs(data)
		if !visible["romance"] || !visible["sexual_desire"] {
			t.Fatal("the agent's configured relationship axes were missing from the inspector")
		}
		sessionID := b.engine.Sessions.CurrentSessionID()
		state := affect.LoadInnerState(b.engine.Paths, agent.Name, false, sessionID)
		state.Mood["excitement"] = 0.5
		state.Relations["User"].Mood["romance"] = 0.6
		state.Relations["User"].Mood["sexual_desire"] = 0.85
		affect.SaveInnerState(b.engine.Paths, agent.Name, state, false, sessionID)
		data = b.handle(query)["data"].(event)
		if data["yearning"] != true || data["afterglow"] != false {
			t.Fatal("Fedlite release availability did not surface as yearning")
		}

		state.Mood["excitement"] = 0
		state.LastReleaseTS = float64(time.Now().Unix())
		affect.SaveInnerState(b.engine.Paths, agent.Name, state, false, sessionID)
		data = b.handle(query)["data"].(event)
		if data["afterglow"] != true || data["yearning"] != false {
			t.Fatal("Fedlite recent activation did not surface as afterglow")
		}

		state.LastReleaseTS = float64(time.Now().Add(-time.Hour).Unix())
		affect.SaveInnerState(b.engine.Paths, agent.Name, state, false, sessionID)
		data = b.handle(query)["data"].(event)
		if data["afterglow"] != false {
			t.Fatal("expired afterglow was still reported")
		}

		b.handle(request{Action: "clear_all", NoMemory: true, Password: "test-password"})
		data = b.handle(query)["data"].(event)
		if data["enabled"] != false || data["yearning"] != false || data["afterglow"] != false {
			t.Fatal("no-memory chat exposed affect state")
		}
	})

	// A stale preference must not prevent starting a new chat.
	send(request{Action: "select_agent", Name: "Other"})
	if err := b.engine.Agents.SetDefaultAgentName("Missing"); err != nil {
		t.Fatal(err)
	}
	if status := send(request{Action: "clear_all"})["status"].(event); status["active_agent"] != "Other" {
		t.Fatalf("missing default should leave the current selection intact: %v", status)
	}
	original := filepath.Join(t.TempDir(), "current-team")
	if created := send(request{Action: "save_team", Name: "Example", Path: original}); created["status"].(event)["team"] != original {
		t.Fatal("new team was not activated")
	}
	send(request{Action: "set_mode", Mode: react.ModeFullAuto})
	next := filepath.Join(t.TempDir(), "replacement-team")
	if err := os.Mkdir(next, 0700); err != nil {
		t.Fatal(err)
	}
	result := send(request{Action: "save_team", Name: "Example", SourcePath: original, Path: next, Operation: "rebind"})
	status = result["status"].(event)
	if result["cleared"] != true || status["team"] != next || status["mode"] != react.ModeSafe {
		t.Fatalf("editing the active team path did not switch chats safely: %v", result)
	}

}

func TestBridgeStartupStatusAndKeystoreAuthentication(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		memory.SetLocalEmbeddingsDisabled(false)
	})

	start := func() (*json.Encoder, *json.Decoder, func()) {
		t.Helper()
		input, client := io.Pipe()
		output, server := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer input.Close()
			defer server.Close()
			done <- serve(t.Context(), input, server)
		}()
		decoder := json.NewDecoder(output)
		var ready event
		if err := decoder.Decode(&ready); err != nil || ready["type"] != "ready" || ready["status"] != nil {
			t.Fatalf("expected a version-only announcement, got %v (%v)", ready, err)
		}
		return json.NewEncoder(client), decoder, func() {
			t.Helper()
			_ = client.Close()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			_ = output.Close()
		}
	}
	send := func(encoder *json.Encoder, decoder *json.Decoder, req request, code string) event {
		t.Helper()
		req.ID = "test"
		if err := encoder.Encode(req); err != nil {
			t.Fatal(err)
		}
		for {
			var message event
			if err := decoder.Decode(&message); err != nil {
				t.Fatal(err)
			}
			if message["type"] != "response" {
				continue
			}
			if message["id"] != req.ID || message["ok"] != (code == "") || (code != "" && message["code"] != code) {
				t.Fatalf("%s: unexpected result %v, expected code %q", req.Action, message, code)
			}
			return message
		}
	}
	checkStartup := func(encoder *json.Encoder, decoder *json.Decoder, needsSetup bool, language string) {
		t.Helper()
		message := send(encoder, decoder, request{Action: "startup_status"}, "")
		if message["action"] != "startup_status" || message["protocol"] != float64(protocolVersion) ||
			message["needs_password_setup"] != needsSetup || message["ui_language"] != language ||
			message["status"] != nil || len(message) != 8 {
			t.Fatalf("unexpected startup status: %v", message)
		}
	}

	encoder, decoder, stop := start()
	checkStartup(encoder, decoder, true, "")
	seen := make(map[string]bool)
	for range 2 {
		message := send(encoder, decoder, request{Action: "keyring_generate"}, "")
		password, _ := message["password"].(string)
		decoded, err := base64.RawURLEncoding.DecodeString(password)
		if err != nil || len(decoded) != 32 || seen[password] {
			t.Fatal("keyring generation did not produce a fresh 256-bit password")
		}
		seen[password] = true
	}
	send(encoder, decoder, request{Action: "get_status"}, "authentication_required")
	send(encoder, decoder, request{Action: "terminal_open", Cols: 80, Rows: 24}, "authentication_required")
	send(encoder, decoder, request{Action: "input", Password: "wrong", Text: "hello"}, "authentication_required")
	if _, err := os.Stat(config.DataDir()); !os.IsNotExist(err) {
		t.Fatalf("locked bridge created state: %v", err)
	}
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "test-password"}, "keyring_uninitialized")
	send(encoder, decoder, request{Action: "keyring_initialize", Password: "test-password"}, "")
	// A lost decision reply is recoverable without sending the action twice.
	for _, req := range []request{
		{Action: "team_operation", Operation: "keep_remote", Approved: true, CallID: "expired", Password: "test-password", Path: "/unregistered"},
		{Action: "get_turn_status", CallID: "expired", Password: "test-password"},
	} {
		if reply := send(encoder, decoder, req, "invalid_team"); reply["decision_id"] != "expired" {
			t.Fatal("decision acknowledgement missing")
		}
	}
	// A new Activity can query the same process after the first ready announcement.
	checkStartup(encoder, decoder, false, "")
	send(encoder, decoder, request{Action: "get_status"}, "authentication_required")
	send(encoder, decoder, request{Action: "set_mode", Password: "wrong", Mode: "EXECUTE"}, "authentication_failed")
	status := send(encoder, decoder, request{Action: "get_status", Password: "test-password"}, "")["status"].(map[string]any)
	bindings := status["function_keys"].(map[string]any)
	if len(bindings) != 11 || bindings["F1"] != "/team" || bindings["F2"] != "/load" || bindings["F10"] != "ide_venv_manager" || bindings["F12"] != "hold_mic" {
		t.Fatalf("unexpected function keys from Fedlite: %v", bindings)
	}
	send(encoder, decoder, request{Action: "set_ui_language", Password: "test-password", Value: "bn"}, "")
	send(encoder, decoder, request{Action: "set_ui_language", Password: "test-password", Value: "invalid"}, "invalid_ui_language")
	if settings := config.LoadGlobalSettings(); settings.UILanguage != "bn" {
		t.Fatalf("language preference changed unexpectedly: %q", settings.UILanguage)
	}
	send(encoder, decoder, request{Action: "get_current_chat", Password: "test-password"}, "")
	send(encoder, decoder, request{Action: "save_agent_data", Password: "test-password", IsNew: true,
		Agent: json.RawMessage(`{"name":"OAuthTest","model":"test-model","base_url":"https://chatgpt.com/backend-api/codex","api_key":"CHATGPT_OAUTH_ACTIVE"}`)}, "")

	stop()

	readKeys := func() *config.Keystore {
		t.Helper()
		keys := config.NewKeystore(config.NewPaths(""), false)
		if err := keys.Unlock("test-password"); err != nil {
			t.Fatal(err)
		}
		return keys
	}
	keys := readKeys()
	if keys.GetAgentAPIKey("OAuthTest", false) != llm.ChatGPTOAuthMarkerKey {
		t.Fatal("OAuth marker missing after saving agent")
	}
	if err := keys.SetAgentAPIKey("OAuthTest", false, ""); err != nil {
		t.Fatal(err)
	}

	encoder, decoder, stop = start()
	checkStartup(encoder, decoder, false, "bn")
	send(encoder, decoder, request{Action: "keyring_initialize", Password: "replacement"}, "keyring_exists")
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "wrong"}, "authentication_failed")
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "test-password"}, "")
	stop()
	if readKeys().GetAgentAPIKey("OAuthTest", false) != "" {
		t.Fatal("unlock rewrote the agent key instead of using the shared OAuth session")
	}

	// Keep a real orchestrator turn waiting inside the provider while using settings.
	provider := heldProvider{make(chan struct{})}
	originalTransport := http.DefaultTransport
	http.DefaultTransport = provider
	defer func() { http.DefaultTransport = originalTransport }()
	encoder, decoder, stop = start()
	send(encoder, decoder, request{Action: "keyring_unlock", Password: "test-password"}, "")
	send(encoder, decoder, request{Action: "save_agent_data", Password: "test-password", IsNew: true, Agent: json.RawMessage(`{"name":"Busy","model":"test","base_url":"https://fixture.invalid","api_key":"fixture","enable_streaming":false}`)}, "")
	for _, invalid := range []string{`{"name":"Busy","acute_duration":0}`, `{"name":"Busy","drive_duration":101}`, `{"name":"Busy","affect_position":"middle"}`, `{"name":"Busy","affect_history":"all"}`, `{"name":"Busy","timeout_seconds":0}`, `{"name":"Busy","timeout_seconds":-1}`, `{"name":"Busy","reasoning_effort":"two words"}`} {
		send(encoder, decoder, request{Action: "patch_agent_settings", Password: "test-password", Agent: json.RawMessage(invalid)}, "invalid_agent")
	}
	send(encoder, decoder, request{Action: "patch_agent_settings", Password: "test-password", Agent: json.RawMessage(`{"name":"Busy","mood_duration":2.5,"timeout_seconds":900,"reasoning_effort":"xhigh","affect_history":"persistent","affect_position":"suffix"}`)}, "")
	saved := send(encoder, decoder, request{Action: "get_agent", Password: "test-password", Name: "Busy"}, "")["agent"].(map[string]any)
	if saved["mood_duration"] != 2.5 || saved["drive_duration"] != float64(1) || saved["affect_history"] != "persistent" || saved["affect_position"] != "suffix" || saved["reasoning_effort"] != "xhigh" || saved["timeout_seconds"] != float64(900) {
		t.Fatal("agent settings did not round trip")
	}
	send(encoder, decoder, request{Action: "input", Password: "test-password", Text: "@@Busy hello"}, "")
	turn := send(encoder, decoder, request{Action: "get_turn_status", Password: "test-password"}, "")["status"].(map[string]any)
	timeline := turn["queue_timeline"].([]any)
	if len(timeline) != 1 || timeline[0].(map[string]any)["executing"].([]any)[0] != true {
		t.Fatal(turn)
	}
	steps := turn["queue_steps"].([]any)
	if len(steps) != 1 {
		t.Fatal(turn)
	}
	active := steps[0].(map[string]any)
	if active["active"] != true || active["parallel"] != true || active["names"].([]any)[0] != "Busy" {
		t.Fatal(active)
	}
	send(encoder, decoder, request{Action: "save_agent_data", Password: "test-password", IsNew: true, Agent: json.RawMessage(`{"name":"Another","model":"test","base_url":"https://fixture.invalid","api_key":"local"}`)}, "")
	send(encoder, decoder, request{Action: "appearance_set_theme", Password: "test-password", Name: "tokyo-night"}, "")
	send(encoder, decoder, request{Action: "patch_agent_settings", Password: "test-password", Agent: json.RawMessage(`{"name":"Busy"}`)}, "agent_in_use")
	close(provider.release)
	// Drain events before shutdown so the running turn can finish writing to the pipe.
	for {
		var msg event
		if err := decoder.Decode(&msg); err != nil {
			t.Fatal(err)
		}
		if msg["type"] == "turn_end" {
			break
		}
	}

	stop()

	workspace := filepath.Join(home, "FederateWorkspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(workspace, "workspace-note")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	encoder, decoder, stop = start()
	send(encoder, decoder, request{Action: "keyring_reset", Password: "replacement"}, "authentication_required")
	reset := send(encoder, decoder, request{Action: "keyring_reset", Password: "replacement", Approved: true}, "")
	if names := send(encoder, decoder, request{Action: "get_status", Password: "replacement"}, "")["status"].(map[string]any)["tool_policy_unavailable"]; names == nil {
		t.Fatal("missing policy warning after keyring reset")
	}
	if got := reset["status"].(map[string]any)["workspace"]; got != filepath.Join(home, "FederaideDefaultWorkspace") {
		t.Fatalf("fresh bridge opened workspace %v", got)
	}
	stop()
	restored := config.NewKeystore(config.NewPaths(""), false)
	if err := restored.Unlock("replacement"); err != nil {
		t.Fatal(err)
	}
	if restored.GetAgentAPIKey("Another", false) != "" {
		t.Fatal("reset retained a credential")
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
		t.Fatal("reset touched workspace data")
	}

}

func TestPromptRegistrationReceipts(t *testing.T) {
	events := make(chan event, 2)
	hooks := bridgeHooks{emit: func(e event) { events <- e }}
	pending := make(chan time.Time, 1)
	hooks.trackDelivery("later", pending)
	cancelled := make(chan time.Time)
	close(cancelled)
	hooks.trackDelivery("cancelled", cancelled)
	if msg := <-events; msg["delivery_id"] != "cancelled" || msg["registered_at"] != nil {
		t.Fatal(msg)
	}
	pending <- time.UnixMilli(12345)
	close(pending)
	select {
	case msg := <-events:
		if msg["delivery_id"] != "later" || msg["registered_at"] != int64(12345) {
			t.Fatal(msg)
		}
	case <-time.After(time.Second):
		t.Fatal("missing receipt")
	}
}

func TestStatusTracksActiveModelAndPreset(t *testing.T) {
	b, _ := automationTestBridge(t)
	a := config.DefaultAgentConfig("Rita")
	a.Model, a.BackupModel, a.OnboardingPersona = "primary", "secondary", "Maya"
	if err := b.engine.Agents.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	for _, backup := range []bool{true, false} {
		if err := b.engine.Agents.SetBackupProvider(t.Context(), a.Name, backup); err != nil {
			t.Fatal(err)
		}
		a.UseBackup = backup
		agents := b.status()["agents"].([]agentSummary)
		if len(agents) != 1 || agents[0].Model != "primary" || agents[0].ActiveModel != a.ActiveModel() || agents[0].Persona != "Maya" {
			t.Fatal(agents)
		}
	}
}

func TestStartupStatusPreservesFedLiteKeystore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".fedlite")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keystore.enc.json"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "global_settings.json"), []byte(`{"ui_language":"bn"}`), 0600); err != nil {
		t.Fatal(err)
	}
	status := startupStatus()
	if status["needs_password_setup"] != false || status["ui_language"] != "bn" {
		t.Fatal(status)
	}
	if _, err := os.Lstat(filepath.Join(home, ".federaide")); !os.IsNotExist(err) {
		t.Fatal("locked probe created storage")
	}
}

func TestSlashSummary(t *testing.T) {
	a := config.DefaultAgentConfig("Ada")
	a.RelationalMoodDuration = 2.5
	a.Backstory = "PRIVATE"
	a.BaseURL = "https://user:PRIVATE@example.org/PRIVATE?token=PRIVATE"
	a.Temperature = 0
	a.UseBackup = true
	a.EnableStreaming = nil
	raw, err := json.Marshal(slashValues(a))
	if err != nil || strings.Contains(string(raw), "PRIVATE") {
		t.Fatal("unexpected private data or serialization failure")
	}
	for _, pair := range []string{`"relational_mood_duration":2.5`, `"drive_duration":1`, `"timeout":300`, `"temperature":0`, `"use_backup":true`, `"enable_streaming":null`, `"base_url":"https://example.org"`} {
		if !strings.Contains(string(raw), pair) {
			t.Error(pair)
		}
	}
}
