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

var speechCacheMu sync.Mutex
var speechCacheActive = map[string]chan struct{}{}
var speechCacheLastSweep time.Time

func cachedSpeech(ctx context.Context, team, session, agent, text string, generate func() event) event {
	dir := os.Getenv("CACHE_DIR")
	if dir == "" {
		return generate()
	}
	scope, _ := json.Marshal([]string{team, session, agent, text})
	stem := fmt.Sprintf("%s%x-", speechCachePrefix, sha256.Sum256(scope))
	for {
		speechCacheMu.Lock()
		now := time.Now()
		if now.Sub(speechCacheLastSweep) >= time.Hour {
			speechCacheLastSweep = now
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), speechCachePrefix) {
					continue
				}
				if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) >= speechCacheTTL {
					_ = os.Remove(filepath.Join(dir, entry.Name()))
				}
			}
		}
		if active := speechCacheActive[stem]; active != nil {
			speechCacheMu.Unlock()
			select {
			case <-active:
				continue
			case <-ctx.Done():
				return failure("voice_failed", nil)
			}
		}
		if paths := readCachedSpeech(dir, stem, now); len(paths) > 0 {
			speechCacheMu.Unlock()
			return event{"ok": true, "audio_paths": paths}
		}
		done := make(chan struct{})
		speechCacheActive[stem] = done
		speechCacheMu.Unlock()
		defer func() {
			speechCacheMu.Lock()
			delete(speechCacheActive, stem)
			close(done)
			speechCacheMu.Unlock()
		}()
		break
	}

	result := generate()
	if paths, ok := result["audio_paths"].([]string); result["ok"] == true && ok && len(paths) > 0 {
		result["audio_paths"] = storeCachedSpeech(dir, stem, paths)
	}
	return result
}

func readCachedSpeech(dir, stem string, now time.Time) []string {
	manifest := filepath.Join(dir, stem+"index")
	info, err := os.Lstat(manifest)
	if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) >= speechCacheTTL || info.Size() > 4096 {
		return nil
	}
	raw, err := os.ReadFile(manifest)
	var names []string
	if err != nil || json.Unmarshal(raw, &names) != nil {
		return nil
	}
	var paths []string
	for _, name := range names {
		if filepath.Base(name) != name || !strings.HasPrefix(name, stem) {
			return nil
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil
		}
		paths = append(paths, path)
	}
	return paths
}

func storeCachedSpeech(dir, stem string, tempPaths []string) []string {
	names := make([]string, 0, len(tempPaths))
	paths := append([]string(nil), tempPaths...)
	for i, temp := range tempPaths {
		name := stem + strings.TrimPrefix(filepath.Base(temp), "fedlite-voice-play-")
		path := filepath.Join(dir, name)
		if os.Rename(temp, path) != nil {
			return paths
		}
		names = append(names, name)
		paths[i] = path
	}
	raw, _ := json.Marshal(names)
	// Readers in this process wait for the writer, and an interrupted manifest
	// is rejected by the reader after the next launch.
	_ = os.WriteFile(filepath.Join(dir, stem+"index"), raw, 0600)
	return paths
}
