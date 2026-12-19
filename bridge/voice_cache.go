package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const speechCacheTTL = 24 * time.Hour
const speechCachePrefix = "fedlite-voice-cached-"
const latestSpeechPrefix = speechCachePrefix + "latest-"

var speechCacheMu sync.Mutex
var speechCacheActive = map[string]chan struct{}{}
var speechCacheLastSweep = map[string]time.Time{}

func cachedSpeech(ctx context.Context, provider, team, session, agent, fingerprint string, generate func() event) event {
	dir := os.Getenv("CACHE_DIR")
	if dir == "" {
		return generate()
	}
	maintainSpeechCache(dir)
	scope, _ := json.Marshal([]string{team, agent})
	slot := fmt.Sprintf("%s%s-%x-", latestSpeechPrefix, provider, sha256.Sum256(scope))
	response, _ := json.Marshal([]string{session, fingerprint})
	stem := fmt.Sprintf("%s%x-", slot, sha256.Sum256(response))
	key := filepath.Join(dir, slot)
	for {
		speechCacheMu.Lock()
		if active := speechCacheActive[key]; active != nil {
			speechCacheMu.Unlock()
			select {
			case <-active:
				continue
			case <-ctx.Done():
				return failure("voice_failed", nil)
			}
		}
		if paths := readCachedSpeech(dir, stem, time.Now()); len(paths) > 0 {
			speechCacheMu.Unlock()
			return event{"ok": true, "audio_paths": paths}
		}
		done := make(chan struct{})
		speechCacheActive[key] = done
		speechCacheMu.Unlock()
		defer func() {
			speechCacheMu.Lock()
			delete(speechCacheActive, key)
			close(done)
			speechCacheMu.Unlock()
		}()
		break
	}

	result := generate()
	if paths, ok := result["audio_paths"].([]string); result["ok"] == true && ok && len(paths) > 0 {
		removeSpeechFiles(dir, slot)
		storeCachedSpeech(dir, stem, paths)
	}
	return result
}

func maintainSpeechCache(dir string) {
	if dir == "" {
		return
	}
	speechCacheMu.Lock()
	defer speechCacheMu.Unlock()
	now := time.Now()
	if now.Sub(speechCacheLastSweep[dir]) < time.Hour {
		return
	}
	speechCacheLastSweep[dir] = now

	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "fedlite-voice-import-") ||
			strings.HasPrefix(name, speechCachePrefix) && !strings.HasPrefix(name, latestSpeechPrefix) {
			_ = os.Remove(filepath.Join(dir, name))
		} else if strings.HasPrefix(name, latestSpeechPrefix) {
			if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) >= speechCacheTTL {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

func removeSpeechFiles(dir, stem string) {
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), stem) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func readCachedSpeech(dir, stem string, now time.Time) []string {
	manifest := filepath.Join(dir, stem+"index")
	info, err := os.Lstat(manifest)
	if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) >= speechCacheTTL || info.Size() > 32768 {
		return nil
	}
	raw, err := os.ReadFile(manifest)
	var names []string
	if err != nil || json.Unmarshal(raw, &names) != nil {
		return nil
	}
	var paths []string
	for _, name := range names {
		path, err := linkCachedClip(dir, stem, name)
		if err != nil {
			for _, playback := range paths {
				_ = os.Remove(playback)
			}
			return nil
		}
		paths = append(paths, path)
	}
	return paths
}

// A playback path survives eviction of the cached reply until the player deletes it.
func linkCachedClip(dir, stem, name string) (string, error) {
	if filepath.Base(name) != name || !strings.HasPrefix(name, stem) || filepath.Ext(name) != ".wav" {
		return "", os.ErrInvalid
	}
	source := filepath.Join(dir, name)
	if info, err := os.Lstat(source); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", os.ErrInvalid
	}
	file, err := os.CreateTemp(dir, "fedlite-voice-play-*.wav")
	if err != nil {
		return "", err
	}
	path := file.Name()
	_ = file.Close()
	if err := os.Remove(path); err != nil {
		return "", err
	}
	return path, os.Link(source, path)
}

func storeCachedSpeech(dir, stem string, paths []string) {
	var names []string
	for index, path := range paths {
		name := fmt.Sprintf("%s%d.wav", stem, index)
		if err := os.Link(path, filepath.Join(dir, name)); err != nil {
			removeSpeechFiles(dir, stem)
			return
		}
		names = append(names, name)
	}
	raw, _ := json.Marshal(names)
	if err := os.WriteFile(filepath.Join(dir, stem+"index"), raw, 0600); err != nil {
		removeSpeechFiles(dir, stem)
	}
}
