package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
)

const elevenVoiceURL = "https://api.elevenlabs.io"
const voiceRecordingLimit = 2 << 20
const voicePlaybackLimit = 12 << 20

type voiceProfile struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint,omitempty"`
	Model    string `json:"model,omitempty"`
	Voice    string `json:"voice,omitempty"`
	Auto     bool   `json:"auto,omitempty"`
	Affect   bool   `json:"affect,omitempty"`
	APIKey   string `json:"api_key,omitempty"`
}

type voiceSettings struct {
	Speech    map[string]voiceProfile `json:"speech"`
	Dictation voiceProfile            `json:"dictation"`
	Live      liveVoiceProfile        `json:"live"`
}

func voiceSettingsKey(team string) string {
	return fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(team)))
}

func publicVoiceProfile(p voiceProfile) event {
	return event{"provider": p.Provider, "endpoint": p.Endpoint, "model": p.Model, "voice": p.Voice,
		"auto": p.Auto, "affect": p.Affect, "has_key": p.APIKey != ""}
}

func readVoiceSettings(keys *config.Keystore, key string) (voiceSettings, error) {
	settings := voiceSettings{Speech: make(map[string]voiceProfile)}
	raw, err := keys.GetSecret(key)
	defer clear(raw)
	if errors.Is(err, config.ErrSecretNotFound) {
		return settings, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &settings)
	}
	if settings.Speech == nil {
		settings.Speech = make(map[string]voiceProfile)
	}
	return settings, err
}

func normalizeVoiceProfile(profile voiceProfile, previous voiceProfile, clearKey, dictation bool) (voiceProfile, bool) {
	profile.Model = strings.TrimSpace(profile.Model)
	profile.Voice = strings.TrimSpace(profile.Voice)
	profile.Endpoint = strings.TrimRight(strings.TrimSpace(profile.Endpoint), "/")
	profile.APIKey = strings.TrimSpace(profile.APIKey)
	if len(profile.Model) > 200 || len(profile.Voice) > 200 || len(profile.Endpoint) > 2048 ||
		len(profile.APIKey) > 2048 || strings.ContainsAny(profile.APIKey, "\r\n") {
		return profile, false
	}
	switch profile.Provider {
	case "", "off":
		return voiceProfile{}, true
	case "elevenlabs":
		profile.Endpoint = ""
		if profile.Model == "" {
			profile.Model = "eleven_flash_v2_5"
			if dictation {
				profile.Model = "scribe_v2"
			}
		}
	case "compatible":
		u, err := url.Parse(profile.Endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" ||
			profile.Model == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return profile, false
		}
		if u.Scheme == "http" && profile.APIKey != "" {
			return profile, false
		}
	default:
		return profile, false
	}
	if clearKey {
		profile.APIKey = ""
	} else if profile.APIKey == "" && profile.Provider == previous.Provider && profile.Endpoint == previous.Endpoint {
		profile.APIKey = previous.APIKey
	}
	return profile, true
}

