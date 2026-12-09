package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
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
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
)

const qwenGGMLModel = "qwen3-tts-voicedesign"

const elevenSpeechModel = "eleven_v4_turbo"

const elevenVoiceURL = "https://api.elevenlabs.io"
const voiceRecordingLimit = 2 << 20
const voicePlaybackLimit = 12 << 20

type voiceProfile struct {
	Provider      string `json:"provider"`
	Endpoint      string `json:"endpoint,omitempty"`
	Model         string `json:"model,omitempty"`
	Voice         string `json:"voice,omitempty"`
	Auto          bool   `json:"auto,omitempty"`
	Affect        bool   `json:"affect,omitempty"`
	APIKey        string `json:"api_key,omitempty"`
	Description   string `json:"description,omitempty"`
	Delivery      string `json:"delivery,omitempty"`
	Reference     string `json:"reference,omitempty"`
	ReferenceText string `json:"reference_text,omitempty"`
}

type voiceSettings struct {
	Speech        map[string]voiceProfile `json:"speech"`
	Dictation     voiceProfile            `json:"dictation"`
	ElevenLabsKey string                  `json:"elevenlabs_speech_key,omitempty"`
}

func publicVoiceProfile(p voiceProfile) event {
	return event{"provider": p.Provider, "endpoint": p.Endpoint, "model": p.Model, "voice": p.Voice,
		"auto": p.Auto, "affect": p.Affect, "has_key": p.APIKey != "",
		"description": p.Description, "delivery": p.Delivery, "reference": p.Reference, "reference_text": p.ReferenceText}
}

func (s voiceSettings) withTeamKey(p voiceProfile) voiceProfile {
	if p.Provider == "elevenlabs" {
		p.APIKey = s.ElevenLabsKey
	}
	return p
}

func (s voiceSettings) speechProfile(agent string) voiceProfile {
	return s.withTeamKey(s.Speech[agent])
}

func (s voiceSettings) publicSpeechProfile(agent string) event {
	return publicVoiceProfile(s.speechProfile(agent))
}

func (s *voiceSettings) migrateElevenLabsKeys() {
	// Prefer the existing team key, then the saved dictation key, then the
	// first saved agent key in a stable order for older settings.
	if s.Dictation.Provider == "elevenlabs" {
		if s.ElevenLabsKey == "" {
			s.ElevenLabsKey = s.Dictation.APIKey
		}
		s.Dictation.APIKey = ""
	}
	names := make([]string, 0, len(s.Speech))
	for name := range s.Speech {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := s.Speech[name]
		if p.Provider == "elevenlabs" {
			if s.ElevenLabsKey == "" {
				s.ElevenLabsKey = p.APIKey
			}
			p.APIKey = ""
			s.Speech[name] = p
		}
	}
}

func (s *voiceSettings) saveProfile(agent string, dictation bool, p voiceProfile, clearKey bool) event {
	if p.Provider == "elevenlabs" {
		if clearKey {
			s.ElevenLabsKey = ""
		} else if p.APIKey != "" {
			s.ElevenLabsKey = p.APIKey
		}
		p.APIKey = ""
	}
	if dictation {
		s.Dictation = p
	} else {
		s.Speech[agent] = p
	}
	return publicVoiceProfile(s.withTeamKey(p))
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
	if err == nil {
		settings.migrateElevenLabsKeys()
	}
	return settings, err
}

