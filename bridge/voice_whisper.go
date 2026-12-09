package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type whisperModel struct {
	id, filename, revision, sha256 string
	megabytes                      int64
}

const defaultWhisperModel = "small.en"

var whisperModels = []whisperModel{
	{"small.en", "ggml-small.en-q5_1.bin", "fb5ed9369c26eaf08392504d8446da431e0fffb9", "bfdff4894dcb76bbf647d56263ea2a96645423f1669176f4844a1bf8e478ad30", 190},
	{"medium.en", "ggml-medium.en-q5_0.bin", "fb5ed9369c26eaf08392504d8446da431e0fffb9", "76733e26ad8fe1c7a5bf7531a9d41917b2adc0f20f2e4f5531688a8c6cd88eb0", 539},
	{"large.en", "ggml-large-v3-q5_0.bin", "fb5ed9369c26eaf08392504d8446da431e0fffb9", "d75795ecff3f83b5faa89d1900604ad8c780abd5739fae406de19f23ecd98ad1", 1080},
	{"small", "ggml-small-q5_1.bin", "0b364b566045a405be7225ee1e415a073e04da77", "ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb", 190},
	{"medium", "ggml-medium-q5_0.bin", "0b364b566045a405be7225ee1e415a073e04da77", "19fea4b380c3a618ec4723c3eef2eb785ffba0d0538cf43f8f235e7b3b34220f", 539},
	{"large", "ggml-large-v3-q5_0.bin", "fb5ed9369c26eaf08392504d8446da431e0fffb9", "d75795ecff3f83b5faa89d1900604ad8c780abd5739fae406de19f23ecd98ad1", 1080},
}

var whisperDownloadMu sync.Mutex
var whisperInference = make(chan struct{}, 1)

func lookupWhisperModel(name string) (whisperModel, bool) {
	for _, model := range whisperModels {
		if model.id == name {
			return model, true
		}
	}
	return whisperModel{}, false
}

func (model whisperModel) language() string {
	if strings.HasSuffix(model.id, ".en") {
		return "en"
	}
	return "auto"
}

func (model whisperModel) path() string {
	if dir := os.Getenv("FEDLITE_WHISPER_MODELS"); dir != "" {
		return filepath.Join(dir, model.sha256[:12]+"-"+model.filename)
	}
	return ""
}

func (model whisperModel) installed() bool {
	info, err := os.Lstat(model.path())
	return err == nil && info.Mode().IsRegular() && info.Size() >= (model.megabytes-5)*1000000
}

func publicWhisperModels() []event {
	models := make([]event, 0, len(whisperModels))
	for _, model := range whisperModels {
		models = append(models, event{"id": model.id, "mb": model.megabytes, "installed": model.installed()})
	}
	return models
}

func (b *bridge) startWhisperDownload(req request) event {
	model, ok := lookupWhisperModel(req.Name)
	if !ok || model.path() == "" || os.Getenv("FEDLITE_WHISPER") == "" {
		return failure("voice_invalid", nil)
	}
	if !whisperDownloadMu.TryLock() {
		return failure("voice_busy", nil)
	}
	go func() {
		defer whisperDownloadMu.Unlock()
		ctx, cancel := context.WithTimeout(b.ctx, time.Hour)
		defer cancel()
		emit := func(result event) {
			result["type"], result["action"], result["id"] = "response", req.Action, req.ID
			b.hooks.emit(result)
		}
		err := downloadWhisperModel(ctx, model, func(bytes, total int64) {
			emit(event{"ok": true, "pending": true, "model": model.id, "bytes": bytes, "total": total})
		})
		result := event{"ok": true}
		if err != nil {
			result = failure("voice_whisper_download_failed", nil)
		}
		result["models"] = publicWhisperModels()
		emit(result)
	}()
	return event{"ok": true, "pending": true}
}