func (b *bridge) voice(req request) event {
	engine := b.engine
	team := engine.Paths.TeamDir()
	sessionID := engine.Sessions.CurrentSessionID()
	key := voiceSettingsKey(team)
	settings, err := readVoiceSettings(engine.Keystore, key)
	if err != nil {
		return failure("voice_failed", nil)
	}
	switch req.Action {
	case "voice_get":
		speech := make(map[string]event)
		var agents []string
		for _, agent := range engine.Agents.AllAgents() {
			agents = append(agents, agent.Name)
			speech[agent.Name] = publicVoiceProfile(settings.Speech[agent.Name])
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agents": agents, "active_agent": engine.ActiveAgent().Name,
			"speech": speech, "dictation": publicVoiceProfile(settings.Dictation)}
	case "voice_save":
		if req.Path != team {
			return failure("voice_invalid", nil)
		}
		var p voiceProfile
		if err := json.Unmarshal(req.Settings, &p); err != nil {
			return failure("voice_invalid", nil)
		}
		dictation := req.Operation == "dictation"
		previous := settings.Speech[req.Name]
		if dictation {
			previous = settings.Dictation
		} else if _, ok := engine.Agents.GetAgent(req.Name); !ok || req.Operation != "speech" {
			return failure("voice_invalid", nil)
		}
		p, ok := normalizeVoiceProfile(p, previous, req.Purge, dictation)
		if !ok {
			return failure("voice_invalid", nil)
		}
		if dictation {
			settings.Dictation = p
		} else {
			settings.Speech[req.Name] = p
		}
		raw, err := json.Marshal(settings)
		defer clear(raw)
		if err != nil || engine.Keystore.SetSecret(key, raw) != nil {
			return failure("voice_failed", nil)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agent": req.Name, "profile": publicVoiceProfile(p)}
	}
	if req.SessionID != sessionID {
		return failure("voice_context_changed", nil)
	}
	p := settings.Dictation
	var text, gender string
	speed := 1.0
	if req.Action == "voice_speak" {
		p = settings.Speech[req.Name]
		if p.Provider == "" || (req.Operation == "auto" && !p.Auto) {
			return event{"ok": true, "ignored": true}
		}
		agent, ok := engine.Agents.GetAgent(req.Name)
		if !ok {
			return failure("voice_invalid", nil)
		}
		gender = voiceGender(agent.Pronouns)
		text = cleanSpeechText(req.Text)
		if text == "" {
			return event{"ok": true, "ignored": true}
		}
		if p.Affect {
			mood := affect.GetInspectorSummary(engine.Paths, agent, engine.Sessions.IsNoMemory(), sessionID, engine.Agents.AllAgents())
			if mood.Enabled {
				speed = voiceSpeed(mood.MoodLabel)
			}
		}
	}
	if p.Provider == "" || (p.Provider == "elevenlabs" && p.APIKey == "") {
		return failure("voice_unconfigured", nil)
	}
	if b.voiceJobs == nil {
		b.voiceJobs = make(chan struct{}, 4)
	}
	select {
	case b.voiceJobs <- struct{}{}:
	default:
		return failure("voice_busy", nil)
	}
	go func() {
		defer func() { <-b.voiceJobs }()
		ctx, cancel := context.WithTimeout(b.ctx, 80*time.Second)
		defer cancel()
		var result event
		if req.Action == "voice_speak" {
			result = synthesizeReply(ctx, p, text, gender, speed)
		} else {
			result = transcribeVoice(ctx, p, req.SourcePath)
		}
		result["type"], result["action"], result["id"], result["session_id"], result["team"] =
			"response", req.Action, req.ID, sessionID, team
		b.hooks.emit(result)
	}()
	return event{"ok": true, "pending": true}
}

func voiceGender(pronouns string) string {
	switch strings.ToLower(strings.TrimSpace(pronouns)) {
	case "she/her", "she", "female":
		return "female"
	case "he/him", "he", "male":
		return "male"
	default:
		return ""
	}
}

func voiceSpeed(mood string) float64 {
	mood = strings.ToLower(mood)
	for _, word := range []string{"excited", "excitement", "joyful", "enthusiastic", "surprised"} {
		if strings.Contains(mood, word) {
			return 1.08
		}
	}
	for _, word := range []string{"sad", "fatigue", "tired", "relief", "calm"} {
		if strings.Contains(mood, word) {
			return 0.92
		}
	}
	return 1
}

var speechCodeBlock = regexp.MustCompile("(?s)" + "`" + "{3,}.*?" + "`" + "{3,}")
var speechMarkdownLink = regexp.MustCompile(`!?\[([^\]\n]*)\]\([^\)\n]+\)`)

func cleanSpeechText(text string) string {
	text = affect.StripAffectTags(text)
	text = speechCodeBlock.ReplaceAllString(text, " ")
	text = speechMarkdownLink.ReplaceAllString(text, "$1")
	return strings.Join(strings.Fields(text), " ")
}

var voiceHTTPClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func voiceHTTP(ctx context.Context, p voiceProfile, method, endpoint, contentType string, body io.Reader, limit int64) ([]byte, string, string) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, "", "voice_invalid"
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if p.APIKey != "" {
		if p.Provider == "elevenlabs" {
			req.Header.Set("xi-api-key", p.APIKey)
		} else {
			req.Header.Set("Authorization", "Bearer "+p.APIKey)
		}
	}
	resp, err := voiceHTTPClient.Do(req)
	if err != nil {
		return nil, "", "voice_network"
	}
	defer resp.Body.Close()
	if p.Provider == "elevenlabs" && resp.StatusCode >= 400 {
		var reason struct {
			Detail struct {
				Status string `json:"status"`
			} `json:"detail"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&reason)
		if reason.Detail.Status == "quota_exceeded" || reason.Detail.Status == "credit_limit_exceeded" {
			return nil, "", "voice_quota"
		}
	}
	switch resp.StatusCode {
	case 401, 403:
		return nil, "", "voice_credentials"
	case 402, 429:
		return nil, "", "voice_quota"
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "voice_provider_error"
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, "", "voice_failed"
	}
	return data, resp.Header.Get("Content-Type"), ""
}

func compatibleVoiceURL(base, route string) string {
	if strings.HasSuffix(base, route) {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + route
	}
	return base + "/v1" + route
}

func synthesizeReply(ctx context.Context, p voiceProfile, text, gender string, speed float64) event {
	if p.Provider == "elevenlabs" && p.Voice == "" {
		id, code := elevenVoiceID(ctx, p, gender)
		if code != "" {
			return failure(code, nil)
		}
		p.Voice = id
	}
	var audio []string
	remaining := []rune(text)
	for len(remaining) > 0 {
		end := min(4000, len(remaining))
		if end < len(remaining) {
			for at := end - 1; at >= 3000; at-- {
				if remaining[at] == ' ' {
					end = at + 1
					break
				}
			}
		}
		result := synthesizeVoice(ctx, p, strings.TrimSpace(string(remaining[:end])), gender, speed)
		if result["ok"] != true {
			if len(audio) > 0 {
				result["audio_paths"] = audio
			}
			return result
		}
		audio = append(audio, result["audio_path"].(string))
		remaining = remaining[end:]
	}
	return event{"ok": true, "audio_paths": audio}
}

func elevenVoiceID(ctx context.Context, p voiceProfile, gender string) (string, string) {
	if p.Voice != "" {
		return p.Voice, ""
	}
	data, _, code := voiceHTTP(ctx, p, http.MethodGet, elevenVoiceURL+"/v2/voices?voice_type=default&page_size=100", "", nil, 2<<20)
	if code != "" {
		return "", code
	}
	var list struct {
		Voices []struct {
			ID     string            `json:"voice_id"`
			Labels map[string]string `json:"labels"`
		} `json:"voices"`
	}
	if err := json.Unmarshal(data, &list); err != nil || len(list.Voices) == 0 {
		return "", "voice_unconfigured"
	}
	for _, v := range list.Voices {
		if gender != "" && strings.EqualFold(v.Labels["gender"], gender) {
			return v.ID, ""
		}
	}
	return list.Voices[0].ID, ""
}

var elevenVoiceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func synthesizeVoice(ctx context.Context, p voiceProfile, text, gender string, speed float64) event {
	endpoint := compatibleVoiceURL(p.Endpoint, "/audio/speech")
	body := event{"model": p.Model, "input": text, "response_format": "wav"}
	if p.Voice != "" {
		body["voice"] = p.Voice
	}
	if speed != 1 {
		body["speed"] = speed
	}
	if p.Provider == "elevenlabs" {
		id, code := elevenVoiceID(ctx, p, gender)
		if code != "" {
			return failure(code, nil)
		}
		if !elevenVoiceIDPattern.MatchString(id) {
			return failure("voice_invalid", nil)
		}
		endpoint = elevenVoiceURL + "/v1/text-to-speech/" + id + "?output_format=mp3_44100_128"
		body = event{"model_id": p.Model, "text": text, "voice_settings": event{"speed": speed}}
	}
	raw, _ := json.Marshal(body)
	data, mime, code := voiceHTTP(ctx, p, http.MethodPost, endpoint, "application/json", bytes.NewReader(raw), voicePlaybackLimit)
	if code != "" {
		return failure(code, nil)
	}
	suffix := ".wav"
	if strings.HasPrefix(mime, "audio/mpeg") || bytes.HasPrefix(data, []byte("ID3")) {
		suffix = ".mp3"
	} else if len(data) < 12 || !bytes.HasPrefix(data, []byte("RIFF")) || string(data[8:12]) != "WAVE" {
		return failure("voice_provider_error", nil)
	}
	cache := os.Getenv("CACHE_DIR")
	if cache == "" || len(data) == 0 {
		return failure("voice_failed", nil)
	}
	file, err := os.CreateTemp(cache, "fedlite-voice-play-*"+suffix)
	if err != nil {
		return failure("voice_failed", nil)
	}
	_, err = file.Write(data)
	if errors.Join(err, file.Close()) != nil {
		_ = os.Remove(file.Name())
		return failure("voice_failed", nil)
	}
	return event{"ok": true, "audio_path": file.Name()}
}

func transcribeVoice(ctx context.Context, p voiceProfile, recording string) event {
	cache := os.Getenv("CACHE_DIR")
	name := filepath.Base(recording)
	if cache == "" || !strings.HasPrefix(name, "fedlite-voice-record-") || filepath.Ext(name) != ".wav" ||
		filepath.Clean(recording) != filepath.Join(cache, name) {
		return failure("voice_recording", nil)
	}
	root, err := os.OpenRoot(cache)
	if err != nil {
		return failure("voice_recording", nil)
	}
	defer root.Close()
	defer root.Remove(name)
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 44 || info.Size() > voiceRecordingLimit {
		return failure("voice_recording", nil)
	}
	src, err := root.Open(name)
	if err != nil {
		return failure("voice_recording", nil)
	}
	defer src.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	endpoint := compatibleVoiceURL(p.Endpoint, "/audio/transcriptions")
	modelField := "model"
	if p.Provider == "elevenlabs" {
		endpoint = elevenVoiceURL + "/v1/speech-to-text"
		modelField = "model_id"
	}
	if err = form.WriteField(modelField, p.Model); err != nil {
		return failure("voice_recording", nil)
	}
	part, err := form.CreateFormFile("file", "recording.wav")
	if err != nil {
		return failure("voice_recording", nil)
	}
	if _, err = io.Copy(part, io.LimitReader(src, voiceRecordingLimit)); err != nil || form.Close() != nil {
		return failure("voice_recording", nil)
	}
	data, _, code := voiceHTTP(ctx, p, http.MethodPost, endpoint, form.FormDataContentType(), &body, 1<<20)
	if code != "" {
		return failure(code, nil)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return failure("voice_provider_error", nil)
	}
	return event{"ok": true, "transcript": strings.TrimSpace(result.Text)}
}
