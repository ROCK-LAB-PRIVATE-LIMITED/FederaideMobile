package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type voiceTestTransport func(*http.Request) (*http.Response, error)

func (f voiceTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestVoiceProfileKeepsKeysScopedToProviderURL(t *testing.T) {
	old := voiceProfile{Provider: "compatible", Endpoint: "https://voice.example/v1", APIKey: "secret"}
	p := voiceProfile{Provider: "compatible", Endpoint: "https://voice.example/v1/", Model: "tts"}
	next, ok := normalizeVoiceProfile(p, old, false, false)
	if !ok || next.APIKey != "secret" || publicVoiceProfile(next)["has_key"] != true {
		t.Fatalf("same endpoint did not retain the masked credential")
	}
	if data, _ := json.Marshal(publicVoiceProfile(next)); bytes.Contains(data, []byte("secret")) {
		t.Fatal("profile response disclosed the API key")
	}
	p.Endpoint = "http://192.168.1.2:8080/v1"
	next, ok = normalizeVoiceProfile(p, old, false, false)
	if !ok || next.APIKey != "" {
		t.Fatal("old credentials carried over to the LAN")
	}
	p.APIKey = "unsafe"
	if _, ok = normalizeVoiceProfile(p, old, false, false); ok {
		t.Fatal("accepted a key for a cleartext server")
	}
}

func TestVoiceProvidersUseTheirAudioContracts(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	wav := append([]byte("RIFF0000WAVE"), make([]byte, 64)...)
	var routes []string
	old := voiceHTTPClient.Transport
	t.Cleanup(func() { voiceHTTPClient.Transport = old })
	voiceHTTPClient.Transport = voiceTestTransport(func(req *http.Request) (*http.Response, error) {
		route := req.URL.Path
		routes = append(routes, route)
		eleven := req.URL.Host == "api.elevenlabs.io"
		if eleven && req.Header.Get("xi-api-key") != "eleven-key" || !eleven && req.Header.Get("Authorization") != "Bearer local-key" {
			t.Errorf("missing authentication for %s", route)
		}
		status, mime, response := 200, "application/json", []byte(`{"text":"A useful draft."}`)
		switch route {
		case "/v2/voices":
			response = []byte(`{"voices":[{"voice_id":"voice-m","labels":{"gender":"male"}},{"voice_id":"voice-f","labels":{"gender":"female"}}]}`)
		case "/v1/text-to-speech/voice-f", "/v1/audio/speech":
			var body event
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if eleven {
				if body["model_id"] != "eleven_flash_v2_5" || body["text"] != "Read this" ||
					body["voice_settings"].(map[string]any)["speed"] != 1.08 {
					t.Errorf("invalid ElevenLabs speech options: %v", body)
				}
				mime, response = "audio/mpeg", []byte("ID3audio")
			} else {
				if body["input"] != "Read this" || body["voice"] != "female" || body["response_format"] != "wav" {
					t.Errorf("invalid compatible speech options: %v", body)
				}
				mime, response = "audio/wav", wav
			}
		case "/v1/speech-to-text", "/v1/audio/transcriptions":
			if err := req.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			key, model := "model", "whisper"
			if eleven {
				key, model = "model_id", "scribe_v2"
			}
			audio, header, err := req.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(audio)
			audio.Close()
			if req.FormValue(key) != model || header.Filename != "recording.wav" || !bytes.Equal(data, wav) {
				t.Errorf("invalid transcription form at %s", route)
			}
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(bytes.NewReader(response))}, nil
	})
	for _, p := range []voiceProfile{
		{Provider: "elevenlabs", APIKey: "eleven-key", Model: "eleven_flash_v2_5"},
		{Provider: "compatible", Endpoint: "https://voice.example/v1", APIKey: "local-key", Voice: "female", Model: "tts"},
	} {
		result := synthesizeVoice(t.Context(), p, cleanSpeechText("[Read this](https://example.com)"), speechStyle{gender: voiceGender("she/her"), speed: voiceSpeed("excited")})
		if result["ok"] != true {
			t.Fatalf("speech: %v", result)
		}
		speech := result["audio_path"].(string)
		if !strings.HasPrefix(filepath.Base(speech), "fedlite-voice-play-") {
			t.Fatalf("unexpected audio path")
		}
		input := filepath.Join(cache, "fedlite-voice-record-"+p.Provider+".wav")
		if err := os.WriteFile(input, wav, 0600); err != nil {
			t.Fatal(err)
		}
		p.Model = "whisper"
		if p.Provider == "elevenlabs" {
			p.Model = "scribe_v2"
		}
		if result := transcribeVoice(t.Context(), p, input); result["transcript"] != "A useful draft." {
			t.Fatalf("transcription: %v", result)
		}
		if _, err := os.Stat(input); !os.IsNotExist(err) {
			t.Fatalf("recording remained after uploading: %v", err)
		}
	}
	want := []string{"/v2/voices", "/v1/text-to-speech/voice-f", "/v1/speech-to-text", "/v1/audio/speech", "/v1/audio/transcriptions"}
	if !reflect.DeepEqual(routes, want) {
		t.Fatalf("unexpected provider routes %v", routes)
	}
}

func TestElevenLabsTeamKeyCanBeSetAndRotatedFromEitherTab(t *testing.T) {
	settings := voiceSettings{Speech: make(map[string]voiceProfile)}
	speech, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs"}, voiceProfile{}, false, false)
	dictation, _ := normalizeVoiceProfile(voiceProfile{Provider: "elevenlabs", APIKey: "dictation-key"}, voiceProfile{}, false, true)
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

func TestQwenSpeechHonorsTheSelectedServerContract(t *testing.T) {
	t.Setenv("CACHE_DIR", t.TempDir())
	old := voiceHTTPClient.Transport
	t.Cleanup(func() { voiceHTTPClient.Transport = old })
	var bodies []event
	voiceHTTPClient.Transport = voiceTestTransport(func(req *http.Request) (*http.Response, error) {
		var body event
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/wav"}},
			Body: io.NopCloser(strings.NewReader("RIFF0000WAVEaudio"))}, nil
	})
	style := speechStyle{gender: "female", mood: "joyful", speed: 1.08, reference: "sample-b64"}
	for _, input := range []voiceProfile{
		{Provider: "llama", Endpoint: "http://speaker.local:8080", ReferenceText: "A reference"},
		{Provider: "qwen", Endpoint: "http://speaker.local:8091/v1", Affect: true, Description: "A calm alto"},
		{Provider: "qwen", Endpoint: "http://speaker.local:8091/v1", Voice: "vivian", Description: "Speak softly"},
	} {
		profile, ok := normalizeVoiceProfile(input, voiceProfile{}, false, false)
		if !ok || synthesizeVoice(t.Context(), profile, "hello", style)["ok"] != true {
			t.Fatalf("failed to synthesize with %s", profile.Provider)
		}
	}
	if llama := bodies[0]; llama["speaker_ref_b64"] != "sample-b64" || llama["speaker_ref_text"] != "A reference" ||
		llama["instructions"] != nil || llama["speed"] != nil {
		t.Fatalf("unexpected llama-server request: %v", llama)
	}
	if design := bodies[1]; design["task_type"] != "VoiceDesign" || design["voice"] != nil ||
		!strings.Contains(design["instructions"].(string), "A calm alto") || !strings.Contains(design["instructions"].(string), "joyful") {
		t.Fatalf("unexpected VoiceDesign request: %v", design)
	}
	if custom := bodies[2]; custom["task_type"] != "CustomVoice" || custom["voice"] != "vivian" ||
		custom["instructions"] != "Speak softly" {
		t.Fatalf("unexpected CustomVoice request: %v", custom)
	}
}

func TestWhisperDownloadVerifiesWeightsBeforePublishing(t *testing.T) {
	t.Setenv("FEDLITE_WHISPER_MODELS", t.TempDir())
	payload := "fixture weights"
	model := whisperModel{"fixture", "fixture.bin", "pinned", fmt.Sprintf("%x", sha256.Sum256([]byte(payload))), 1}
	old := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = old })
	http.DefaultClient = &http.Client{Transport: voiceTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/ggerganov/whisper.cpp/resolve/pinned/fixture.bin" {
			t.Fatalf("unexpected download URL: %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(payload)),
			Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	progress := func(_, _ int64) {}
	payload = "corrupt data"
	if err := downloadWhisperModel(t.Context(), model, progress); err == nil || model.installed() {
		t.Fatal("a corrupt Whisper model was published")
	}
	if _, err := os.Stat(model.path() + ".part"); !os.IsNotExist(err) {
		t.Fatal("a failed download left staging data behind")
	}
	payload = "fixture weights"
	if err := downloadWhisperModel(t.Context(), model, progress); err != nil || !model.installed() {
		t.Fatalf("the verified download was not installed: %v", err)
	}
}

func TestWhisperUsesLocalExecutableAndDeletesRecording(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CACHE_DIR", dir)
	t.Setenv("FEDLITE_WHISPER_MODELS", dir)
	fixture := filepath.Join(dir, "whisper")
	program := "#!/bin/sh\nfor argument do out=$argument; done\nprintf 'Private transcript' > \"${out}.txt\"\n"
	if err := os.WriteFile(fixture, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FEDLITE_WHISPER", fixture)
	model, _ := lookupWhisperModel("small")
	weights, err := os.Create(model.path())
	if err != nil {
		t.Fatal(err)
	}
	if err := weights.Truncate(model.megabytes * 1000000); err != nil {
		t.Fatal(err)
	}
	if err := weights.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fedlite-voice-record-test.wav")
	if err := os.WriteFile(path, make([]byte, 128), 0600); err != nil {
		t.Fatal(err)
	}
	result := transcribeVoice(t.Context(), voiceProfile{Provider: "whisper", Model: "small"}, path)
	if result["transcript"] != "Private transcript" {
		t.Fatalf("local transcript was not returned: %v", result)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a transcribed recording was left on disk")
	}
}

func TestQwenGGMLVoiceDesignSeparatesPersonaDeliveryAndAffect(t *testing.T) {
	t.Setenv("CACHE_DIR", t.TempDir())
	profile, ok := normalizeVoiceProfile(voiceProfile{
		Provider: "qwen_ggml", Endpoint: "http://speech.example:8080/v1",
		Description: "  A warm alto with clear diction  ", Delivery: " Speak gently ", Affect: true,
		Voice: "legacy-speaker", Reference: "legacy.wav", ReferenceText: "old reference",
	}, voiceProfile{}, false, false)
	if !ok || profile.Model != qwenGGMLModel || profile.Voice != "" || profile.Reference != "" || profile.ReferenceText != "" {
		t.Fatalf("unexpected VoiceDesign profile: %+v", profile)
	}
	if _, ok := normalizeVoiceProfile(profile, voiceProfile{}, false, true); ok {
		t.Fatal("accepted VoiceDesign for dictation")
	}
	old := voiceHTTPClient.Transport
	t.Cleanup(func() { voiceHTTPClient.Transport = old })
	var body event
	voiceHTTPClient.Transport = voiceTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/audio/speech" || req.Method != http.MethodPost {
			t.Fatalf("unexpected speech route: %s %s", req.Method, req.URL)
		}
		body = nil
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/wav"}},
			Body: io.NopCloser(strings.NewReader("RIFF0000WAVEaudio"))}, nil
	})
	style := speechStyle{mood: "delighted", seed: qwenSpeakerSeed("Team", "Rita")}
	if style.seed == qwenSpeakerSeed("Team", "Danny") || style.seed != qwenSpeakerSeed("Team", "Rita") {
		t.Fatal("expected a stable, per-agent seed")
	}
	if got := synthesizeVoice(t.Context(), profile, "The dialogue", style); got["ok"] != true {
		t.Fatalf("VoiceDesign failed: %v", got)
	}
	want := event{
		"model": qwenGGMLModel, "input": "The dialogue", "response_format": "wav", "seed": float64(style.seed),
		"instructions": "A warm alto with clear diction\nDelivery: Speak gently\nCurrent emotional tone: delighted.",
	}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("unexpected VoiceDesign request: %v", body)
	}
	previousCacheKey := profile.cacheInput("The dialogue")
	profile.Affect = false
	if got := synthesizeVoice(t.Context(), profile, "The dialogue", style); got["ok"] != true ||
		body["instructions"] != "A warm alto with clear diction\nDelivery: Speak gently" {
		t.Fatalf("disabling affect should keep the persona and delivery: %v", body)
	}
	if profile.cacheInput("The dialogue") == previousCacheKey {
		t.Fatal("changing voice instructions did not invalidate the audio")
	}
}

