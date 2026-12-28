package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/video"
)

func (b *bridge) setVideoVoiceEnabled(enabled bool) {
	b.videoVoiceMu.Lock()
	defer b.videoVoiceMu.Unlock()

	if enabled && b.videoVoiceContext == nil {
		b.videoVoiceContext, b.videoVoiceCancel = context.WithCancel(b.ctx)
	} else if !enabled && b.videoVoiceContext != nil {
		b.videoVoiceCancel()
		b.videoVoiceContext, b.videoVoiceCancel = nil, nil
	}
}

func (b *bridge) configureVideoDictation(engine *orchestrator.Orchestrator) {
	engine.SetVideoDictation(func(team, agent string) video.Transcriber {
		return b.videoTranscriber(engine.Keystore, team, agent, engine.Paths.WorkspaceDir())
	})
}

func (b *bridge) videoTranscriber(keys *config.Keystore, team, agent, workspace string) video.Transcriber {
	b.videoVoiceMu.Lock()
	enabledContext := b.videoVoiceContext
	b.videoVoiceMu.Unlock()
	if enabledContext == nil || enabledContext.Err() != nil {
		return nil
	}

	key := fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(config.TeamStorageDir(team))))
	settings, err := readVoiceSettings(keys, key)
	if err != nil {
		return func(context.Context, []byte) (string, error) { return "", err }
	}
	profile := settings.dictationProfile(agent)
	if profile.Provider != "voxfederaide" || profile.Disabled {
		return nil
	}

	return func(ctx context.Context, wav []byte) (string, error) {
		if enabledContext.Err() != nil {
			return "", video.ErrSTTOff
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(enabledContext, cancel)
		defer stop()

		if profile.APIKey == "" {
			return "", video.ErrSTTKey
		}
		// The same transcriber can be called for multiple chunks.
		route := profile
		if err := route.loadCA(workspace); err != nil {
			return "", err
		}
		return transcribeVoxFederaideWAV(ctx, route, wav)
	}
}

func (b *bridge) videoSettings(arg string) event {
	settings := config.LoadGlobalSettings()
	if arg = strings.TrimSpace(arg); arg != "" {
		count, valid := video.ParseFrameCount(arg)
		if !valid {
			return event{"ok": false, "code": "video_frames_invalid", "max_frames": video.MaxFrames}
		}
		settings.VideoFrames = count
		if err := config.SaveGlobalSettings(settings); err != nil {
			return failure("global_settings_save_failed", err)
		}
	}
	return event{"ok": true, "frames": video.FrameCount(settings.VideoFrames)}
}
