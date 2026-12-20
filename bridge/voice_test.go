package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/voxfederaide"
)

func TestVoxFederaideFailuresIdentifyTheProblem(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{voxfederaide.HTTPError{Status: 401, Detail: "private server message"}, "voice_credentials"},
		{voxfederaide.HTTPError{Status: 403}, "voice_lan_rejected"},
		{voxfederaide.HTTPError{Status: 404}, "voice_model_or_reference_missing"},
		{voxfederaide.HTTPError{Status: 503}, "voice_server_unavailable"},
		{&net.DNSError{Name: "voxfederaide"}, "voice_hostname_unresolved"},
		{&net.OpError{Op: "dial", Net: "tcp"}, "voice_server_unreachable"},
	} {
		got := voiceFailure(tc.err)
		if got["code"] != tc.code || got["detail"] != nil {
			t.Fatalf("failure for %T: %v", tc.err, got)
		}
	}
}

func TestMobileVoxFederaideAddressUsesGatewayPortForHTTP(t *testing.T) {
	for entered, expected := range map[string]string{
		"http://192.168.1.42":    "http://192.168.1.42:8080",
		"192.168.1.42":           "http://192.168.1.42:8080",
		"http://voxfederaide":    "http://voxfederaide:8080",
		"http://voxfederaide:80": "http://voxfederaide:80",
		"https://voxfederaide":   "https://voxfederaide",
	} {
		got, err := mobileVoxFederaideAddress(entered)
		if err != nil || got != expected {
			t.Errorf("%s: got %q, %v; want %s", entered, got, err, expected)
		}
	}
}

func TestVoxFederaideAccountValidationAndSharedConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/capabilities" || r.Header.Get("Authorization") != "Bearer owner-key" {
			t.Error("unexpected account verification request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"account":"owner","speech":{"model":"voxcpm2"}}`))
	}))
	defer server.Close()
	connection := voiceProfile{Provider: "voxfederaide", Endpoint: server.URL, Account: "owner", APIKey: "owner-key"}
	client, err := voxFederaideClient(connection)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := checkedVoxFederaideCapabilities(t.Context(), client, "Bob"); !errors.Is(err, errVoxFederaideAccountMismatch) {
		t.Fatalf("owner token accepted for Bob: %v", err)
	}
	if caps, err := checkedVoxFederaideCapabilities(t.Context(), client, "owner"); err != nil || caps.Account != "owner" {
		t.Fatalf("owner token could not be verified: %+v %v", caps, err)
	}
	settings := voiceSettings{
		Speech: map[string]voiceProfile{"Rita": {Provider: "voxfederaide", Voice: "Rita", Auto: true}},
	}
	connection.Model = "small"
	settings.saveProfile("Rita", true, connection, false)
	speech, dictation := settings.speechProfile("Rita"), settings.dictationProfile("Rita")
	if speech.APIKey != "owner-key" || speech.Endpoint != dictation.Endpoint || speech.Account != dictation.Account ||
		speech.Voice != "Rita" || !speech.Auto || dictation.Model != "small" {
		t.Fatalf("account connection or speech/dictation settings did not propagate")
	}
}

func TestVoxFederaideCombinedSettingsPreserveOtherProfiles(t *testing.T) {
	settings := voiceSettings{
		Speech: map[string]voiceProfile{
			"Rita": {Provider: "voxfederaide", Endpoint: "http://voxfederaide:8080", Account: "owner", Voice: "existing-rita", Language: "en", Dedicated: true},
			"Mira": {Provider: "elevenlabs", Voice: "existing-mira"},
		},
		Dictation: voiceProfile{Provider: "elevenlabs", Model: "scribe_v2"},
	}
	var form voxFederaideFormSettings
	if err := json.Unmarshal([]byte(`{"provider":"voxfederaide","endpoint":"http://voxfederaide:8080","account":"owner",
		"api_key":"test-key","auto":true,"affect":true,"speech_enabled":true}`), &form); err != nil {
		t.Fatal(err)
	}
	settings.saveVoxFederaideForm("Rita", form, false)
	speech := settings.speechProfile("Rita")
	if speech.Voice != "existing-rita" || speech.Language != "en" || !speech.Auto || !speech.Affect || speech.APIKey != "test-key" ||
		settings.Dictation.Provider != "elevenlabs" || settings.Speech["Mira"].Voice != "existing-mira" {
		t.Fatalf("combined save changed unrelated settings")
	}
	form.SpeechEnabled = false
	settings.saveVoxFederaideForm("Rita", form, false)
	if !settings.speechProfile("Rita").Disabled || settings.speechProfile("Rita").APIKey != "test-key" || settings.dictationProfile("Rita").Provider != "elevenlabs" {
		t.Fatalf("disabling speech changed dictation")
	}
}

