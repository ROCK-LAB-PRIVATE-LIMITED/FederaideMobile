package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/fedvoice"
)

func elevenLabsReferenceIndex(dir, team, agent string) string {
	scope, _ := json.Marshal([]string{"elevenlabs-reference", team, agent})
	return filepath.Join(dir, fmt.Sprintf("%s%x-reference", speechCachePrefix, sha256.Sum256(scope)))
}

// Keep only a pointer to the latest audio. The speech cache owns the WAV and
// its expiry, so repeated use or switching providers does not grow the cache.
func rememberElevenLabsReference(team, agent, path string) {
	dir := os.Getenv("CACHE_DIR")
	name := filepath.Base(path)
	if dir == "" || filepath.Dir(path) != dir || !strings.HasPrefix(name, speechCachePrefix) || filepath.Ext(name) != ".wav" {
		return
	}
	temp, err := os.CreateTemp(dir, speechCachePrefix+"reference-*")
	if err != nil {
		return
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(name)
	if closeErr := temp.Close(); err == nil && closeErr == nil {
		_ = os.Rename(temp.Name(), elevenLabsReferenceIndex(dir, team, agent))
	}
}

func latestElevenLabsWAV(team, agent string) string {
	dir := os.Getenv("CACHE_DIR")
	if dir == "" {
		return ""
	}
	index := elevenLabsReferenceIndex(dir, team, agent)
	info, err := os.Lstat(index)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 255 || time.Since(info.ModTime()) >= speechCacheTTL {
		return ""
	}
	raw, err := os.ReadFile(index)
	name := string(raw)
	if err != nil || filepath.Base(name) != name || !strings.HasPrefix(name, speechCachePrefix) ||
		filepath.Ext(name) != ".wav" {
		return ""
	}
	path := filepath.Join(dir, name)
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 44 || time.Since(info.ModTime()) >= speechCacheTTL {
		return ""
	}
	return path
}

func readElevenLabsReference(path string) ([]byte, error) {
	const limit = 2 << 20
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	sample := make([]byte, limit)
	n, err := file.ReadAt(sample, 0)
	if n < limit || err != nil {
		return fedvoice.ReadVoiceSample(bytes.NewReader(sample[:n]))
	}
	// Complete shorter clips are imported unchanged. Keep whole sample frames
	// from the opening of longer PCM WAVs and repair the RIFF and data sizes.
	var blockAlign int
	for offset := 12; offset+8 <= n; {
		start := offset + 8
		length := int(binary.LittleEndian.Uint32(sample[offset+4 : start]))
		if string(sample[offset:offset+4]) == "data" && blockAlign > 0 {
			if length <= n-start {
				return fedvoice.ReadVoiceSample(bytes.NewReader(sample))
			}
			length = (n - start) / blockAlign * blockAlign
			end := start + length
			binary.LittleEndian.PutUint32(sample[4:8], uint32(end-8))
			binary.LittleEndian.PutUint32(sample[offset+4:start], uint32(length))
			return fedvoice.ReadVoiceSample(bytes.NewReader(sample[:end]))
		}
		if length < 0 || length > n-start {
			break
		}
		if string(sample[offset:offset+4]) == "fmt " && length >= 16 &&
			binary.LittleEndian.Uint16(sample[start:start+2]) == 1 {
			blockAlign = int(binary.LittleEndian.Uint16(sample[start+12 : start+14]))
		}
		offset = start + length + length%2
	}
	return nil, fmt.Errorf("cached speech has no PCM audio data")
}
