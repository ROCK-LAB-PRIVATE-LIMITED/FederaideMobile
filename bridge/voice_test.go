package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
		result := synthesizeVoice(t.Context(), p, cleanSpeechText("[Read this](https://example.com)"), voiceGender("she/her"), voiceSpeed("excited"))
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
