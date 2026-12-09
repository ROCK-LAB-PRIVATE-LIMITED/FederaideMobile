package main

import (
	"archive/zip"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (b *bridge) workspace(req request) event {
	workspace := b.engine.Paths.WorkspaceDir()
	if req.Action == "clear_workspace_cache" {
		cache := os.Getenv("CACHE_DIR")
		if cache == "" {
			return failure("workspace_failed", nil)
		}
		files, _ := filepath.Glob(filepath.Join(cache, "fedlite-share-*.zip"))
		exports, _ := filepath.Glob(filepath.Join(cache, "fedlite-export-*"))
		files = append(files, exports...)
		count := 0
		for _, file := range files {
			if err := os.RemoveAll(file); err == nil {
				count++
			}
		}
		return event{"ok": true, "count": count}
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return failure("workspace_failed", err)
	}
	defer root.Close()

	path := req.Path
	if path == "" {
		path = "."
	}
	if !filepath.IsLocal(path) {
		return failure("invalid_workspace", nil)
	}
	switch req.Action {
	case "list_workspace":
		dir, err := root.Open(path)
		if err != nil {
			return failure("workspace_failed", err)
		}
		defer dir.Close()
		items, err := dir.ReadDir(-1)
		if err != nil {
			return failure("workspace_failed", err)
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].IsDir() != items[j].IsDir() {
				return items[i].IsDir()
			}
			return strings.ToLower(items[i].Name()) < strings.ToLower(items[j].Name())
		})
		result := make([]event, 0, len(items))
		for _, item := range items {
			entry := event{"name": item.Name(), "is_dir": item.IsDir(), "size": 0}
			if !item.IsDir() {
				if info, err := item.Info(); err == nil {
					entry["size"] = info.Size()
				}
			}
			result = append(result, entry)
		}
		return event{"ok": true, "items": result, "current_path": req.Path}
	case "delete_workspace_item":
		if filepath.Clean(path) == "." {
			return failure("invalid_workspace", nil)
		}
		if err := root.RemoveAll(path); err != nil {
			return failure("workspace_failed", err)
		}
	case "prepare_share":
		info, err := root.Stat(path)
		if err != nil {
			return failure("share_file_failed", err)
		}
		if info.IsDir() {
			return zipWorkspaceFolder(root, path)
		}
		if !info.Mode().IsRegular() {
			return failure("share_file_failed", nil)
		}
		return stageWorkspaceFile(root, path, os.Getenv("CACHE_DIR"))
	case "save_attachment", "import_shared_file":
		name := req.Filename
		if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || strings.ContainsAny(name, "\\\r\n") {
			return failure("attachment_failed", nil)
		}
		var input io.Reader
		if req.Action == "import_shared_file" {
			cache := os.Getenv("CACHE_DIR")
			if cache == "" {
				return failure("attachment_failed", nil)
			}
			cacheRoot, err := os.OpenRoot(cache)
			if err != nil {
				return failure("attachment_failed", err)
			}
			defer cacheRoot.Close()
			cachedFile, err := cacheRoot.Open(req.SourcePath)
			if err != nil {
				return failure("attachment_failed", err)
			}
			defer cachedFile.Close()
			if info, err := cachedFile.Stat(); err != nil || !info.Mode().IsRegular() {
				return failure("attachment_failed", err)
			}
			input = cachedFile
		} else {
			data := req.Data
			if strings.HasPrefix(data, "data:") {
				_, data, _ = strings.Cut(data, ",")
			}
			input = base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
		}
		target, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return failure("attachment_failed", err)
		}
		_, copyErr := io.Copy(target, input)
		closeErr := target.Close()
		if copyErr != nil || closeErr != nil {
			_ = root.Remove(name)
			if copyErr != nil {
				return failure("attachment_failed", copyErr)
			}
			return failure("attachment_failed", closeErr)
		}
		return event{"ok": true, "filename": name}
	}
	return event{"ok": true}
}

func stageWorkspaceFile(root *os.Root, path, cache string) event {
	if cache == "" {
		return failure("share_file_failed", nil)
	}
	input, err := root.Open(path)
	if err != nil {
		return failure("share_file_failed", err)
	}
	defer input.Close()
	if info, err := input.Stat(); err != nil || !info.Mode().IsRegular() {
		return failure("share_file_failed", err)
	}
	dir, err := os.MkdirTemp(cache, "fedlite-export-")
	if err != nil {
		return failure("share_file_failed", err)
	}
	name := filepath.Base(path)
	destination := filepath.Join(dir, name)
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.RemoveAll(dir)
		return failure("share_file_failed", err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.RemoveAll(dir)
		return failure("share_file_failed", errors.Join(copyErr, closeErr))
	}
	return event{"ok": true, "path": destination, "filename": name, "mime_type": mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))}
}

func zipWorkspaceFolder(root *os.Root, path string) event {
	return zipWorkspaceSelection(root, []string{path}, filepath.Dir(path), filepath.Base(path)+".zip")
}

func zipWorkspaceSelection(root *os.Root, paths []string, base, filename string) event {
	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		return failure("share_file_failed", nil)
	}
	archive, err := os.CreateTemp(cache, "fedlite-share-*.zip")
	if err != nil {
		return failure("share_file_failed", err)
	}
	defer archive.Close()
	writer := zip.NewWriter(archive)
	add := func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&os.ModeSymlink != 0 {
			return err
		}
		relative, err := filepath.Rel(base, name)
		if err != nil {
			return err
		}
		zipName := filepath.ToSlash(relative)
		if entry.IsDir() {
			_, err = writer.Create(zipName + "/")
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		source, err := root.Open(name)
		if err != nil {
			return err
		}
		defer source.Close()
		destination, err := writer.Create(zipName)
		if err != nil {
			return err
		}
		_, err = io.Copy(destination, source)
		return err
	}
	var walkErr error
	for _, path := range paths {
		if walkErr = fs.WalkDir(root.FS(), filepath.ToSlash(path), add); walkErr != nil {
			break
		}
	}
	zipErr := writer.Close()
	closeErr := archive.Close()
	for _, err := range []error{walkErr, zipErr, closeErr} {
		if err != nil {
			_ = os.Remove(archive.Name())
			return failure("share_file_failed", err)
		}
	}
	return event{"ok": true, "path": archive.Name(), "filename": filename, "mime_type": "application/zip"}
}
