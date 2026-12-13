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

func (b *bridge) configureVideoDictation(engine *orchestrator.Orchestrator) {
	engine.SetVideoDictation(func(team, agent string) video.Transcriber {
		key := fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(team)))
		settings, err := readVoiceSettings(engine.Keystore, key)
		if err != nil {
			return func(context.Context, []byte) (string, error) { return "", err }
		}
		profile := settings.dictationProfile(agent)
		if profile.Provider == "" || profile.Disabled {
			return nil
		}
		if profile.APIKey == "" {
			return func(context.Context, []byte) (string, error) { return "", video.ErrSTTKey }
		}
		if err := profile.loadCA(engine.Paths.WorkspaceDir()); err != nil {
			return func(context.Context, []byte) (string, error) { return "", err }
		}
		return func(ctx context.Context, wav []byte) (string, error) {
			return transcribeVoiceWAV(ctx, profile, wav)
		}
	})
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
