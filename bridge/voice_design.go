package main

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rock-lab/fedlite/internal/voxfederaide"
)

type voiceDraft struct {
	id, team, session, agent, name, sample string
	profile                                voiceProfile
	audio                                  []byte
	cancel                                 context.CancelFunc
}

type voiceDraftStore struct {
	sync.Mutex
	current *voiceDraft
}

func (s voiceSettings) voxFederaideForm(req request, dictation bool) (voiceProfile, bool) {
	var p voiceProfile
	if req.Purge || json.Unmarshal(req.Settings, &p) != nil || p.Provider != "voxfederaide" {
		return p, false
	}
	p, valid := normalizeVoiceProfile(p, dictation)
	if valid && p.APIKey == "" {
		if dictation {
			if previous := s.dictationRoute(req.Name, p.Provider); sameSpeechConnection(previous, p) {
				p.APIKey = previous.APIKey
			} else if p.Endpoint == s.VoxFederaide.Endpoint && p.Account == s.VoxFederaide.Account {
				p.APIKey = s.VoxFederaideKeys[p.Endpoint]
			}
		} else {
			p.APIKey = s.speechKey(req.Name, p)
		}
	}
	return p, valid
}

func (d *voiceDraft) matches(req request, team, session string) bool {
	return d != nil && d.id == req.CallID && d.team == team && d.session == session && d.agent == req.Name
}

func (b *bridge) voiceDesign(req request, settings voiceSettings, team, session string) event {
	if req.SessionID != session || req.Path != team {
		return failure("voice_context_changed", nil)
	}
	if req.SourcePath != "" || req.Data != "" || req.Filename != "" ||
		(req.Action == "voice_draft" && req.Operation != "design") {
		return failure("voice_invalid", nil)
	}
	agent, ok := b.engine.Agents.GetAgent(req.Name)
	if !ok {
		return failure("voice_invalid", nil)
	}
	drafts := &b.voiceDrafts
	switch req.Action {
	case "voice_draft_replay", "voice_draft_accept", "voice_draft_discard":
		drafts.Lock()
		draft := drafts.current
		if !draft.matches(req, team, session) {
			drafts.Unlock()
			return failure("voice_no_draft", nil)
		}
		if req.Action == "voice_draft_discard" {
			drafts.current = nil
			drafts.Unlock()
			draft.cancel()
			return event{"ok": true}
		}
		audio := draft.audio
		drafts.Unlock()
		if len(audio) == 0 {
			return failure("voice_no_draft", nil)
		}
		if req.Action == "voice_draft_replay" {
			return stageVoicePreview(audio)
		}
		return b.runVoicePreview(req, team, session, 15*time.Second, func(ctx context.Context) event {
			client, err := voxFederaideClient(draft.profile)
			if err != nil {
				return voiceFailure(err)
			}
			defer client.Close()
			if _, err := checkedVoxFederaideCapabilities(ctx, client, draft.profile.Account); err != nil {
				return voiceFailure(err)
			}
			if err := client.SaveVoice(ctx, draft.name, audio, draft.sample); err != nil {
				return voiceFailure(err)
			}
			drafts.Lock()
			if drafts.current == draft {
				drafts.current = nil
			}
			drafts.Unlock()
			return event{"ok": true, "voice": draft.name}
		})
	}

	profile, valid := settings.voxFederaideForm(req, false)
	if !valid {
		return failure("voice_invalid", nil)
	}
	if profile.APIKey == "" {
		return failure("voice_unconfigured", nil)
	}
	if err := profile.loadCA(b.engine.Paths.WorkspaceDir()); err != nil {
		return failure("voice_cert_invalid", nil)
	}
	sample := strings.TrimSpace(b.engine.RedactChatText(req.Text))
	if utf8.RuneCountInString(sample) > 1000 {
		return failure("voice_invalid", nil)
	}
	if req.Action == "voice_preview" {
		delivery := strings.TrimSpace(b.engine.RedactChatText(req.Config))
		if sample == "" || utf8.RuneCountInString(delivery) > 300 {
			return failure("voice_invalid", nil)
		}
		return b.runVoicePreview(req, team, session, 90*time.Second, func(ctx context.Context) event {
			return previewSavedVoice(ctx, profile, agent.Name, sample, delivery)
		})
	}

	name, directions := voxfederaide.AgentVoiceID(agent.Name), strings.TrimSpace(b.engine.RedactChatText(req.Config))
	if sample == "" || directions == "" || utf8.RuneCountInString(directions) > 1000 {
		return failure("voice_invalid", nil)
	}
	ctx, cancel := context.WithCancel(b.ctx)
	draft := &voiceDraft{id: rand.Text(), team: team, session: session, agent: agent.Name, name: name,
		sample: sample, profile: profile, cancel: cancel}
	drafts.Lock()
	if previous := drafts.current; previous != nil {
		previous.cancel()
	}
	drafts.current = draft
	drafts.Unlock()
	req.CallID = draft.id
	result := b.runVoicePreview(req, team, session, 5*time.Minute, func(jobCtx context.Context) event {
		stop := context.AfterFunc(jobCtx, cancel)
		defer stop()
		defer cancel()
		client, err := voxFederaideClient(profile)
		if err != nil {
			return voiceFailure(err)
		}
		defer client.Close()
		if _, err := checkedVoxFederaideCapabilities(ctx, client, profile.Account); err != nil {
			return voiceFailure(err)
		}
		audio, err := client.Design(ctx, sample, directions)
		if err != nil {
			return voiceFailure(err)
		}
		drafts.Lock()
		defer drafts.Unlock()
		if drafts.current != draft || ctx.Err() != nil {
			return failure("voice_context_changed", nil)
		}
		draft.audio = audio
		result := stageVoicePreview(audio)
		result["draft_id"] = draft.id
		return result
	})
	if result["pending"] != true {
		cancel()
	} else {
		result["draft_id"] = draft.id
	}
	return result
}