func TestDictationProvidersRemainIndependentAcrossAgentsAndLegacySettings(t *testing.T) {
	settings := voiceSettings{
		Dictation:     voiceProfile{Provider: "elevenlabs", Model: "scribe_v2"},
		ElevenLabsKey: "legacy-fixture",
	}
	settings.saveProfile("Rita", true, voiceProfile{Provider: "voxfederaide", Endpoint: "http://voxfederaide:8080", APIKey: "voxfederaide-fixture"}, false)
	settings.saveProfile("Mira", true, voiceProfile{}, false)
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded voiceSettings
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	if profile := reloaded.dictationProfile("Rita"); profile.Provider != "voxfederaide" || profile.APIKey != "voxfederaide-fixture" {
		t.Fatalf("Rita did not retain VoxFederaide")
	}
	if reloaded.dictationProfile("Mira").Provider != "" {
		t.Fatal("explicit Off was replaced by the legacy provider")
	}
	if profile := reloaded.dictationProfile("Gary"); profile.Provider != "elevenlabs" || profile.APIKey != "legacy-fixture" {
		t.Fatal("agent without an override lost the legacy provider")
	}
}

func TestVoiceSettingsKeepExistingGatewayRoutesAndCredentials(t *testing.T) {
	old := config.LegacyVoiceProvider
	raw := []byte(fmt.Sprintf(`{
		"%[1]s_connection": {"provider":"%[1]s","endpoint":"https://gateway.example","account":"owner"},
		"%[1]s_keys": {"https://gateway.example":"existing-token"},
		"speech":{"Rita":{"provider":"%[1]s","voice":"rita"}},
		"dictation_routes":{"Rita":{"%[1]s":{"provider":"%[1]s","model":"small"}}}
	}`, old))
	var settings voiceSettings
	if err := decodeVoiceSettings(raw, &settings); err != nil {
		t.Fatal(err)
	}
	speech := settings.speechProfile("Rita")
	if speech.Provider != "voxfederaide" || speech.Account != "owner" || speech.Voice != "rita" || speech.APIKey != "existing-token" {
		t.Fatal("saved speech profile did not retain its connection, token, and voice")
	}
	if dictation := settings.dictationRoute("Rita", "voxfederaide"); dictation.Model != "small" || dictation.Provider != "voxfederaide" {
		t.Fatal("saved dictation route did not retain its model")
	}
}

func TestVoxFederaideSelectsAvailableTranscriptionModel(t *testing.T) {
	models := []voxfederaide.TranscriptionModel{{ID: "medium", Available: true}, {ID: "small", Available: true}, {ID: "large"}}
	if installedTranscriptionModel(models, "medium") != "medium" || installedTranscriptionModel(models, "large") != "small" ||
		installedTranscriptionModel(models[:1], "") != "medium" || installedTranscriptionModel(models[2:], "") != "" {
		t.Fatal("unexpected transcription model fallback")
	}
}

