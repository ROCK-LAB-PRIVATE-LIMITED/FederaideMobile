package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/fedvoice"
)

func TestFedVoiceFailuresIdentifyTheProblem(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{fedvoice.HTTPError{Status: 401, Detail: "private server message"}, "voice_credentials"},
		{fedvoice.HTTPError{Status: 403}, "voice_lan_rejected"},
		{fedvoice.HTTPError{Status: 404}, "voice_model_or_reference_missing"},
		{fedvoice.HTTPError{Status: 503}, "voice_server_unavailable"},
		{&net.DNSError{Name: "fedvoice"}, "voice_hostname_unresolved"},
		{&net.OpError{Op: "dial", Net: "tcp"}, "voice_server_unreachable"},
	} {
		got := voiceFailure(tc.err)
		if got["code"] != tc.code || got["detail"] != nil {
			t.Fatalf("failure for %T: %v", tc.err, got)
		}
	}
}

func TestMobileFedVoiceAddressUsesGatewayPortForHTTP(t *testing.T) {
	for entered, expected := range map[string]string{
		"http://192.168.1.42": "http://192.168.1.42:8080",
		"192.168.1.42":        "http://192.168.1.42:8080",
		"http://fedvoice":     "http://fedvoice:8080",
		"http://fedvoice:80":  "http://fedvoice:80",
		"https://fedvoice":    "https://fedvoice",
	} {
		got, err := mobileFedVoiceAddress(entered)
		if err != nil || got != expected {
			t.Errorf("%s: got %q, %v; want %s", entered, got, err, expected)
		}
	}
}

func TestFedVoiceAccountValidationAndSharedConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/capabilities" || r.Header.Get("Authorization") != "Bearer owner-key" {
			t.Error("unexpected account verification request")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"account":"owner","speech":{"model":"voxcpm2"}}`))
	}))
	defer server.Close()
	connection := voiceProfile{Provider: "fedvoice", Endpoint: server.URL, Account: "owner", APIKey: "owner-key"}
	client, err := fedVoiceClient(connection)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := checkedFedVoiceCapabilities(t.Context(), client, "Bob"); !errors.Is(err, errFedVoiceAccountMismatch) {
		t.Fatalf("owner token accepted for Bob: %v", err)
	}
	if caps, err := checkedFedVoiceCapabilities(t.Context(), client, "owner"); err != nil || caps.Account != "owner" {
		t.Fatalf("owner token could not be verified: %+v %v", caps, err)
	}
	settings := voiceSettings{
		Speech: map[string]voiceProfile{"Rita": {Provider: "fedvoice", Voice: "Rita", Auto: true}},
	}
	connection.Model = "small"
	settings.saveProfile("Rita", true, connection, false)
	speech, dictation := settings.speechProfile("Rita"), settings.dictationProfile("Rita")
	if speech.APIKey != "owner-key" || speech.Endpoint != dictation.Endpoint || speech.Account != dictation.Account ||
		speech.Voice != "Rita" || !speech.Auto || dictation.Model != "small" {
		t.Fatalf("account connection or speech/dictation settings did not propagate")
	}
}

func TestFedVoiceCombinedSettingsPreserveOtherProfiles(t *testing.T) {
	settings := voiceSettings{
		Speech: map[string]voiceProfile{
			"Rita": {Provider: "fedvoice", Endpoint: "http://fedvoice:8080", Account: "owner", Voice: "existing-rita", Language: "en", Dedicated: true},
			"Mira": {Provider: "elevenlabs", Voice: "existing-mira"},
		},
		Dictation: voiceProfile{Provider: "elevenlabs", Model: "scribe_v2"},
	}
	var form fedVoiceFormSettings
	if err := json.Unmarshal([]byte(`{"provider":"fedvoice","endpoint":"http://fedvoice:8080","account":"owner",
		"api_key":"test-key","auto":true,"affect":true,"speech_enabled":true}`), &form); err != nil {
		t.Fatal(err)
	}
	settings.saveFedVoiceForm("Rita", form, false)
	speech := settings.speechProfile("Rita")
	if speech.Voice != "existing-rita" || speech.Language != "en" || !speech.Auto || !speech.Affect || speech.APIKey != "test-key" ||
		settings.Dictation.Provider != "elevenlabs" || settings.Speech["Mira"].Voice != "existing-mira" {
		t.Fatalf("combined save changed unrelated settings")
	}
	form.SpeechEnabled = false
	settings.saveFedVoiceForm("Rita", form, false)
	if !settings.speechProfile("Rita").Disabled || settings.speechProfile("Rita").APIKey != "test-key" || settings.dictationProfile("Rita").Provider != "elevenlabs" {
		t.Fatalf("disabling speech changed dictation")
	}
}

func TestDictationProvidersRemainIndependentAcrossAgentsAndLegacySettings(t *testing.T) {
	settings := voiceSettings{
		Dictation:     voiceProfile{Provider: "elevenlabs", Model: "scribe_v2"},
		ElevenLabsKey: "legacy-fixture",
	}
	settings.saveProfile("Rita", true, voiceProfile{Provider: "fedvoice", Endpoint: "http://fedvoice:8080", APIKey: "fedvoice-fixture"}, false)
	settings.saveProfile("Mira", true, voiceProfile{}, false)
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded voiceSettings
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	if profile := reloaded.dictationProfile("Rita"); profile.Provider != "fedvoice" || profile.APIKey != "fedvoice-fixture" {
		t.Fatalf("Rita did not retain FedVoice")
	}
	if reloaded.dictationProfile("Mira").Provider != "" {
		t.Fatal("explicit Off was replaced by the legacy provider")
	}
	if profile := reloaded.dictationProfile("Gary"); profile.Provider != "elevenlabs" || profile.APIKey != "legacy-fixture" {
		t.Fatal("agent without an override lost the legacy provider")
	}
}

func TestFedVoiceImportedWAVFromAppCache(t *testing.T) {
	cache := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	wav := append([]byte("RIFF0000WAVE"), make([]byte, 40)...)
	imported := filepath.Join(cache, "fedlite-voice-import-fixture.wav")
	if err := os.WriteFile(imported, wav, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkspaceVoice(workspace, imported)
	if err != nil || !bytes.Equal(got, wav) {
		t.Fatalf("could not preview imported WAV: %v", err)
	}
	outside := filepath.Join(workspace, filepath.Base(imported))
	if err := os.WriteFile(outside, wav, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkspaceVoice(workspace, outside); err == nil {
		t.Fatal("accepted an absolute path outside the app's import cache")
	}
}

func TestFedVoiceSelectsAvailableTranscriptionModel(t *testing.T) {
	models := []fedvoice.TranscriptionModel{{ID: "medium", Available: true}, {ID: "small", Available: true}, {ID: "large"}}
	if installedTranscriptionModel(models, "medium") != "medium" || installedTranscriptionModel(models, "large") != "small" ||
		installedTranscriptionModel(models[:1], "") != "medium" || installedTranscriptionModel(models[2:], "") != "" {
		t.Fatal("unexpected transcription model fallback")
	}
}

func TestFedVoiceCatalogSpeechAndDictation(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	audio := append([]byte("RIFF0000WAVE"), make([]byte, 40)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing FedVoice token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/capabilities":
			_, _ = w.Write([]byte(`{"speech":{"model":"qwen","directions":true},"voices":["shared/Rita"],"transcription":[{"id":"small","available":true},{"id":"large","available":false}]}`))
		case "/v1/audio/speech":
			var speech fedvoice.Speech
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
			t.Errorf("unexpected FedVoice path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	profile := voiceProfile{Provider: "fedvoice", Endpoint: server.URL, APIKey: "test-token", Affect: true, Model: "small", Language: "en"}
	catalog := fedVoiceCatalog(t.Context(), profile)
	if catalog["ok"] != true || len(catalog["models"].([]fedvoice.TranscriptionModel)) != 1 {
		t.Fatalf("catalog did not restrict choices to enabled models: %v", catalog)
	}
	result := speakFedVoice(t.Context(), profile, config.AgentConfig{Name: "Rita"}, fedvoice.SpokenText("Check-in—now."), nil, nil, nil, nil, "")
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

func TestFedVoiceDesignReplayAndAccept(t *testing.T) {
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
		Name: agent, Filename: "private-test", Text: "Test sample", Config: "Calm and clear"}
	req.Settings, _ = json.Marshal(voiceProfile{Provider: "fedvoice", Endpoint: server.URL, APIKey: "draft-test"})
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
	req.ID, req.Action, req.Operation = "cached", "voice_draft", "elevenlabs_reference"
	req.CallID, req.Text = "", ""
	if result := b.voice(req); result["pending"] != true {
		t.Fatal(result)
	}
	if result := receive(req.ID); result["code"] != "voice_no_elevenlabs_reference" {
		t.Fatalf("missing cache should explain the error: %v", result)
	}
	cached := filepath.Join(os.Getenv("CACHE_DIR"), speechCachePrefix+"last-result.wav")
	if err := os.WriteFile(cached, audio, 0600); err != nil {
		t.Fatal(err)
	}
	rememberElevenLabsReference(team, agent, cached)
	req.ID = "cached-available"
	if result := b.voice(req); result["pending"] != true {
		t.Fatal(result)
	}
	checkAudio(receive(req.ID))
	if len(saved) != 0 {
		t.Fatal("cached audio was uploaded before acceptance")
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
	replay := func(team, session string) []string {
		result := cachedSpeech(t.Context(), team, session, "Rita", "One reply", generate)
		return result["audio_paths"].([]string)
	}
	first := replay("/team", "one")
	if next := replay("/team", "one"); generations != 1 || !reflect.DeepEqual(first, next) {
		t.Fatal("playing a cached reply used the provider again")
	}
	if other := replay("/team", "two"); generations != 2 || reflect.DeepEqual(first, other) {
		t.Fatal("audio was shared across chats")
	}
	if other := replay("/other", "one"); generations != 3 || reflect.DeepEqual(first, other) {
		t.Fatal("audio was shared across teams")
	}
	manifests, _ := filepath.Glob(filepath.Join(dir, "fedlite-voice-cached-*-index"))
	for _, path := range manifests {
		expired := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(path, expired, expired); err != nil {
			t.Fatal(err)
		}
	}
	if next := replay("/team", "one"); generations != 4 || reflect.DeepEqual(first, next) {
		t.Fatal("expired audio was replayed")
	}
}

func TestSpeechProviderSwitchRestoresRoutes(t *testing.T) {
	settings := voiceSettings{}
	fed := voiceProfile{Provider: "fedvoice", Endpoint: "http://fedvoice:8080", Account: "owner", APIKey: "fed-key", Voice: "rita"}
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
		t.Fatalf("FedVoice route lost: %v", publicVoiceProfile(got))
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

func TestLatestElevenLabsReferenceIsAgentScopedAndExpires(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	wav := append([]byte("RIFF0000WAVE"), make([]byte, 40)...)
	path := filepath.Join(cache, speechCachePrefix+"example.wav")
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	rememberElevenLabsReference("team", "Rita", path)
	if latestElevenLabsWAV("team", "Danny") != "" || latestElevenLabsWAV("other", "Rita") != "" {
		t.Fatal("cached reference escaped its team or agent")
	}
	got, err := readElevenLabsReference(latestElevenLabsWAV("team", "Rita"))
	if err != nil || !bytes.Equal(got, wav) {
		t.Fatalf("cached reference unreadable: %v", err)
	}
	expired := time.Now().Add(-2 * speechCacheTTL)
	if err := os.Chtimes(path, expired, expired); err != nil {
		t.Fatal(err)
	}
	if latestElevenLabsWAV("team", "Rita") != "" {
		t.Fatal("expired speech is still offered as a reference")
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

func TestLongCachedReferencePreservesPCMFrameAlignment(t *testing.T) {
	const limit = 2 << 20
	wav := make([]byte, limit+256)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], 24000)
	binary.LittleEndian.PutUint32(wav[28:32], 48000)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:44], uint32(len(wav)-44))
	path := filepath.Join(t.TempDir(), "sample.wav")
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readElevenLabsReference(path)
	if err != nil || len(got) != limit {
		t.Fatalf("reference has %d bytes, got %v", len(got), err)
	}
	if binary.LittleEndian.Uint32(got[4:8]) != limit-8 || binary.LittleEndian.Uint32(got[40:44]) != limit-44 {
		t.Fatal("trimmed reference has incorrect WAV sizes")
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