func normalizeVoiceProfile(profile voiceProfile, previous voiceProfile, clearKey, dictation bool) (voiceProfile, bool) {
	profile.Model = strings.TrimSpace(profile.Model)
	profile.Voice = strings.TrimSpace(profile.Voice)
	profile.Endpoint = strings.TrimRight(strings.TrimSpace(profile.Endpoint), "/")
	profile.APIKey = strings.TrimSpace(profile.APIKey)
	profile.Description = strings.TrimSpace(profile.Description)
	profile.Delivery = strings.TrimSpace(profile.Delivery)
	profile.Reference = strings.TrimSpace(profile.Reference)
	profile.ReferenceText = strings.TrimSpace(profile.ReferenceText)
	if len(profile.Description) > 1500 || len(profile.Delivery) > 900 || len(profile.ReferenceText) > 1500 || len(profile.Reference) > 1024 {
		return profile, false
	}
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
			profile.Model = elevenSpeechModel
			if dictation {
				profile.Model = "scribe_v2"
			}
		}
	case "whisper":
		if !dictation {
			return profile, false
		}
		if profile.Model == "" {
			profile.Model = defaultWhisperModel
		}
		_, ok := lookupWhisperModel(profile.Model)
		return voiceProfile{Provider: profile.Provider, Model: profile.Model}, ok
	case "compatible", "llama", "qwen", "qwen_ggml":
		if profile.Provider != "compatible" && dictation {
			return profile, false
		}
		if profile.Provider == "llama" {
			if profile.Model == "" {
				profile.Model = "tts"
			}
			if profile.Reference != "" && (!filepath.IsLocal(profile.Reference) || !isVoiceReference(profile.Reference)) {
				return profile, false
			}
			profile.Voice = ""
		}
		if profile.Provider == "qwen_ggml" {
			if profile.Model == "" {
				profile.Model = qwenGGMLModel
			}
			profile.Voice, profile.Reference, profile.ReferenceText = "", "", ""
		}
		if profile.Provider == "qwen" && profile.Model == "" {
			profile.Model = "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign"
			if profile.Voice != "" {
				profile.Model = "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice"
			}
		}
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
	if req.Action == "voice_transcribe_cancel" {
		if req.CallID != "" && req.CallID == b.voiceTranscriptionID && b.voiceTranscriptionCancel != nil {
			b.voiceTranscriptionCancel()
			b.voiceTranscriptionCancel = nil
			b.voiceTranscriptionID = ""
		}
		return event{"ok": true}
	}
	engine := b.engine
	team := engine.Paths.TeamDir()
	sessionID := engine.Sessions.CurrentSessionID()
	key := fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(team)))
	settings, err := readVoiceSettings(engine.Keystore, key)
	if err != nil {
		return failure("voice_failed", nil)
	}
	switch req.Action {
	case "voice_whisper_download":
		return b.startWhisperDownload(req)
	case "voice_get":
		speech := make(map[string]event)
		var agents []string
		for _, agent := range engine.Agents.AllAgents() {
			agents = append(agents, agent.Name)
			speech[agent.Name] = settings.publicSpeechProfile(agent.Name)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agents": agents, "active_agent": engine.ActiveAgent().Name,
			"speech": speech, "whisper_models": publicWhisperModels(), "elevenlabs_shared_key": settings.ElevenLabsKey != "", "dictation": publicVoiceProfile(settings.withTeamKey(settings.Dictation))}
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
		public := settings.saveProfile(req.Name, dictation, p, req.Purge)
		raw, err := json.Marshal(settings)
		defer clear(raw)
		if err != nil || engine.Keystore.SetSecret(key, raw) != nil {
			return failure("voice_failed", nil)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agent": req.Name, "profile": public, "elevenlabs_shared_key": settings.ElevenLabsKey != ""}
	}
	if req.SessionID != sessionID {
		return failure("voice_context_changed", nil)
	}
	p := settings.withTeamKey(settings.Dictation)
	var text, gender, moodLabel string
	workspace := engine.Paths.WorkspaceDir()
	speed := 1.0
	if req.Action == "voice_speak" {
		p = settings.speechProfile(req.Name)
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
				moodLabel = mood.MoodLabel
				speed = voiceSpeed(moodLabel)
			}
		}
	}
	if p.Provider == "" || (req.Action != "voice_speak" && p.Provider == "elevenlabs" && p.APIKey == "") {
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
	timeout := 80 * time.Second
	if p.Provider == "whisper" || p.Provider == "llama" || p.instructionSpeech() {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(b.ctx, timeout)
	if req.Action == "voice_transcribe" {
		if b.voiceTranscriptionCancel != nil {
			b.voiceTranscriptionCancel()
		}
		b.voiceTranscriptionID, b.voiceTranscriptionCancel = req.ID, cancel
	}
	go func() {
		defer func() { <-b.voiceJobs }()
		defer cancel()
		var result event
		if req.Action == "voice_speak" {
			result = cachedSpeech(ctx, team, sessionID, req.Name, p.cacheInput(text), func() event {
				if p.Provider == "elevenlabs" && p.APIKey == "" {
					return failure("voice_unconfigured", nil)
				}
				style := speechStyle{gender: gender, mood: moodLabel, speed: speed}
				if p.Provider == "qwen_ggml" {
					style.seed = qwenSpeakerSeed(team, req.Name)
				}
				if p.Provider == "llama" && p.Reference != "" {
					ref, err := readVoiceReference(workspace, p.Reference)
					if err != nil {
						return failure("voice_reference_invalid", nil)
					}
					style.reference = ref
				}
				return synthesizeReply(ctx, p, text, style)
			})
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
var speechRichTags = regexp.MustCompile(`\[/?(?:bold|dim|italic|underline|#[a-fA-F0-9]{6})(?:\s+[a-zA-Z0-9#_]+)?\]|\[/\]`)
var speechImage = regexp.MustCompile(`\[(?:ImageBase64|Attached Image):[^\]]+(?:\]|$)`)
var speechMarkdownLink = regexp.MustCompile(`!?\[([^\]\n]*)\]\([^\)\n]+\)`)

func cleanSpeechText(text string) string {
	text = affect.StripAffectTags(text)
	text = speechCodeBlock.ReplaceAllString(text, " ")
	text = speechRichTags.ReplaceAllString(text, "")
	text = speechImage.ReplaceAllString(text, " ")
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
	if p.instructionSpeech() && strings.EqualFold(resp.Header.Get("Server"), "llama.cpp") {
		return nil, "", "voice_qwen_llama_unsupported"
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if p.Provider == "qwen_ggml" && resp.StatusCode == http.StatusBadRequest {
			var result struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&result)
			message := result.Error.Message
			if message == "--instruct is not supported for base models" || message == "custom_voice models require --speaker" {
				return nil, "", "voice_qwen_wrong_checkpoint"
			}
		}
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

type speechStyle struct {
	gender, mood, reference string
	speed                   float64
	seed                    uint32
}

func (p voiceProfile) instructionSpeech() bool {
	return p.Provider == "qwen" || p.Provider == "qwen_ggml"
}

func (p voiceProfile) cacheInput(text string) string {
	if !p.instructionSpeech() {
		return text
	}
	// Reuse the original performance as moods change, but regenerate when
	// the user changes the speech profile or switches from base to VoiceDesign.
	scope, _ := json.Marshal([]any{p.Provider, p.Endpoint, p.Model, p.Voice, p.Description, p.Delivery, p.Affect, text})
	return string(scope)
}

func qwenSpeakerSeed(team, agent string) uint32 {
	identity, _ := json.Marshal([]string{team, agent})
	digest := sha256.Sum256(identity)
	return binary.BigEndian.Uint32(digest[:4]) & 0x7fffffff
}

func qwenSpeechInstruction(p voiceProfile, style speechStyle) string {
	var parts []string
	if p.Description != "" {
		parts = append(parts, p.Description)
	} else if p.Voice == "" {
		if style.gender != "" {
			parts = append(parts, "A natural conversational "+style.gender+" voice.")
		} else {
			parts = append(parts, "A natural conversational voice.")
		}
	}
	if p.Delivery != "" {
		parts = append(parts, "Delivery: "+p.Delivery)
	}
	if p.Affect && style.mood != "" {
		parts = append(parts, "Current emotional tone: "+style.mood+".")
	}
	return strings.Join(parts, "\n")
}

func isVoiceReference(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".mp3":
		return true
	default:
		return false
	}
}

func readVoiceReference(workspace, path string) (string, error) {
	const limit = 2 << 20
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit || info.Size() == 0 {
		return "", errors.New("invalid voice reference")
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) == 0 || len(raw) > limit {
		return "", errors.New("invalid voice reference")
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

func synthesizeReply(ctx context.Context, p voiceProfile, text string, style speechStyle) event {
	if p.Provider == "elevenlabs" && p.Voice == "" {
		id, code := elevenVoiceID(ctx, p, style.gender)
		if code != "" {
			return failure(code, nil)
		}
		p.Voice = id
	}
	var audio []string
	remaining := []rune(text)
	chunk := 4000
	if p.Provider == "llama" || p.instructionSpeech() {
		chunk = 600
	}
	for len(remaining) > 0 {
		end := min(chunk, len(remaining))
		if end < len(remaining) {
			for at := end - 1; at >= chunk*3/4; at-- {
				if remaining[at] == ' ' {
					end = at + 1
					break
				}
			}
		}
		result := synthesizeVoice(ctx, p, strings.TrimSpace(string(remaining[:end])), style)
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

func synthesizeVoice(ctx context.Context, p voiceProfile, text string, style speechStyle) event {
	endpoint := compatibleVoiceURL(p.Endpoint, "/audio/speech")
	body := event{"model": p.Model, "input": text, "response_format": "wav"}
	if p.Voice != "" {
		body["voice"] = p.Voice
	}
	switch p.Provider {
	case "llama":
		if style.reference != "" {
			body["speaker_ref_b64"] = style.reference
			if p.ReferenceText != "" {
				body["speaker_ref_text"] = p.ReferenceText
			}
		}
	case "qwen_ggml":
		delete(body, "voice")
		body["instructions"] = qwenSpeechInstruction(p, style)
		body["seed"] = style.seed
	case "qwen":
		if p.Voice == "" {
			body["task_type"] = "VoiceDesign"
		} else {
			body["task_type"] = "CustomVoice"
		}
		if instruction := qwenSpeechInstruction(p, style); instruction != "" {
			body["instructions"] = instruction
		}
	default:
		if style.speed != 1 {
			body["speed"] = style.speed
		}
	}
	if p.Provider == "elevenlabs" {
		id, code := elevenVoiceID(ctx, p, style.gender)
		if code != "" {
			return failure(code, nil)
		}
		if !elevenVoiceIDPattern.MatchString(id) {
			return failure("voice_invalid", nil)
		}
		endpoint = elevenVoiceURL + "/v1/text-to-speech/" + id + "?output_format=mp3_44100_128"
		body = event{"model_id": p.Model, "text": text, "voice_settings": event{"speed": style.speed}}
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
	if p.Provider == "whisper" {
		return transcribeWithWhisper(ctx, p.Model, recording)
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