func TestVoxFederaideCatalogSpeechAndDictation(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	audio := append([]byte("RIFF0000WAVE"), make([]byte, 40)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing VoxFederaide token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/capabilities":
			_, _ = w.Write([]byte(`{"speech":{"model":"qwen","directions":true},"voices":["shared/Rita"],"transcription":[{"id":"small","available":true},{"id":"large","available":false}]}`))
		case "/v1/audio/speech":
			var speech voxfederaide.Speech
			if err := json.NewDecoder(r.Body).Decode(&speech); err != nil || speech.Voice != "shared/Rita" ||
				speech.Input != "Check-in — now." || speech.Lang != "en" || speech.Stream || speech.Instructions != "" {
				t.Errorf("unexpected Qwen request: %+v (%v)", speech, err)
			}
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(audio)
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(4096); err != nil || r.FormValue("model") != "small" || r.FormValue("language") != "en" {
				t.Errorf("unexpected transcription form: %v", err)
			}
			_, _ = w.Write([]byte(`{"text":"hello"}`))
		default:
			t.Errorf("unexpected VoxFederaide path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	profile := voiceProfile{Provider: "voxfederaide", Endpoint: server.URL, APIKey: "test-token", Affect: true, Model: "small", Language: "en"}
	catalog := voxFederaideCatalog(t.Context(), profile)
	if catalog["ok"] != true || len(catalog["models"].([]voxfederaide.TranscriptionModel)) != 1 {
		t.Fatalf("catalog did not restrict choices to enabled models: %v", catalog)
	}
	result := speakVoxFederaide(t.Context(), profile, config.AgentConfig{Name: "Rita"}, voxfederaide.SpokenText("Check-in—now."), nil, nil, nil, nil, "")
	if result["ok"] != true {
		t.Fatalf("speech failed: %v", result)
	}
	generated, err := os.ReadFile(result["audio_paths"].([]string)[0])
	if err != nil || !bytes.Equal(generated, audio) {
		t.Fatalf("native audio: %q (%v)", generated, err)
	}
	recording := filepath.Join(cache, "fedlite-voice-record-test.wav")
	if err := os.WriteFile(recording, audio, 0600); err != nil {
		t.Fatal(err)
	}
	result = transcribeVoice(t.Context(), profile, recording)
	if result["ok"] != true || result["transcript"] != "hello" {
		t.Fatalf("transcription failed: %v", result)
	}
}

func TestVoxFederaideDesignReplayAndAccept(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CACHE_DIR", t.TempDir())
	config.SetDisableOSKeychain(true)
	t.Cleanup(func() { config.SetDisableOSKeychain(false) })
	audio := append([]byte("RIFF0000WAVE"), make([]byte, 38)...)
	saved := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer draft-test" {
			t.Error("missing voice design credentials")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/capabilities":
			_, _ = w.Write([]byte(`{"account":"owner","speech":{"model":"voxcpm2"}}`))
		case "/v1/audio/design":
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
				request["input"] != "Test sample" || request["instructions"] != "Calm and clear" {
				t.Errorf("unexpected design: %v (%v)", request, err)
			}
			_, _ = w.Write(audio)
		case "/v1/voices/Rita/design":
			var request struct {
				Audio  []byte
				Sample string
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Sample != "Test sample" {
				t.Errorf("invalid saved reference: %v", err)
			}
			saved <- request.Audio
			_, _ = w.Write([]byte(`{"voice":"Rita"}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	events := make(chan event, 64)
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(msg event) { events <- msg }}}
	if result := b.handle(request{Action: "keyring_initialize", Password: "voice-test-password"}); result["ok"] != true {
		t.Fatal(result)
	}
	t.Cleanup(func() { _ = b.engine.Close(); _ = b.lock.Close() })
	const agent = "Rita"
	if err := b.engine.Agents.SaveAgent(config.DefaultAgentConfig(agent)); err != nil {
		t.Fatal(err)
	}
	team, session := b.engine.Paths.TeamDir(), b.engine.Sessions.CurrentSessionID()
	req := request{ID: "generate", Action: "voice_draft", Operation: "design", Path: team, SessionID: session,
		Name: agent, Text: "Test sample", Config: "Calm and clear"}
	req.Settings, _ = json.Marshal(voiceProfile{Provider: "voxfederaide", Endpoint: server.URL, APIKey: "draft-test"})
	receive := func(id string) event {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case msg := <-events:
				if msg["id"] == id {
					return msg
				}
			case <-timer.C:
				t.Fatalf("timed out waiting for %s", id)
			}
		}
	}
	result := b.voice(req)
	if result["pending"] != true {
		t.Fatal(result)
	}
	req.CallID = result["draft_id"].(string)
	checkAudio := func(result event) {
		t.Helper()
		if result["ok"] != true {
			t.Fatal(result)
		}
		got, err := os.ReadFile(result["audio_path"].(string))
		if err != nil || !bytes.Equal(got, audio) {
			t.Fatalf("preview did not match generated audio: %v", err)
		}
	}
	checkAudio(receive(req.ID))
	req.Action = "voice_draft_replay"
	checkAudio(b.voice(req))
	foreign := req
	foreign.SessionID = "another-conversation"
	if result := b.voice(foreign); result["code"] != "voice_context_changed" {
		t.Fatalf("preview was exposed outside its conversation: %v", result)
	}
	if len(saved) != 0 {
		t.Fatal("the server received a reference before acceptance")
	}
	req.ID, req.Action = "accept", "voice_draft_accept"
	if result := b.voice(req); result["pending"] != true {
		t.Fatal(result)
	}
	if result := receive(req.ID); result["voice"] != "Rita" || !bytes.Equal(<-saved, audio) {
		t.Fatalf("wrong saved voice: %v", result)
	}
	req.Action = "voice_draft_replay"
	if result := b.voice(req); result["code"] != "voice_no_draft" {
		t.Fatalf("accepted draft is still live: %v", result)
	}
}

func TestVoiceDraftRejectsAudioImport(t *testing.T) {
	var b bridge
	for _, input := range []struct{ operation, source string }{
		{"reference", "/workspace/sample.wav"},
		{"elevenlabs_reference", ""},
		{"design", "/workspace/sample.wav"},
		{"design", "/cache/fedlite-voice-cached-latest-elevenlabs-reply.wav"},
	} {
		req := request{
			Action: "voice_draft", Operation: input.operation, SourcePath: input.source,
			Path: "team", SessionID: "chat",
		}
		if result := b.voiceDesign(req, voiceSettings{}, "team", "chat"); result["code"] != "voice_invalid" {
			t.Fatalf("accepted a voice import through %s: %v", input.operation, result)
		}
	}
	for _, req := range []request{
		{Action: "voice_draft", Operation: "design", Data: "encoded-audio"},
		{Action: "voice_draft_accept", Filename: "voice.wav"},
	} {
		req.Path, req.SessionID = "team", "chat"
		if result := b.voiceDesign(req, voiceSettings{}, "team", "chat"); result["code"] != "voice_invalid" {
			t.Fatalf("accepted an audio payload through %s: %v", req.Action, result)
		}
	}
}

func TestElevenLabsSpeechUsesIndependentEndpointsAndCredentials(t *testing.T) {
	settings := voiceSettings{Speech: make(map[string]voiceProfile)}
	dictation, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs", APIKey: "dictation-key"}, true)
	settings.saveProfile("Rita", true, dictation, false)
	rita, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs"}, false)
	rita.APIKey = settings.speechKey("Rita", rita)
	settings.saveProfile("Rita", false, rita, false)
	gary, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs", Endpoint: "https://gary.example"}, false)
	if key := settings.speechKey("Gary", gary); key != "" {
		t.Fatal("new endpoint inherited the dictation key")
	}
	gary.APIKey = "gary-tts-key"
	public := settings.saveProfile("Gary", false, gary, false)
	if gary := settings.speechProfile("Gary"); gary.Endpoint != "https://gary.example" || gary.APIKey != "gary-tts-key" {
		t.Fatal("Gary's dedicated route was lost")
	}
	if rita := settings.speechProfile("Rita"); rita.Endpoint != elevenLabsSpeechDefault || rita.APIKey != "dictation-key" {
		t.Fatal("Gary's route changed Rita's settings")
	}
	raw, _ := json.Marshal(public)
	if bytes.Contains(raw, []byte("gary-tts-key")) || public["has_key"] != true {
		t.Fatal("speech key must appear only as a masked placeholder")
	}
	dictation.APIKey = "new-dictation-key"
	settings.saveProfile("Rita", true, dictation, false)
	if settings.dictationProfile("Rita").APIKey != "new-dictation-key" || settings.speechProfile("Rita").APIKey != "dictation-key" {
		t.Fatal("dictation key rotation changed a dedicated speech key")
	}
}

func TestCustomElevenLabsSpeechUsesTheSelectedServer(t *testing.T) {
	wav := append([]byte("RIFF0000WAVE"), make([]byte, 40)...)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/text-to-speech/rita" || r.URL.Query().Get("output_format") != "wav_24000" || r.Header.Get("xi-api-key") != "rita-speech-key" {
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(wav)
	}))
	defer server.Close()
	client, err := newElevenLabsSpeechClient(voiceProfile{Endpoint: server.URL, APIKey: "rita-speech-key"})
	if err != nil {
		t.Fatal(err)
	}
	proxy := client.(*elevenLabsSpeechProxy)
	proxy.http.Transport = server.Client().Transport
	audio, err := client.Synthesize(t.Context(), "[laughs] Hello.", "rita", "", 1)
	if err != nil || !bytes.Equal(audio, wav) {
		t.Fatalf("unexpected speech result: %q, %v", audio, err)
	}
}

func TestLegacyElevenLabsKeysMigrateWithoutLeavingOverrides(t *testing.T) {
	settings := voiceSettings{
		ElevenLabsKey: "team", Dictation: voiceProfile{Provider: "elevenlabs", APIKey: "old-dictation"},
		Speech: map[string]voiceProfile{"Rita": {Provider: "elevenlabs", APIKey: "old-speech"}},
	}
	settings.migrateElevenLabsKeys()
	if settings.speechProfile("Rita").APIKey != "team" || settings.Dictation.APIKey != "" ||
		settings.Speech["Rita"].APIKey != "" {
		t.Fatal("migration did not consolidate the team key")
	}
}

func TestGeneratedSpeechIsReplayedUntilExpiry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CACHE_DIR", dir)
	generations := 0
	generate := func() event {
		generations++
		file, err := os.CreateTemp(dir, "fedlite-voice-play-*.wav")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString("audio"); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		return event{"ok": true, "audio_paths": []string{file.Name()}}
	}
	legacy := filepath.Join(dir, speechCachePrefix+"old-reference")
	if err := os.WriteFile(legacy, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	replay := func(provider, team, session, reply string) string {
		t.Helper()
		result := cachedSpeech(t.Context(), provider, team, session, "Rita", reply, generate)
		paths := result["audio_paths"].([]string)
		if len(paths) != 1 {
			t.Fatalf("unexpected clips: %v", paths)
		}
		return paths[0]
	}
	first := replay("elevenlabs", "/team", "one", "First reply")
	replayed := replay("elevenlabs", "/team", "one", "First reply")
	if generations != 1 || first == replayed {
		t.Fatal("cache hit should use a separate playback path without calling the provider")
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy reference index survived upgrade")
	}
	replay("voxfederaide", "/team", "one", "First reply")
	replay("elevenlabs", "/other", "one", "First reply")
	replay("elevenlabs", "/team", "two", "Second reply")
	if generations != 4 {
		t.Fatal("a different provider, team, or chat reused speech")
	}
	if contents, err := os.ReadFile(first); err != nil || string(contents) != "audio" {
		t.Fatal("cache eviction interrupted existing playback")
	}
	manifests, _ := filepath.Glob(filepath.Join(dir, latestSpeechPrefix+"*-index"))
	if len(manifests) != 3 {
		t.Fatalf("expected one cache entry per provider and team, got %v", manifests)
	}
	replay("voxfederaide", "/team", "one", "First reply")
	replay("elevenlabs", "/team", "one", "First reply")
	if generations != 5 {
		t.Fatal("eviction should remove only the older reply for the same provider and team")
	}
	expired := time.Now().Add(-2 * speechCacheTTL)
	manifests, _ = filepath.Glob(filepath.Join(dir, latestSpeechPrefix+"*-index"))
	for _, path := range manifests {
		if err := os.Chtimes(path, expired, expired); err != nil {
			t.Fatal(err)
		}
	}
	replay("elevenlabs", "/team", "one", "First reply")
	if generations != 6 {
		t.Fatal("expired audio was replayed")
	}
}

func TestSpeechProviderSwitchRestoresRoutes(t *testing.T) {
	settings := voiceSettings{}
	fed := voiceProfile{Provider: "voxfederaide", Endpoint: "http://voxfederaide:8080", Account: "owner", APIKey: "fed-key", Voice: "rita"}
	eleven := voiceProfile{Provider: "elevenlabs", Endpoint: "https://example.com", APIKey: "eleven-key", Voice: "other", Model: "model", Sentences: true}
	settings.saveProfile("Rita", false, eleven, false)
	fed.Disabled = true
	settings.saveProfile("Rita", false, fed, false)
	if settings.speechProfile("Rita").Provider != "elevenlabs" {
		t.Fatal("editing an inactive provider switched active speech")
	}
	fed.APIKey = ""
	fed.Disabled = false
	settings.saveProfile("Rita", false, fed, false)
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded voiceSettings
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.speechProfile("Rita"); got.APIKey != "fed-key" || got.Voice != "rita" {
		t.Fatalf("VoxFederaide route lost: %v", publicVoiceProfile(got))
	}
	if got := reloaded.speechRoute("Rita", "elevenlabs"); got.APIKey != "eleven-key" || got.Endpoint != eleven.Endpoint || got.Model != eleven.Model || !got.Sentences {
		t.Fatalf("ElevenLabs route lost: %v", publicVoiceProfile(got))
	}
	if key := reloaded.speechKey("Rita", voiceProfile{Provider: "elevenlabs", Endpoint: "https://wrong.example"}); key != "" {
		t.Fatal("a different origin inherited a saved key")
	}
	public, _ := json.Marshal(reloaded.publicVoiceRoutes("Rita", false))
	if bytes.Contains(public, []byte("fed-key")) || bytes.Contains(public, []byte("eleven-key")) {
		t.Fatal("public provider routes include API keys")
	}
}

func TestWholeReplyMakesOneSpeechRequest(t *testing.T) {
	t.Setenv("CACHE_DIR", t.TempDir())
	reply := strings.Repeat("This entire reply is sent at once. ", 100)
	var requests []string
	generate := func(input string) ([]byte, error) {
		requests = append(requests, input)
		return []byte("audio"), nil
	}
	if result := writeVoiceClips(reply, false, ".wav", generate); result["ok"] != true ||
		len(requests) != 1 || requests[0] != strings.TrimSpace(reply) {
		t.Fatalf("whole mode made %d synthesis requests", len(requests))
	}
	requests = nil
	if result := writeVoiceClips("Dr. Rao spoke. Same paragraph.\n\nThen she left.", true, ".wav", generate); result["ok"] != true ||
		len(requests) != 2 || requests[0] != "Dr. Rao spoke. Same paragraph." || requests[1] != "Then she left." {
		t.Fatalf("paragraph mode sent %q", requests)
	}
}

func TestVoiceParagraphsArriveBeforeStreamEnd(t *testing.T) {
	var spoken []string
	hooks := bridgeHooks{emit: func(msg event) {
		if msg["type"] == "voice_paragraphs" {
			spoken = append(spoken, msg["paragraphs"].([]string)...)
		}
	}}
	hooks.OnAIMessageStart("Rita", "")
	hooks.OnAIMessageDelta("Rita", "One. Still one.\n\nTwo")
	if !slices.Equal(spoken, []string{"One. Still one."}) {
		t.Fatalf("first update spoke %q", spoken)
	}
	hooks.OnAIMessageDelta("Rita", "One. Still one.\n\nTwo now complete\n```go\nhidden\n")
	if !slices.Equal(spoken, []string{"One. Still one.", "Two now complete"}) {
		t.Fatalf("second update spoke %q", spoken)
	}
	hooks.OnAIMessageDelta("Rita", "One. Still one.\n\nTwo now complete\n```go\nhidden\n```\nEnd")
	hooks.OnAIMessageEnd("Rita")
	if !slices.Equal(spoken, []string{"One. Still one.", "Two now complete", "End"}) {
		t.Fatalf("end spoke %q", spoken)
	}
}
