package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/elevenlabs"
	"github.com/rock-lab/fedlite/internal/fedvoice"
)

const elevenLabsSpeechDefault = "https://api.elevenlabs.io"

type elevenLabsSpeechClient interface {
	ResolveVoice(context.Context, string, string) (string, error)
	Synthesize(context.Context, string, string, string, float64) ([]byte, error)
}

func elevenLabsSpeechEndpoint(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return elevenLabsSpeechDefault, nil
	}
	address, err := fedvoice.ServerAddress(value)
	if err != nil || !strings.HasPrefix(address, "https://") {
		return "", fmt.Errorf("invalid ElevenLabs-compatible HTTPS origin")
	}
	return address, nil
}

func newElevenLabsSpeechClient(profile voiceProfile) (elevenLabsSpeechClient, error) {
	endpoint, err := elevenLabsSpeechEndpoint(profile.Endpoint)
	if err != nil {
		return nil, err
	}
	if endpoint == elevenLabsSpeechDefault {
		return elevenlabs.NewClient(profile.APIKey)
	}
	if profile.APIKey == "" {
		return nil, elevenlabs.ErrKey
	}
	return &elevenLabsSpeechProxy{endpoint: endpoint, key: profile.APIKey, http: &http.Client{
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// The pinned FedLite client handles the official endpoint. This adapter
// supports the same speech API on a custom origin without affecting dictation.
type elevenLabsSpeechProxy struct {
	endpoint, key string
	http          *http.Client
}

func (p *elevenLabsSpeechProxy) request(ctx context.Context, method, path string, body []byte, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.endpoint+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", p.key)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := p.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return nil, elevenlabs.HTTPError(response.StatusCode)
	}
	result, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if int64(len(result)) > limit {
		return nil, elevenlabs.ErrResponse
	}
	return result, err
}

func (p *elevenLabsSpeechProxy) ResolveVoice(ctx context.Context, id, pronouns string) (string, error) {
	if id != "" {
		if !elevenlabs.ValidVoiceID(id) {
			return "", elevenlabs.ErrVoice
		}
		return id, nil
	}
	data, err := p.request(ctx, http.MethodGet, "/v2/voices?voice_type=default&page_size=100", nil, 2<<20)
	if err != nil {
		return "", err
	}
	var catalog struct {
		Voices []struct {
			ID     string            `json:"voice_id"`
			Labels map[string]string `json:"labels"`
		}
	}
	if json.Unmarshal(data, &catalog) != nil {
		return "", elevenlabs.ErrResponse
	}
	gender := ""
	switch strings.ToLower(strings.TrimSpace(pronouns)) {
	case "she/her", "she", "female":
		gender = "female"
	case "he/him", "he", "male":
		gender = "male"
	}
	for _, voice := range catalog.Voices {
		if !elevenlabs.ValidVoiceID(voice.ID) {
			continue
		}
		if id == "" {
			id = voice.ID
		}
		if gender != "" && strings.EqualFold(gender, voice.Labels["gender"]) {
			return voice.ID, nil
		}
	}
	if id == "" {
		return "", elevenlabs.ErrVoice
	}
	return id, nil
}

func (p *elevenLabsSpeechProxy) Synthesize(ctx context.Context, text, id, model string, speed float64) ([]byte, error) {
	if !elevenlabs.ValidVoiceID(id) {
		return nil, elevenlabs.ErrVoice
	}
	if model == "" {
		model = elevenlabs.DefaultSpeechModel
	}
	payload, err := json.Marshal(map[string]any{"text": text, "model_id": model, "voice_settings": map[string]float64{"speed": speed}})
	if err != nil {
		return nil, err
	}
	audio, err := p.request(ctx, http.MethodPost, "/v1/text-to-speech/"+id+"?output_format=mp3_44100_128", payload, elevenlabs.MP3Limit)
	if err != nil {
		return nil, err
	}
	if len(audio) < 3 || !(bytes.HasPrefix(audio, []byte("ID3")) || audio[0] == 0xff && audio[1]&0xe0 == 0xe0) {
		return nil, elevenlabs.ErrResponse
	}
	return audio, nil
}
