package main

import (
	"context"
	"crypto/sha256"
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

var whisperModels = []whisperModel{
	{"small", "ggml-small-q5_1.bin", "0b364b566045a405be7225ee1e415a073e04da77", "ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb", 190},
	{"medium", "ggml-medium-q5_0.bin", "0b364b566045a405be7225ee1e415a073e04da77", "19fea4b380c3a618ec4723c3eef2eb785ffba0d0538cf43f8f235e7b3b34220f", 539},
	{"large", "ggml-large-v3-q5_0.bin", "fb5ed9369c26eaf08392504d8446da431e0fffb9", "d75795ecff3f83b5faa89d1900604ad8c780abd5739fae406de19f23ecd98ad1", 1080},
}

var whisperDownloadMu, whisperInferenceMu sync.Mutex

func lookupWhisperModel(name string) (whisperModel, bool) {
	for _, model := range whisperModels {
		if model.id == name {
			return model, true
		}
	}
	return whisperModel{}, false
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
		return failure("voice_whisper_failed", nil)
	}
	if !whisperInferenceMu.TryLock() {
		return failure("voice_busy", nil)
	}
	defer whisperInferenceMu.Unlock()
	output, err := os.MkdirTemp(filepath.Dir(recording), "fedlite-whisper-")
	if err != nil {
		return failure("voice_whisper_failed", nil)
	}
	defer os.RemoveAll(output)
	out := filepath.Join(output, "transcript")
	cmd := exec.CommandContext(ctx, bin, "-m", model.path(), "-f", recording,
		"-t", fmt.Sprint(min(4, runtime.NumCPU())), "-l", "auto", "-np", "-nt", "-ng", "-sns", "-otxt", "-of", out)
	// The APK executable uses the Android system runtime and static C++ libraries.
	cmd.Env = []string{"LANG=C", "TMPDIR=" + output}
	if err := cmd.Run(); err != nil {
		return failure("voice_whisper_failed", nil)
	}
	text, err := os.ReadFile(out + ".txt")
	if err != nil {
		return failure("voice_whisper_failed", nil)
	}
	return event{"ok": true, "transcript": strings.TrimSpace(string(text))}
}