func TestVoiceDesignReportsUnsupportedLlamaAndWrongCheckpoints(t *testing.T) {
	t.Setenv("CACHE_DIR", t.TempDir())
	old := voiceHTTPClient.Transport
	t.Cleanup(func() { voiceHTTPClient.Transport = old })
	profile := voiceProfile{Provider: "qwen_ggml", Endpoint: "http://speech.example/v1", Model: qwenGGMLModel}
	for _, tc := range []struct {
		name, server, response, code string
		status                       int
	}{
		{"llama", "llama.cpp", "RIFF0000WAVEaudio", "voice_qwen_llama_unsupported", 200},
		{"base", "", `{"error":{"message":"--instruct is not supported for base models"}}`, "voice_qwen_wrong_checkpoint", 400},
		{"custom voice", "", `{"error":{"message":"custom_voice models require --speaker"}}`, "voice_qwen_wrong_checkpoint", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			voiceHTTPClient.Transport = voiceTestTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Server": {tc.server}},
					Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})
			if got := synthesizeVoice(t.Context(), profile, "hello", speechStyle{}); got["code"] != tc.code {
				t.Fatalf("wanted %s, got %v", tc.code, got)
			}
		})
	}
}

func TestWhisperEnglishDefaultPreservesMultilingualModels(t *testing.T) {
	t.Setenv("FEDLITE_WHISPER_MODELS", t.TempDir())
	p, ok := normalizeVoiceProfile(voiceProfile{Provider: "whisper"}, voiceProfile{}, false, true)
	if !ok || p.Model != "small.en" {
		t.Fatalf("unexpected default Whisper profile: %+v", p)
	}
	en, _ := lookupWhisperModel("small.en")
	multi, _ := lookupWhisperModel("small")
	if en.language() != "en" || multi.language() != "auto" || en.path() == multi.path() {
		t.Fatal("Small English and multilingual models should use separate weights")
	}
	large, _ := lookupWhisperModel("large")
	largeEnglish, _ := lookupWhisperModel("large.en")
	if large.path() != largeEnglish.path() || largeEnglish.language() != "en" {
		t.Fatal("Large v3 should share weights across English and multilingual modes")
	}
}