func downloadWhisperModel(ctx context.Context, model whisperModel, progress func(int64, int64)) error {
	if model.installed() {
		return nil
	}
	target := model.path()
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	source := "https://huggingface.co/ggerganov/whisper.cpp/resolve/" + model.revision + "/" + model.filename
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	limit := (model.megabytes + 10) * 1000000
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return fmt.Errorf("unexpected Whisper model response")
	}
	temp := target + ".part"
	// The bridge serializes downloads, allowing the next attempt to replace a partial file.
	_ = os.Remove(temp)
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	defer file.Close()
	digest := sha256.New()
	writer := io.MultiWriter(file, digest)
	total := resp.ContentLength
	if total <= 0 {
		total = model.megabytes * 1000000
	}
	var written int64
	reader := io.LimitReader(resp.Body, limit+1)
	progress(0, total)
	tick := time.Now()
	for {
		n, err := io.CopyN(writer, reader, 1<<20)
		written += n
		if time.Since(tick) >= 400*time.Millisecond {
			progress(written, total)
			tick = time.Now()
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if written > limit || fmt.Sprintf("%x", digest.Sum(nil)) != model.sha256 {
		return fmt.Errorf("Whisper model checksum mismatch")
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, target)
}

func transcribeWithWhisper(ctx context.Context, modelName, recording string) event {
	model, ok := lookupWhisperModel(modelName)
	if !ok || !model.installed() {
		return failure("voice_whisper_missing", nil)
	}
	bin := os.Getenv("FEDLITE_WHISPER")
	if bin == "" {
		return failure("voice_whisper_launch", nil)
	}
	select {
	case whisperInference <- struct{}{}:
		defer func() { <-whisperInference }()
	case <-ctx.Done():
		return failure("voice_dictation_timeout", nil)
	}
	output, err := os.MkdirTemp(filepath.Dir(recording), "fedlite-whisper-")
	if err != nil {
		return failure("voice_whisper_failed", nil)
	}
	defer os.RemoveAll(output)
	out := filepath.Join(output, "transcript")
	cmd := exec.CommandContext(ctx, bin, "-m", model.path(), "-f", recording,
		"-t", fmt.Sprint(min(4, runtime.NumCPU())), "-l", model.language(), "-bs", "1", "-bo", "1", "-nt", "-ng", "-sns", "-otxt", "-of", out)
	// The APK executable uses the Android system runtime and static C++ libraries.
	cmd.Env = []string{"LANG=C", "TMPDIR=" + output}
	diagnostics := &whisperDiagnostics{}
	cmd.Stderr = diagnostics
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return failure("voice_dictation_timeout", nil)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return failure("voice_whisper_launch", nil)
		}
		issue := whisperFailure(diagnostics.String())
		if issue["code"] == "voice_whisper_failed" && exit.ExitCode() < 0 {
			return failure("voice_whisper_interrupted", nil)
		}
		return issue
	}
	text, err := os.ReadFile(out + ".txt")
	if err != nil {
		issue := whisperFailure(diagnostics.String())
		if issue["code"] == "voice_whisper_failed" {
			return failure("voice_whisper_no_output", nil)
		}
		return issue
	}
	return event{"ok": true, "transcript": strings.TrimSpace(string(text))}
}

// The CLI can print audio paths and decoded text. Use its bounded diagnostics
// only to classify failures, and keep the raw output inside the bridge.
type whisperDiagnostics struct{ bytes.Buffer }

func (d *whisperDiagnostics) Write(p []byte) (int, error) {
	const limit = 8192
	if len(p) >= limit {
		d.Reset()
		_, _ = d.Buffer.Write(p[len(p)-limit:])
	} else {
		if excess := d.Len() + len(p) - limit; excess > 0 {
			d.Next(excess)
		}
		_, _ = d.Buffer.Write(p)
	}
	return len(p), nil
}

func whisperFailure(diagnostics string) event {
	diagnostics = strings.ToLower(diagnostics)
	switch {
	case strings.Contains(diagnostics, "cannot link executable"):
		return failure("voice_whisper_launch", nil)
	case strings.Contains(diagnostics, "failed to initialize whisper context"),
		strings.Contains(diagnostics, "failed to load model"),
		strings.Contains(diagnostics, "failed to open model"):
		return failure("voice_whisper_model_failed", nil)
	case strings.Contains(diagnostics, "failed to read audio file"):
		return failure("voice_whisper_audio_failed", nil)
	default:
		return failure("voice_whisper_failed", nil)
	}
}
