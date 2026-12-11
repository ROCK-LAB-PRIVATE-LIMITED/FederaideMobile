package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/elevenlabs"
	"github.com/rock-lab/fedlite/internal/fedvoice"
	"github.com/rock-lab/fedlite/internal/llm"
)

const voiceRecordingLimit = 2 << 20

type voiceProfile struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint,omitempty"`
	Model    string `json:"model,omitempty"`
	Voice    string `json:"voice,omitempty"`
	Auto     bool   `json:"auto,omitempty"`
	Affect   bool   `json:"affect,omitempty"`
	APIKey   string `json:"api_key,omitempty"`
	CAPath   string `json:"ca_path,omitempty"`
	Language string `json:"language,omitempty"`
	caPEM    []byte
}

type voiceSettings struct {
	Speech        map[string]voiceProfile `json:"speech"`
	Dictation     voiceProfile            `json:"dictation"`
	ElevenLabsKey string                  `json:"elevenlabs_speech_key,omitempty"`
	FedVoiceKeys  map[string]string       `json:"fedvoice_keys,omitempty"`
}

func publicVoiceProfile(p voiceProfile) event {
	return event{"provider": p.Provider, "endpoint": p.Endpoint, "model": p.Model, "voice": p.Voice, "ca_path": p.CAPath, "language": p.Language,
		"auto": p.Auto, "affect": p.Affect, "has_key": p.APIKey != ""}
}

