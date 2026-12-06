package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const maxDiffFileBytes = 40 << 10

type fileChange struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type workspaceFile struct {
	text    string
	size    int64
	changed time.Time
}

func readDiffFile(root *os.Root, name string) (workspaceFile, bool) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxDiffFileBytes {
		return workspaceFile{}, false
	}
	file, err := root.Open(name)
	if err != nil {
		return workspaceFile{}, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxDiffFileBytes+1))
	if err != nil || len(data) > maxDiffFileBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return workspaceFile{}, false
	}
	return workspaceFile{text: string(data), size: info.Size(), changed: info.ModTime()}, true
}

func editableDiffText(workspace, path string) string {
	if filepath.IsAbs(path) {
		path, _ = filepath.Rel(workspace, path)
	}
	if !filepath.IsLocal(path) {
		return ""
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return ""
	}
	defer root.Close()
	file, _ := readDiffFile(root, path)
	return file.text
}

func snapshotWorkspace(workspace string, previous map[string]workspaceFile) map[string]workspaceFile {
	files := make(map[string]workspaceFile)
	if workspace == "" {
		return files
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return files
	}
	defer root.Close()
	visited, bytesRead := 0, 0
	_ = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == "." {
			return nil
		}
		visited++
		if visited > 1500 || len(files) >= 200 || bytesRead > 2<<20 {
			return fs.SkipAll
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			switch name {
			case "node_modules", "vendor", "__pycache__", "build", "dist":
				return fs.SkipDir
			}
			return nil
		}
		if previousFile, exists := previous[path]; exists {
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() &&
				info.ModTime() == previousFile.changed && info.Size() == previousFile.size {
				files[path] = previousFile
				bytesRead += len(previousFile.text)
				return nil
			}
		}
		file, ok := readDiffFile(root, path)
		if ok {
			files[path] = file
			bytesRead += len(file.text)
		}
		return nil
	})
	return files
}

func compareWorkspace(before, after map[string]workspaceFile) []fileChange {
	paths := make(map[string]bool, len(before)+len(after))
	for path := range before {
		paths[path] = true
	}
	for path := range after {
		paths[path] = true
	}
	changes := make([]fileChange, 0)
	for path := range paths {
		old, new := before[path].text, after[path].text
		if old != new {
			changes = append(changes, fileChange{Path: path, Before: old, After: new})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes[:min(len(changes), 12)]
}

// Watch a bounded workspace snapshot while a terminal is active. The results
// represent changes in the workspace during that interval.
func watchWorkspace(ctx context.Context, workspace string, emit func([]fileChange)) func() {
	before := snapshotWorkspace(workspace, nil)
	current := before
	done := make(chan struct{})
	stop := make(chan struct{})
	previous := ""
	sample := func() {
		current = snapshotWorkspace(workspace, current)
		changes := compareWorkspace(before, current)
		var signature strings.Builder
		for _, change := range changes {
			signature.WriteString(change.Path)
			signature.WriteByte(0)
			signature.WriteString(change.After)
			signature.WriteByte(0)
		}
		if signature.String() != previous {
			previous = signature.String()
			emit(changes)
		}
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sample()
			case <-stop:
				sample()
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}
