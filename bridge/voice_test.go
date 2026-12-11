package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/fedvoice"
)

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
				speech.Input != "Check-in — now." || speech.Stream || speech.Instructions != "" {
				t.Errorf("unexpected Qwen request: %+v (%v)", speech, err)
			}
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(audio)
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(4096); err != nil || r.FormValue("model") != "small" {
				t.Errorf("unexpected transcription form: %v", err)
			}
			_, _ = w.Write([]byte(`{"text":"hello"}`))
		default:
			t.Errorf("unexpected FedVoice path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	profile := voiceProfile{Provider: "fedvoice", Endpoint: server.URL, APIKey: "test-token", Affect: true, Model: "small"}
	catalog := fedVoiceCatalog(t.Context(), profile)
	if catalog["ok"] != true || len(catalog["models"].([]fedvoice.TranscriptionModel)) != 1 {
		t.Fatalf("catalog did not restrict choices to enabled models: %v", catalog)
	}
	result := speakFedVoice(t.Context(), profile, config.AgentConfig{Name: "Rita"}, fedvoice.SpokenText("Check-in—now."), nil, nil, nil, "team", "chat")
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

func TestElevenLabsTeamKeyCanBeSetAndRotatedFromEitherTab(t *testing.T) {
	settings := voiceSettings{Speech: make(map[string]voiceProfile)}
	speech, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs"}, false)
	dictation, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs", APIKey: "dictation-key"}, true)
	if speech.Model != "eleven_v4_turbo" || dictation.Model != "scribe_v2" {
		t.Fatal("unexpected ElevenLabs defaults")
	}
	settings.saveProfile("", true, dictation, false)
	settings.saveProfile("Rita", false, speech, false)
	if settings.speechProfile("Rita").APIKey != "dictation-key" {
		t.Fatal("speech did not inherit the key from Dictation")
	}
	speech.APIKey = "rotated-key"
	public := settings.saveProfile("Rita", false, speech, false)
	if settings.withTeamKey(settings.Dictation).APIKey != "rotated-key" {
		t.Fatal("dictation did not receive the rotated key")
	}
	raw, _ := json.Marshal(public)
	if bytes.Contains(raw, []byte("rotated-key")) || public["has_key"] != true {
		t.Fatal("shared key must appear only as a masked placeholder")
	}
	settings.saveProfile("", true, dictation, true)
	if settings.speechProfile("Rita").APIKey != "" || settings.Dictation.APIKey != "" {
		t.Fatal("clearing the team key left an active key")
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
