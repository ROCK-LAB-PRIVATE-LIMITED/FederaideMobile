package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/tools"
	"github.com/rock-lab/fedlite/internal/video"
)

func TestVideoSettingsValidateAndPersistFrameCount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b := &bridge{}
	if result := b.videoSettings(""); result["frames"] != 10 {
		t.Fatalf("default frame count: %v", result)
	}
	if result := b.videoSettings("6"); result["frames"] != 6 {
		t.Fatalf("could not set frame count: %v", result)
	}
	if result := b.videoSettings("21"); result["code"] != "video_frames_invalid" {
		t.Fatalf("unsupported frame count accepted: %v", result)
	}
	if result := b.videoSettings(""); result["frames"] != 6 {
		t.Fatalf("frame count was not saved: %v", result)
	}
	if result := b.videoSettings("default"); result["frames"] != 10 {
		t.Fatalf("could not restore the default: %v", result)
	}
}

func TestAttachmentTranscriptionRequiresVoiceAndVoxFederaide(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetLightKDF(true)
	t.Cleanup(func() { config.SetLightKDF(false) })
	workspace := t.TempDir()
	keys := config.NewKeystore(config.NewPaths(workspace), false)
	if err := keys.Unlock("fixture"); err != nil {
		t.Fatal(err)
	}
	const team = "test team"
	settings := voiceSettings{AgentDictation: map[string]voiceProfile{
		"VoxFederaide": {Provider: "voxfederaide", Dedicated: true},
		"ElevenLabs":   {Provider: "elevenlabs", Dedicated: true, APIKey: "elevenlabs-fixture"},
		"Disabled":     {Provider: "voxfederaide", Dedicated: true, Disabled: true},
	}}
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("mobile.voice.%x", sha256.Sum256([]byte(team)))
	if err := keys.SetSecret(key, raw); err != nil {
		t.Fatal(err)
	}

	b := &bridge{ctx: t.Context()}
	if transcribe := b.videoTranscriber(keys, team, "VoxFederaide", workspace); transcribe != nil {
		t.Fatal("attachment transcription must default to off")
	}
	b.setVideoVoiceEnabled(true)
	for _, agent := range []string{"ElevenLabs", "Disabled", "Unconfigured"} {
		if transcribe := b.videoTranscriber(keys, team, agent, workspace); transcribe != nil {
			t.Errorf("unexpected transcriber for %s", agent)
		}
	}
	transcribe := b.videoTranscriber(keys, team, "VoxFederaide", workspace)
	if transcribe == nil {
		t.Fatal("VoxFederaide attachment transcription was not available with Voice on")
	}
	if _, err := transcribe(context.Background(), nil); !errors.Is(err, video.ErrSTTKey) {
		t.Fatalf("expected a missing VoxFederaide key error, got %v", err)
	}
	b.setVideoVoiceEnabled(false)
	if transcribe := b.videoTranscriber(keys, team, "VoxFederaide", workspace); transcribe != nil {
		t.Fatal("new attachment transcription remained available with Voice off")
	}
	b.setVideoVoiceEnabled(true)
	if _, err := transcribe(context.Background(), nil); !errors.Is(err, video.ErrSTTOff) {
		t.Fatalf("a queued transcriber survived turning Voice off, got %v", err)
	}
	if fresh := b.videoTranscriber(keys, team, "VoxFederaide", workspace); fresh == nil {
		t.Fatal("VoxFederaide did not become available after turning Voice back on")
	}
}

func TestVideoAttachmentSendsFramesAndAudioWaterfallWithVoiceOff(t *testing.T) {
	if !video.Available {
		t.Skip("media disabled on this architecture")
	}
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	fixture, err := os.ReadFile(filepath.Join("..", "..", "internal", "video", "testdata", "tone.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "tone.mp4"), fixture, 0600); err != nil {
		t.Fatal(err)
	}

	b := &bridge{ctx: t.Context()}
	if result := b.videoSettings("3"); result["ok"] != true {
		t.Fatalf("could not set frame count: %v", result)
	}
	ctx := tools.WithVideoInput(t.Context(), b.videoTranscriber(nil, "team", "Agent", workspace))
	prompt, _ := tools.ExpandPromptWithDisplay(ctx, workspace, "Summarize &tone.mp4", nil)
	if !strings.Contains(prompt, "Summarize") || strings.Contains(prompt, "Transcript from") ||
		!strings.Contains(prompt, "audio-waterfall.png") {
		t.Fatalf("unexpected expanded prompt with Voice off: %q", prompt)
	}
	client := &llm.Client{}
	messages := client.PreprocessMessages(ctx, []llm.Message{{Role: llm.RoleUser, Content: prompt}}, true, workspace)
	pngAttachments := 0
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.ImageURL != nil && strings.HasPrefix(part.ImageURL.URL, "data:image/png;base64,") {
				pngAttachments++
			}
		}
	}
	if pngAttachments != 4 {
		t.Fatalf("vision model received %d PNG attachments with Voice off, want 3 frames and 1 waterfall", pngAttachments)
	}
}
