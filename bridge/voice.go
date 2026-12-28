package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/affect"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/elevenlabs"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/voxfederaide"
)

const voiceRecordingLimit = 2 << 20

type voiceProfile struct {
	Provider  string `json:"provider"`
	Endpoint  string `json:"endpoint,omitempty"`
	Account   string `json:"account,omitempty"`
	Model     string `json:"model,omitempty"`
	Voice     string `json:"voice,omitempty"`
	Sentences bool   `json:"sentences,omitempty"`
	Auto      bool   `json:"auto,omitempty"`
	Affect    bool   `json:"affect,omitempty"`
	APIKey    string `json:"api_key,omitempty"`
	CAPath    string `json:"ca_path,omitempty"`
	Language  string `json:"language,omitempty"`
	Dedicated bool   `json:"dedicated,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	caPEM     []byte
}

type voiceSettings struct {
	Speech           map[string]voiceProfile            `json:"speech"`
	SpeechRoutes     map[string]map[string]voiceProfile `json:"speech_routes,omitempty"`
	DictationRoutes  map[string]map[string]voiceProfile `json:"dictation_routes,omitempty"`
	Dictation        voiceProfile                       `json:"dictation"`
	AgentDictation   map[string]voiceProfile            `json:"agent_dictation,omitempty"`
	ElevenLabsKey    string                             `json:"elevenlabs_speech_key,omitempty"`
	VoxFederaideKeys map[string]string                  `json:"voxfederaide_keys,omitempty"`
	VoxFederaide     voiceProfile                       `json:"voxfederaide_connection,omitempty"`
}

func publicVoiceProfile(p voiceProfile) event {
	return event{"provider": p.Provider, "endpoint": p.Endpoint, "account": p.Account, "model": p.Model, "voice": p.Voice, "ca_path": p.CAPath, "language": p.Language,
		"auto": p.Auto, "affect": p.Affect, "sentences": p.Sentences, "has_key": p.APIKey != "", "disabled": p.Disabled}
}

func (s voiceSettings) withTeamKey(p voiceProfile) voiceProfile {
	switch p.Provider {
	case elevenlabs.Provider:
		p.APIKey = s.ElevenLabsKey
	case "voxfederaide":
		if s.VoxFederaide.Endpoint != "" {
			p.Endpoint, p.Account, p.CAPath = s.VoxFederaide.Endpoint, s.VoxFederaide.Account, s.VoxFederaide.CAPath
		}
		p.APIKey = s.VoxFederaideKeys[p.Endpoint]
	default:
		return voiceProfile{}
	}
	return p
}

func (s voiceSettings) speechProfile(agent string) voiceProfile {
	profile := s.Speech[agent]
	if profile.Dedicated {
		return profile
	}
	profile = s.withTeamKey(profile)
	if profile.Provider == elevenlabs.Provider {
		profile.Endpoint = elevenLabsSpeechDefault
	}
	return profile
}

func (s voiceSettings) dictationProfile(agent string) voiceProfile {
	profile, saved := s.AgentDictation[agent]
	if !saved {
		profile = s.Dictation
	}
	if profile.Dedicated {
		return profile
	}
	return s.withTeamKey(profile)
}

func (s voiceSettings) speechRoute(agent, provider string) voiceProfile {
	if active := s.speechProfile(agent); active.Provider == provider {
		return active
	}
	return s.SpeechRoutes[agent][provider]
}

func (s voiceSettings) dictationRoute(agent, provider string) voiceProfile {
	if active := s.dictationProfile(agent); active.Provider == provider {
		return active
	}
	if saved := s.DictationRoutes[agent][provider]; saved.Provider != "" {
		if saved.Provider == elevenlabs.Provider {
			saved.APIKey = s.ElevenLabsKey
		}
		return saved
	}
	return voiceProfile{Provider: provider}
}

func (s voiceSettings) publicVoiceRoutes(agent string, dictation bool) map[string]event {
	routes := make(map[string]event)
	for _, provider := range []string{"voxfederaide", elevenlabs.Provider} {
		profile := s.speechRoute(agent, provider)
		if dictation {
			profile = s.dictationRoute(agent, provider)
		}
		if profile.Provider != "" && (!dictation || profile.Model != "" || profile.Endpoint != "") {
			routes[provider] = publicVoiceProfile(profile)
		}
	}
	return routes
}

func rememberVoiceRoute(routes *map[string]map[string]voiceProfile, agent string, p voiceProfile) {
	if p.Provider == "" {
		return
	}
	if *routes == nil {
		*routes = make(map[string]map[string]voiceProfile)
	}
	if (*routes)[agent] == nil {
		(*routes)[agent] = make(map[string]voiceProfile)
	}
	(*routes)[agent][p.Provider] = p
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
		if p.Provider == "elevenlabs" && !p.Dedicated {
			if s.ElevenLabsKey == "" {
				s.ElevenLabsKey = p.APIKey
			}
			p.APIKey = ""
			s.Speech[name] = p
		}
	}
}

func (s *voiceSettings) saveProfile(agent string, dictation bool, p voiceProfile, clearKey bool) event {
	if !dictation {
		previous := s.speechProfile(agent)
		p.Dedicated = true
		if clearKey {
			p.APIKey = ""
		} else if p.APIKey == "" {
			p.APIKey = s.speechKey(agent, p)
		}
		rememberVoiceRoute(&s.SpeechRoutes, agent, previous)
		rememberVoiceRoute(&s.SpeechRoutes, agent, p)
		if previous.Provider == "" || previous.Provider == p.Provider || !p.Disabled {
			if s.Speech == nil {
				s.Speech = make(map[string]voiceProfile)
			}
			s.Speech[agent] = p
		}
		return s.publicSpeechProfile(agent)
	}
	previous := s.dictationProfile(agent)
	if previous.Provider == elevenlabs.Provider {
		previous.APIKey = ""
	}
	rememberVoiceRoute(&s.DictationRoutes, agent, previous)

	if p.Provider == "voxfederaide" {
		s.saveVoxFederaideConnection(p, clearKey)
		p.Dedicated = true
		if clearKey {
			p.APIKey = ""
		}
	}
	if p.Provider == elevenlabs.Provider {
		if clearKey {
			s.ElevenLabsKey = ""
		} else if p.APIKey != "" {
			s.ElevenLabsKey = p.APIKey
		}
		p.APIKey = ""
	}
	if s.AgentDictation == nil {
		s.AgentDictation = make(map[string]voiceProfile)
	}
	s.AgentDictation[agent] = p
	saved := s.dictationProfile(agent)
	if saved.Provider == elevenlabs.Provider {
		saved.APIKey = ""
	}
	rememberVoiceRoute(&s.DictationRoutes, agent, saved)
	return publicVoiceProfile(s.dictationProfile(agent))
}

func (s *voiceSettings) saveVoxFederaideConnection(p voiceProfile, clearKey bool) {
	s.VoxFederaide = voiceProfile{Provider: "voxfederaide", Endpoint: p.Endpoint, Account: p.Account, CAPath: p.CAPath}
	if clearKey {
		delete(s.VoxFederaideKeys, p.Endpoint)
	} else if p.APIKey != "" {
		if s.VoxFederaideKeys == nil {
			s.VoxFederaideKeys = make(map[string]string)
		}
		s.VoxFederaideKeys[p.Endpoint] = p.APIKey
	}
}

type voxFederaideFormSettings struct {
	voiceProfile
	SpeechEnabled bool `json:"speech_enabled"`
}

func (s *voiceSettings) saveVoxFederaideForm(agent string, form voxFederaideFormSettings, clearKey bool) {
	form.Disabled = !form.SpeechEnabled
	previous := s.speechRoute(agent, "voxfederaide")
	if sameSpeechConnection(previous, form.voiceProfile) {
		if form.Voice == "" {
			form.Voice = previous.Voice
		}
		if form.Language == "" {
			form.Language = previous.Language
		}
	}
	s.saveProfile(agent, false, form.voiceProfile, clearKey)
}

func sameSpeechConnection(previous, next voiceProfile) bool {
	return previous.Provider == next.Provider && previous.Endpoint == next.Endpoint && previous.Account == next.Account
}

func (s voiceSettings) speechKey(agent string, profile voiceProfile) string {
	previous := s.speechRoute(agent, profile.Provider)
	if previous.Provider != "" {
		if sameSpeechConnection(previous, profile) {
			return previous.APIKey
		}
		return ""
	}
	if profile.Provider == elevenlabs.Provider && profile.Endpoint == elevenLabsSpeechDefault {
		return s.ElevenLabsKey
	}
	if profile.Provider == "voxfederaide" && profile.Endpoint == s.VoxFederaide.Endpoint && profile.Account == s.VoxFederaide.Account {
		return s.VoxFederaideKeys[profile.Endpoint]
	}
	return ""
}

func readVoiceSettings(keys *config.Keystore, key string) (voiceSettings, error) {
	settings := voiceSettings{Speech: make(map[string]voiceProfile)}
	raw, err := keys.GetSecret(key)
	defer clear(raw)
	if errors.Is(err, config.ErrSecretNotFound) {
		return settings, nil
	}
	if err == nil {
		err = decodeVoiceSettings(raw, &settings)
	}
	if settings.Speech == nil {
		settings.Speech = make(map[string]voiceProfile)
	}
	if err == nil {
		settings.migrateElevenLabsKeys()
		for name, profile := range settings.Speech {
			if profile.Provider != "" && !profile.Dedicated {
				profile = settings.speechProfile(name)
				profile.Dedicated = true
				settings.Speech[name] = profile
			}
		}
	}
	return settings, err
}

func decodeVoiceSettings(raw []byte, settings *voiceSettings) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, suffix := range []string{"_keys", "_connection"} {
		oldKey, newKey := config.LegacyVoiceProvider+suffix, "voxfederaide"+suffix
		if value, exists := fields[oldKey]; exists {
			if _, exists := fields[newKey]; !exists {
				fields[newKey] = value
			}
			delete(fields, oldKey)
		}
	}
	updated, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	defer clear(updated)
	if err := json.Unmarshal(updated, settings); err != nil {
		return err
	}
	renameProvider := func(profile voiceProfile) voiceProfile {
		if profile.Provider == config.LegacyVoiceProvider {
			profile.Provider = "voxfederaide"
		}
		return profile
	}
	settings.Dictation = renameProvider(settings.Dictation)
	settings.VoxFederaide = renameProvider(settings.VoxFederaide)
	for _, profiles := range []map[string]voiceProfile{settings.Speech, settings.AgentDictation} {
		for name, profile := range profiles {
			profiles[name] = renameProvider(profile)
		}
	}
	for _, routes := range []map[string]map[string]voiceProfile{settings.SpeechRoutes, settings.DictationRoutes} {
		for _, profiles := range routes {
			if profile, exists := profiles[config.LegacyVoiceProvider]; exists {
				if _, exists := profiles["voxfederaide"]; !exists {
					profiles["voxfederaide"] = profile
				}
				delete(profiles, config.LegacyVoiceProvider)
			}
			for provider, profile := range profiles {
				profiles[provider] = renameProvider(profile)
			}
		}
	}
	return nil
}

func normalizeVoiceProfile(p voiceProfile, dictation bool) (voiceProfile, bool) {
	p.Endpoint = strings.TrimSpace(p.Endpoint)
	p.Account = strings.TrimSpace(p.Account)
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
		if dictation {
			p.Endpoint = ""
		} else {
			var err error
			p.Endpoint, err = elevenLabsSpeechEndpoint(p.Endpoint)
			if err != nil {
				return p, false
			}
		}
		p.Account = ""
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
	case "voxfederaide":
		if p.Account != "" && !voxfederaide.ValidIdentifier(p.Account) {
			return p, false
		}
		if p.Endpoint == "" {
			p.Endpoint = voxfederaide.DefaultServer
		}
		var err error
		p.Endpoint, err = mobileVoxFederaideAddress(p.Endpoint)
		if err != nil {
			return p, false
		}
		if p.CAPath != "" && (!strings.HasPrefix(p.Endpoint, "https://") || !filepath.IsLocal(p.CAPath) || len(p.CAPath) > 2048) {
			return p, false
		}
		if p.Language == "auto" {
			p.Language = ""
		}
		if p.Language != "" && !validVoxFederaideLanguage(p.Language, dictation) {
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

func mobileVoxFederaideAddress(value string) (string, error) {
	address, err := voxfederaide.UserServerAddress(value)
	if err != nil {
		return "", err
	}
	endpoint, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	if endpoint.Scheme == "http" && endpoint.Port() == "" {
		endpoint.Host = net.JoinHostPort(endpoint.Hostname(), "8080")
	}
	return endpoint.String(), nil
}

func validVoxFederaideLanguage(language string, dictation bool) bool {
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
	key := fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(config.TeamStorageDir(team))))
	settings, err := readVoiceSettings(engine.Keystore, key)
	if err != nil {
		return failure("voice_failed", nil)
	}
	switch req.Action {
	case "voice_preview", "voice_draft", "voice_draft_replay", "voice_draft_accept", "voice_draft_discard":
		return b.voiceDesign(req, settings, team, sessionID)
	case "voice_get":
		maintainSpeechCache(os.Getenv("CACHE_DIR"))
		speech := make(map[string]event)
		dictation := make(map[string]event)
		speechRoutes, dictationRoutes := make(map[string]map[string]event), make(map[string]map[string]event)
		var agents []string
		for _, agent := range engine.Agents.AllAgents() {
			agents = append(agents, agent.Name)
			speech[agent.Name] = settings.publicSpeechProfile(agent.Name)
			dictation[agent.Name] = publicVoiceProfile(settings.dictationProfile(agent.Name))
			speechRoutes[agent.Name] = settings.publicVoiceRoutes(agent.Name, false)
			dictationRoutes[agent.Name] = settings.publicVoiceRoutes(agent.Name, true)
		}
		return event{"ok": true, "team": team, "voice_scope": config.TeamStorageDir(team), "operation": req.Operation, "agents": agents, "active_agent": engine.ActiveAgent().Name,
			"speech": speech, "elevenlabs_shared_key": settings.ElevenLabsKey != "", "voxfederaide_default": voxfederaide.DefaultServer,
			"voxfederaide_connection": publicVoiceProfile(settings.withTeamKey(settings.VoxFederaide)),
			"dictation":               dictation, "speech_routes": speechRoutes, "dictation_routes": dictationRoutes}
	case "voice_save":
		if req.Path != team {
			return failure("voice_invalid", nil)
		}
		var form voxFederaideFormSettings
		if err := json.Unmarshal(req.Settings, &form); err != nil {
			return failure("voice_invalid", nil)
		}
		dictation := req.Operation == "dictation"
		voxFederaideForm := req.Operation == "voxfederaide"
		if _, ok := engine.Agents.GetAgent(req.Name); !ok || (!dictation && req.Operation != "speech" && !voxFederaideForm) {
			return failure("voice_invalid", nil)
		}
		p, ok := normalizeVoiceProfile(form.voiceProfile, dictation)
		if !ok || voxFederaideForm && p.Provider != "voxfederaide" {
			return failure("voice_invalid", nil)
		}
		if err := p.loadCA(engine.Paths.WorkspaceDir()); err != nil {
			return failure("voice_cert_invalid", nil)
		}
		unchangedConnection := false
		if dictation && p.Provider == "voxfederaide" && p.APIKey == "" && !req.Purge {
			previous := settings.dictationRoute(req.Name, p.Provider)
			if sameSpeechConnection(previous, p) && previous.CAPath == p.CAPath && previous.APIKey != "" {
				p.APIKey = previous.APIKey
				unchangedConnection = true
			} else if p.Endpoint == settings.VoxFederaide.Endpoint && p.Account == settings.VoxFederaide.Account {
				p.APIKey = settings.VoxFederaideKeys[p.Endpoint]
			}
		}
		if !dictation {
			previous := settings.speechRoute(req.Name, p.Provider)
			unchangedConnection = p.APIKey == "" && sameSpeechConnection(previous, p) && previous.CAPath == p.CAPath
			if p.APIKey == "" && !req.Purge {
				p.APIKey = settings.speechKey(req.Name, p)
			}
			unchangedConnection = unchangedConnection && p.APIKey != ""
		}
		if p.Provider == "voxfederaide" && !req.Purge && !unchangedConnection && (!voxFederaideForm || form.SpeechEnabled || p.APIKey != "") {
			client, err := voxFederaideClient(p)
			if err != nil {
				return voiceFailure(err)
			}
			ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
			caps, err := checkedVoxFederaideCapabilities(ctx, client, p.Account)
			cancel()
			client.Close()
			if err != nil {
				return voiceFailure(err)
			}
			p.Account = caps.Account
		}
		var public event
		if voxFederaideForm {
			form.voiceProfile = p
			settings.saveVoxFederaideForm(req.Name, form, req.Purge)
			public = settings.publicSpeechProfile(req.Name)
		} else {
			public = settings.saveProfile(req.Name, dictation, p, req.Purge)
		}
		raw, err := json.Marshal(settings)
		defer clear(raw)
		if err != nil || engine.Keystore.SetSecret(key, raw) != nil {
			return failure("voice_failed", nil)
		}
		return event{"ok": true, "team": team, "operation": req.Operation, "agent": req.Name, "profile": public,
			"speech_routes": settings.publicVoiceRoutes(req.Name, false), "dictation_routes": settings.publicVoiceRoutes(req.Name, true),
			"elevenlabs_shared_key": settings.ElevenLabsKey != "", "voxfederaide_connection": publicVoiceProfile(settings.withTeamKey(settings.VoxFederaide))}
	}
	if req.Action != "voice_models" && req.SessionID != sessionID {
		return failure("voice_context_changed", nil)
	}
	activeAgent := engine.ActiveAgent().Name
	if req.Action == "voice_transcribe" && req.Name != activeAgent {
		return failure("voice_context_changed", nil)
	}
	profile := settings.dictationProfile(activeAgent)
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
		req.Text = engine.RedactChatText(req.Text)
		if req.Operation == "prepare_paragraphs" {
			if profile.Provider == "" || profile.Disabled || !profile.Sentences {
				return event{"ok": true, "ignored": true}
			}
			return event{"ok": true, "paragraphs": speechParagraphs(req.Text, true)}
		}
		text = voxfederaide.SpokenText(req.Text)
		if profile.Sentences && req.Operation != "paragraph" && req.Operation != "manual_paragraph" {
			text = strings.Join(speechParagraphs(req.Text, true), "\n")
		}
		automatic := req.Operation == "auto" || req.Operation == "paragraph"
		if profile.Provider == "" || profile.Disabled || text == "" || automatic && !profile.Auto ||
			(req.Operation == "paragraph" || req.Operation == "manual_paragraph") && !profile.Sentences {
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
		profile, ok = settings.voxFederaideForm(req, req.Operation == "dictation")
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
		timeout = 8 * time.Second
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
			generate := func() event {
				if profile.Provider == "voxfederaide" {
					return speakVoxFederaide(ctx, profile, agent, text, snapshot, engine.LLMClient, engine.Pacer, engine.Keystore, team)
				}
				return speakElevenLabs(ctx, profile, agent, text, snapshot)
			}
			if req.Operation == "auto" || req.Operation == "manual" {
				route := profile
				route.APIKey = ""
				fingerprint, _ := json.Marshal([]any{route, sha256.Sum256([]byte(profile.APIKey)), sha256.Sum256(profile.caPEM), agent.Pronouns, snapshot, text})
				result = cachedSpeech(ctx, profile.Provider, team, sessionID, agent.Name, string(fingerprint), generate)
			} else {
				result = generate()
			}
		case "voice_models":
			result = voxFederaideCatalog(ctx, profile)
		default:
			result = transcribeVoice(ctx, profile, req.SourcePath)
			if transcript, ok := result["transcript"].(string); ok {
				result["transcript"] = engine.Keystore.RedactManagedText(team, transcript)
			}
		}
		result["type"], result["action"], result["id"], result["session_id"], result["team"] =
			"response", req.Action, req.ID, sessionID, team
		b.hooks.emit(result)
	}()
	return event{"ok": true, "pending": true}
}

var errVoxFederaideAccountMismatch = errors.New("VoxFederaide token belongs to another account")
var errVoxFederaideKeyRequired = errors.New("VoxFederaide account token required")

func voiceFailure(err error) event {
	var elevenStatus elevenlabs.HTTPError
	var fedStatus voxfederaide.HTTPError
	var dns *net.DNSError
	var connection *net.OpError
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errVoxFederaideAccountMismatch):
		return failure("voice_account_mismatch", nil)
	case errors.Is(err, errVoxFederaideKeyRequired), errors.Is(err, elevenlabs.ErrKey), errors.Is(err, elevenlabs.ErrVoice):
		return failure("voice_unconfigured", nil)
	case errors.As(err, &fedStatus):
		switch fedStatus.Status {
		case http.StatusUnauthorized:
			return failure("voice_credentials", nil)
		case http.StatusForbidden:
			return failure("voice_lan_rejected", nil)
		case http.StatusNotFound:
			return failure("voice_model_or_reference_missing", nil)
		case http.StatusTooManyRequests:
			return failure("voice_quota", nil)
		}
		if fedStatus.Status >= 500 {
			return failure("voice_server_unavailable", nil)
		}
	case errors.As(err, &certificate):
		return failure("voice_cert_invalid", nil)
	case errors.As(err, &dns):
		return failure("voice_hostname_unresolved", nil)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &connection):
		return failure("voice_server_unreachable", nil)
	case errors.As(err, &elevenStatus):
		switch int(elevenStatus) {
		case http.StatusUnauthorized, http.StatusForbidden:
			return failure("voice_credentials", nil)
		case http.StatusPaymentRequired, http.StatusTooManyRequests:
			return failure("voice_quota", nil)
		}
	}
	return failure("voice_provider_error", nil)
}

func voxFederaideClient(profile voiceProfile) (*voxfederaide.Client, error) {
	if profile.Provider != "voxfederaide" {
		return nil, errors.New("VoxFederaide profile required")
	}
	if profile.APIKey == "" {
		return nil, errVoxFederaideKeyRequired
	}
	return voxfederaide.NewClientWithCA(profile.Endpoint, profile.caPEM, profile.APIKey)
}

func checkedVoxFederaideCapabilities(ctx context.Context, client *voxfederaide.Client, account string) (voxfederaide.Capability, error) {
	caps, err := client.Capabilities(ctx)
	if err == nil && account != "" && caps.Account != account {
		err = errVoxFederaideAccountMismatch
	}
	return caps, err
}

func voxFederaideCatalog(ctx context.Context, profile voiceProfile) event {
	client, err := voxFederaideClient(profile)
	if err != nil {
		return voiceFailure(err)
	}
	defer client.Close()
	caps, err := checkedVoxFederaideCapabilities(ctx, client, profile.Account)
	if err != nil {
		return voiceFailure(err)
	}
	var models []voxfederaide.TranscriptionModel
	for _, model := range caps.Transcription {
		if model.Available {
			models = append(models, model)
		}
	}
	return event{"ok": true, "account": caps.Account, "voices": caps.Voices, "models": models, "speech": caps.Speech}
}

func speakVoxFederaide(ctx context.Context, p voiceProfile, agent config.AgentConfig, text string, snapshot *affect.AffectSnapshot,
	modelClient *llm.Client, pacer *llm.Pacer, keys *config.Keystore, team string) event {
	client, err := voxFederaideClient(p)
	if err != nil {
		return voiceFailure(err)
	}
	defer client.Close()
	capabilities, err := checkedVoxFederaideCapabilities(ctx, client, p.Account)
	if err != nil {
		return voiceFailure(err)
	}
	id := p.Voice
	if id == "" {
		id = "shared/" + voxfederaide.AgentVoiceID(agent.Name)
	}
	direction := ""
	if p.Affect && capabilities.Speech.Directions && capabilities.Speech.Model == "voxcpm2" {
		direction = keys.RedactManagedText(team, voxfederaide.Vocalisation(ctx, modelClient, pacer, agent, text, snapshot))
	}
	return writeVoiceClips(text, p.Sentences, ".wav", func(chunk string) ([]byte, error) {
		audio, err := client.Synthesize(ctx, voxfederaide.Speech{Voice: id, Input: chunk, Lang: p.Language, Instructions: direction})
		if errors.Is(err, voxfederaide.ErrGuidanceUnavailable) {
			direction = ""
			return client.Synthesize(ctx, voxfederaide.Speech{Voice: id, Input: chunk, Lang: p.Language})
		}
		return audio, err
	})
}

func speakElevenLabs(ctx context.Context, p voiceProfile, agent config.AgentConfig, text string, snapshot *affect.AffectSnapshot) event {
	speed := 1.0
	if snapshot != nil {
		speed = elevenlabs.MoodSpeed(snapshot.Label)
	}
	client, err := newElevenLabsSpeechClient(p)
	if err != nil {
		return voiceFailure(err)
	}
	id, err := client.ResolveVoice(ctx, p.Voice, agent.Pronouns)
	if err != nil {
		return voiceFailure(err)
	}
	return writeVoiceClips(text, p.Sentences, ".wav", func(chunk string) ([]byte, error) {
		return client.Synthesize(ctx, chunk, id, p.Model, speed)
	})
}

func writeVoiceClips(text string, byParagraph bool, suffix string, generate func(string) ([]byte, error)) event {
	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		return failure("voice_failed", nil)
	}
	var paths []string
	result := event{"ok": true}
	parts := []string{strings.TrimSpace(text)}
	if byParagraph {
		parts = speechParagraphs(text, true)
	}
	for _, chunk := range parts {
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
	text, err := transcribeVoiceWAV(ctx, p, wav)
	if err != nil {
		return voiceFailure(err)
	}
	return event{"ok": true, "transcript": text}
}

func transcribeVoiceWAV(ctx context.Context, p voiceProfile, wav []byte) (string, error) {
	if p.Provider == elevenlabs.Provider {
		client, err := elevenlabs.NewClient(p.APIKey)
		if err != nil {
			return "", err
		}
		return client.Transcribe(ctx, wav, p.Model)
	}
	return transcribeVoxFederaideWAV(ctx, p, wav)
}

func transcribeVoxFederaideWAV(ctx context.Context, p voiceProfile, wav []byte) (string, error) {
	client, err := voxFederaideClient(p)
	if err != nil {
		return "", err
	}
	defer client.Close()
	caps, err := checkedVoxFederaideCapabilities(ctx, client, p.Account)
	if err != nil {
		return "", err
	}
	model := installedTranscriptionModel(caps.Transcription, p.Model)
	if model == "" {
		return "", fmt.Errorf("no transcription model is installed: %w", voxfederaide.HTTPError{Status: 404})
	}
	return client.TranscribeWAVLanguage(ctx, model, p.Language, wav)
}

func installedTranscriptionModel(models []voxfederaide.TranscriptionModel, preferred string) string {
	var first, small string
	for _, model := range models {
		if !model.Available {
			continue
		}
		if model.ID == preferred {
			return model.ID
		}
		if model.ID == "small" {
			small = model.ID
		}
		if first == "" {
			first = model.ID
		}
	}
	if small != "" {
		return small
	}
	return first
}