func TestWhisperErrorsAreVisibleWithoutExposingCommandOutput(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FEDLITE_WHISPER_MODELS", dir)
	model, _ := lookupWhisperModel("small.en")
	weights, err := os.Create(model.path())
	if err != nil {
		t.Fatal(err)
	}
	if err := weights.Truncate(model.megabytes * 1000000); err != nil {
		t.Fatal(err)
	}
	if err := weights.Close(); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(dir, "whisper")
	t.Setenv("FEDLITE_WHISPER", fixture)
	for _, tc := range []struct{ program, code string }{
		{"exit 0", "voice_whisper_no_output"},
		{"printf 'failed to read audio file private-path' >&2; exit 0", "voice_whisper_audio_failed"},
		{"printf 'failed to initialize whisper context private-path' >&2; exit 1", "voice_whisper_model_failed"},
		{"printf 'CANNOT LINK EXECUTABLE private-path' >&2; exit 1", "voice_whisper_launch"},
	} {
		if err := os.WriteFile(fixture, []byte("#!/bin/sh\n"+tc.program+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		result := transcribeWithWhisper(t.Context(), model.id, filepath.Join(dir, "recording.wav"))
		if result["code"] != tc.code || result["detail"] != nil {
			t.Fatalf("unexpected error event: %+v", result)
		}
	}
}