func (s voiceSettings) withTeamKey(p voiceProfile) voiceProfile {
	switch p.Provider {
	case elevenlabs.Provider:
		p.APIKey = s.ElevenLabsKey
	case "fedvoice":
		p.APIKey = s.FedVoiceKeys[p.Endpoint]
	default:
		return voiceProfile{}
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
	if p.Provider == "fedvoice" {
		if s.FedVoiceKeys == nil {
			s.FedVoiceKeys = make(map[string]string)
		}
		if clearKey {
			delete(s.FedVoiceKeys, p.Endpoint)
		} else if p.APIKey != "" {
			s.FedVoiceKeys[p.Endpoint] = p.APIKey
		}
		p.APIKey = ""
	}
	if p.Provider == elevenlabs.Provider {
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

func normalizeVoiceProfile(p voiceProfile, dictation bool) (voiceProfile, bool) {
	p.Endpoint = strings.TrimSpace(p.Endpoint)
	p.Model = strings.TrimSpace(p.Model)
	p.Voice = strings.TrimSpace(p.Voice)
	p.APIKey = strings.TrimSpace(p.APIKey)
	p.CAPath = strings.TrimSpace(p.CAPath)
	p.Language = strings.ToLower(strings.TrimSpace(p.Language))
	if len(p.Endpoint) > 2048 || len(p.Model) > 200 || len(p.Voice) > 200 || len(p.APIKey) > 256 ||
		strings.ContainsAny(p.APIKey, " \r\n\t") {
		return p, false
	}
	switch p.Provider {
	case "", "off":
		return voiceProfile{}, true
	case elevenlabs.Provider:
		p.Endpoint = ""
		p.CAPath = ""
		p.Language = ""
		if dictation && (p.Model == "" || p.Model == "scribe_v1") {
			p.Model = elevenlabs.DefaultSTTModel
		} else if !dictation && p.Model == "" {
			p.Model = elevenlabs.DefaultSpeechModel
		}
		if p.Voice != "" && !elevenlabs.ValidVoiceID(p.Voice) {
			return p, false
		}
	case "fedvoice":
		if p.Endpoint == "" {
			p.Endpoint = fedvoice.DefaultServer
		}
		var err error
		p.Endpoint, err = fedvoice.ServerAddress(p.Endpoint)
		if err != nil {
			return p, false
		}
		if p.CAPath != "" && (!strings.HasPrefix(p.Endpoint, "https://") || !filepath.IsLocal(p.CAPath) || len(p.CAPath) > 2048) {
			return p, false
		}
		if p.Language == "auto" {
			p.Language = ""
		}
		if p.Language != "" && !validFedVoiceLanguage(p.Language, dictation) {
			return p, false
		}
		if dictation && p.Model == "" {
			p.Model = "small"
		}
	default:
		return p, false
	}
	return p, true
}

func validFedVoiceLanguage(language string, dictation bool) bool {
	if dictation {
		if len(language) < 2 || len(language) > 3 {
			return false
		}
		return !strings.ContainsFunc(language, func(r rune) bool { return r < 'a' || r > 'z' })
	}
	return slices.Contains([]string{"en", "zh", "de", "it", "pt", "es", "ja", "ko", "fr", "ru"}, language)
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
	case "voice_preview", "voice_draft", "voice_draft_replay", "voice_draft_accept", "voice_draft_discard":
		return b.voiceDesign(req, settings, team, sessionID)
	case "voice_get":
		speech := make(map[string]event)
		var agents []string
		for _, agent := range engine.Agents.AllAgents() {
			agents = append(agents, agent.Name)
			speech[agent.Name] = settings.publicSpeechProfile(agent.Name)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agents": agents, "active_agent": engine.ActiveAgent().Name,
			"speech": speech, "elevenlabs_shared_key": settings.ElevenLabsKey != "", "fedvoice_default": fedvoice.DefaultServer,
			"dictation": publicVoiceProfile(settings.withTeamKey(settings.Dictation))}
	case "voice_save":
		if req.Path != team {
			return failure("voice_invalid", nil)
		}
		var p voiceProfile
		if err := json.Unmarshal(req.Settings, &p); err != nil {
			return failure("voice_invalid", nil)
		}
		dictation := req.Operation == "dictation"
		if _, ok := engine.Agents.GetAgent(req.Name); !dictation && (!ok || req.Operation != "speech") {
			return failure("voice_invalid", nil)
		}
		p, ok := normalizeVoiceProfile(p, dictation)
		if !ok {
			return failure("voice_invalid", nil)
		}
		if err := p.loadCA(engine.Paths.WorkspaceDir()); err != nil {
			return failure("voice_cert_invalid", nil)
		}
		public := settings.saveProfile(req.Name, dictation, p, req.Purge)
		raw, err := json.Marshal(settings)
		defer clear(raw)
		if err != nil || engine.Keystore.SetSecret(key, raw) != nil {
			return failure("voice_failed", nil)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agent": req.Name, "profile": public, "elevenlabs_shared_key": settings.ElevenLabsKey != ""}
	}
	if req.Action != "voice_models" && req.SessionID != sessionID {
		return failure("voice_context_changed", nil)
	}
	profile := settings.withTeamKey(settings.Dictation)
	var agent config.AgentConfig
	var text string
	var snapshot *affect.AffectSnapshot
	if req.Action == "voice_speak" || req.Action == "voice_models" && req.Operation == "speech" {
		profile = settings.speechProfile(req.Name)
		var ok bool
		agent, ok = engine.Agents.GetAgent(req.Name)
		if !ok {
			return failure("voice_invalid", nil)
		}
	}
	if req.Action == "voice_speak" {
		text = fedvoice.SpokenText(req.Text)
		if profile.Provider == "" || text == "" || req.Operation == "auto" && !profile.Auto {
			return event{"ok": true, "ignored": true}
		}
		if req.Operation == "auto" {
			snapshot = b.hooks.takeVoiceSnapshot(agent.Name, text)
		}
		if !profile.Affect {
			snapshot = nil
		} else if snapshot == nil {
			snapshot = affect.GetAffectSnapshot(engine.Paths, agent, "", engine.Sessions.IsNoMemory(), sessionID, "User", engine.Agents.AllAgents())
		}
	}
	if req.Action == "voice_models" && len(req.Settings) != 0 {
		var ok bool
		profile, ok = settings.fedVoiceForm(req, req.Operation == "dictation")
		if !ok {
			return failure("voice_invalid", nil)
		}
	}
	if profile.APIKey == "" {
		return failure("voice_unconfigured", nil)
	}
	if err := profile.loadCA(engine.Paths.WorkspaceDir()); err != nil {
		return failure("voice_cert_invalid", nil)
	}
	if b.voiceJobs == nil {
		b.voiceJobs = make(chan struct{}, 4)
	}
	select {
	case b.voiceJobs <- struct{}{}:
	default:
		return failure("voice_busy", nil)
	}
	timeout := 6 * time.Minute
	if req.Action == "voice_models" {
		timeout = 4 * time.Second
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
		switch req.Action {
		case "voice_speak":
			if profile.Provider == "fedvoice" {
				result = speakFedVoice(ctx, profile, agent, text, snapshot, engine.LLMClient, engine.Pacer, team, sessionID)
			} else {
				result = speakElevenLabs(ctx, profile, agent, text, snapshot, team, sessionID)
			}
		case "voice_models":
			result = fedVoiceCatalog(ctx, profile)
		default:
			result = transcribeVoice(ctx, profile, req.SourcePath)
		}
		result["type"], result["action"], result["id"], result["session_id"], result["team"] =
			"response", req.Action, req.ID, sessionID, team
		b.hooks.emit(result)
	}()
	return event{"ok": true, "pending": true}
}

func voiceFailure(err error) event {
	var status elevenlabs.HTTPError
	switch {
	case errors.Is(err, elevenlabs.ErrKey), errors.Is(err, elevenlabs.ErrVoice):
		return failure("voice_unconfigured", nil)
	case errors.As(err, &status):
		switch int(status) {
		case http.StatusUnauthorized, http.StatusForbidden:
			return failure("voice_credentials", nil)
		case http.StatusPaymentRequired, http.StatusTooManyRequests:
			return failure("voice_quota", nil)
		}
	}
	return failure("voice_provider_error", nil)
}

func fedVoiceClient(profile voiceProfile) (*fedvoice.Client, error) {
	if profile.Provider != "fedvoice" {
		return nil, errors.New("FedVoice profile required")
	}
	return fedvoice.NewClientWithCA(profile.Endpoint, profile.caPEM, profile.APIKey)
}

func fedVoiceCatalog(ctx context.Context, profile voiceProfile) event {
	client, err := fedVoiceClient(profile)
	if err != nil {
		return voiceFailure(err)
	}
	defer client.Close()
	caps, err := client.Capabilities(ctx)
	if err != nil {
		return voiceFailure(err)
	}
	var models []fedvoice.TranscriptionModel
	for _, model := range caps.Transcription {
		if model.Available {
			models = append(models, model)
		}
	}
	return event{"ok": true, "voices": caps.Voices, "models": models, "speech": caps.Speech}
}

func speakFedVoice(ctx context.Context, p voiceProfile, agent config.AgentConfig, text string, snapshot *affect.AffectSnapshot,
	modelClient *llm.Client, pacer *llm.Pacer, team, session string) event {
	client, err := fedVoiceClient(p)
	if err != nil {
		return voiceFailure(err)
	}
	defer client.Close()
	capabilities, err := client.Capabilities(ctx)
	if err != nil {
		return voiceFailure(err)
	}
	id := p.Voice
	if id == "" {
		id = "shared/" + agent.Name
	}
	cache, _ := json.Marshal([]any{p.Endpoint, id, text, capabilities.Speech.Model, p.Language, snapshot})
	return cachedSpeech(ctx, team, session, agent.Name, string(cache), func() event {
		direction := ""
		if p.Affect && capabilities.Speech.Directions && capabilities.Speech.Model == "voxcpm2" {
			direction = fedvoice.Vocalisation(ctx, modelClient, pacer, agent, text, snapshot)
		}
		return writeVoiceClips(text, 650, ".wav", func(chunk string) ([]byte, error) {
			audio, err := client.Synthesize(ctx, fedvoice.Speech{Voice: id, Input: chunk, Lang: p.Language, Instructions: direction})
			if errors.Is(err, fedvoice.ErrGuidanceUnavailable) {
				direction = ""
				return client.Synthesize(ctx, fedvoice.Speech{Voice: id, Input: chunk, Lang: p.Language})
			}
			return audio, err
		})
	})
}

func speakElevenLabs(ctx context.Context, p voiceProfile, agent config.AgentConfig, text string, snapshot *affect.AffectSnapshot, team, session string) event {
	speed := 1.0
	if snapshot != nil {
		speed = elevenlabs.MoodSpeed(snapshot.Label)
	}
	cache, _ := json.Marshal([]any{elevenlabs.Provider, p.Voice, p.Model, speed, text})
	return cachedSpeech(ctx, team, session, agent.Name, string(cache), func() event {
		client, err := elevenlabs.NewClient(p.APIKey)
		if err != nil {
			return voiceFailure(err)
		}
		id, err := client.ResolveVoice(ctx, p.Voice, agent.Pronouns)
		if err != nil {
			return voiceFailure(err)
		}
		return writeVoiceClips(text, 2000, ".mp3", func(chunk string) ([]byte, error) {
			return client.Synthesize(ctx, chunk, id, p.Model, speed)
		})
	})
}

func writeVoiceClips(text string, limit int, suffix string, generate func(string) ([]byte, error)) event {
	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		return failure("voice_failed", nil)
	}
	var paths []string
	result := event{"ok": true}
	for _, chunk := range fedvoice.SpeechChunks(text, limit) {
		audio, err := generate(chunk)
		if err != nil {
			result = voiceFailure(err)
			break
		}
		file, err := os.CreateTemp(cache, "fedlite-voice-play-*"+suffix)
		if err != nil {
			result = failure("voice_failed", nil)
			break
		}
		_, err = file.Write(audio)
		if errors.Join(err, file.Close()) != nil {
			_ = os.Remove(file.Name())
			result = failure("voice_failed", nil)
			break
		}
		paths = append(paths, file.Name())
	}
	result["audio_paths"] = paths
	return result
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
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 44 || info.Size() > voiceRecordingLimit {
		return failure("voice_recording", nil)
	}
	defer root.Remove(name)
	file, err := root.Open(name)
	if err != nil {
		return failure("voice_recording", nil)
	}
	defer file.Close()
	wav, err := io.ReadAll(io.LimitReader(file, voiceRecordingLimit+1))
	if err != nil || len(wav) > voiceRecordingLimit || len(wav) <= 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return failure("voice_recording", nil)
	}
	var text string
	if p.Provider == elevenlabs.Provider {
		client, connectErr := elevenlabs.NewClient(p.APIKey)
		if connectErr != nil {
			return voiceFailure(connectErr)
		}
		text, err = client.Transcribe(ctx, wav, p.Model)
	} else {
		client, connectErr := fedVoiceClient(p)
		if connectErr != nil {
			return voiceFailure(connectErr)
		}
		defer client.Close()
		text, err = client.TranscribeWAVLanguage(ctx, p.Model, p.Language, wav)
	}
	if err != nil {
		return voiceFailure(err)
	}
	return event{"ok": true, "transcript": text}
}