func (b *bridge) runVoicePreview(req request, team, session string, timeout time.Duration, run func(context.Context) event) event {
	if b.voiceJobs == nil {
		b.voiceJobs = make(chan struct{}, 4)
	}
	select {
	case b.voiceJobs <- struct{}{}:
	default:
		return failure("voice_busy", nil)
	}
	go func(jobs chan struct{}) {
		defer func() { <-jobs }()
		ctx, cancel := context.WithTimeout(b.ctx, timeout)
		defer cancel()
		result := run(ctx)
		result["type"], result["action"], result["id"], result["session_id"], result["team"] =
			"response", req.Action, req.ID, session, team
		b.hooks.emit(result)
	}(b.voiceJobs)
	return event{"ok": true, "pending": true}
}

func previewSavedVoice(ctx context.Context, profile voiceProfile, agent, sample, directions string) event {
	client, err := voxFederaideClient(profile)
	if err != nil {
		return voiceFailure(err)
	}
	defer client.Close()
	id := profile.Voice
	if id == "" {
		id = "shared/" + voxfederaide.AgentVoiceID(agent)
	}
	if directions != "" || profile.Account != "" {
		caps, err := checkedVoxFederaideCapabilities(ctx, client, profile.Account)
		if err != nil {
			return voiceFailure(err)
		}
		if directions != "" && (!caps.Speech.Directions || caps.Speech.Model != "voxcpm2") {
			return failure("voice_guidance_unavailable", nil)
		}
	}
	audio, err := client.Synthesize(ctx, voxfederaide.Speech{Voice: id, Input: sample, Lang: profile.Language, Instructions: directions})
	if errors.Is(err, voxfederaide.ErrGuidanceUnavailable) {
		return failure("voice_guidance_unavailable", nil)
	}
	if err != nil {
		return voiceFailure(err)
	}
	return stageVoicePreview(audio)
}

func (p *voiceProfile) loadCA(workspace string) error {
	if p.Provider != "voxfederaide" || p.CAPath == "" {
		return nil
	}
	file, err := openWorkspaceVoiceFile(workspace, p.CAPath)
	if err != nil {
		return err
	}
	defer file.Close()
	const limit = 128 << 10
	buf, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(buf) > limit || !x509.NewCertPool().AppendCertsFromPEM(buf) {
		return os.ErrInvalid
	}
	p.caPEM = buf
	return nil
}

func openWorkspaceVoiceFile(workspace, path string) (*os.File, error) {
	if !filepath.IsLocal(path) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if info, err := root.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return root.Open(path)
}

func stageVoicePreview(audio []byte) event {
	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		return failure("voice_failed", nil)
	}
	file, err := os.CreateTemp(cache, "fedlite-voice-play-*.wav")
	if err != nil {
		return failure("voice_failed", nil)
	}
	_, writeErr := file.Write(audio)
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		_ = os.Remove(file.Name())
		return failure("voice_failed", nil)
	}
	return event{"ok": true, "audio_path": file.Name()}
}
