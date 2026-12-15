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
	"slices"
	"sort"
	"strings"

	"github.com/rock-lab/fedlite/internal/config"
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
		current, _ := filepath.Glob(filepath.Join(cache, "fedlite-shares", "export-*"))
		files = append(append(files, exports...), current...)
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
		secrets, err := b.engine.Keystore.ManagedSecretFilter(b.engine.Paths.TeamDir())
		if err != nil {
			return failure("share_file_failed", nil)
		}
		info, err := root.Stat(path)
		if err != nil {
			return failure("share_file_failed", err)
		}
		if info.IsDir() {
			return zipWorkspaceFolder(root, path, secrets)
		}
		if !info.Mode().IsRegular() {
			return failure("share_file_failed", nil)
		}
		return stageWorkspaceFile(root, path, os.Getenv("CACHE_DIR"), secrets)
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

func stageWorkspaceFile(root *os.Root, path, cache string, secrets config.SecretFilter) event {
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
	dir, err := newShareDirectory(cache)
	if err != nil {
		return failure("share_file_failed", err)
	}
	name := safeExportPath(secrets, filepath.Base(path))
	destination := filepath.Join(dir, name)
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.RemoveAll(dir)
		return failure("share_file_failed", err)
	}
	copyErr := secrets.CopyRedactedFile(output, input, strings.EqualFold(filepath.Ext(path), ".json"))
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.RemoveAll(dir)
		return failure("share_file_failed", errors.Join(copyErr, closeErr))
	}
	return event{"ok": true, "path": destination, "filename": name, "mime_type": mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))}
}

func zipWorkspaceFolder(root *os.Root, path string, secrets config.SecretFilter) event {
	if filepath.Clean(path) == "." {
		return zipWorkspaceSelection(root, []string{"."}, ".", "workspace.zip", secrets)
	}
	return zipWorkspaceSelection(root, []string{path}, filepath.Dir(path), filepath.Base(path)+".zip", secrets)
}

func newShareDirectory(cache string) (string, error) {
	if cache == "" {
		return "", os.ErrInvalid
	}
	directory := filepath.Join(cache, "fedlite-shares")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(directory, "export-")
}

func zipWorkspaceSelection(root *os.Root, paths []string, base, filename string, secrets config.SecretFilter) event {
	directory, err := newShareDirectory(os.Getenv("CACHE_DIR"))
	if err != nil {
		return failure("share_file_failed", err)
	}
	filename = safeExportPath(secrets, filename)
	path := filepath.Join(directory, filename)
	output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		err = errors.Join(writeWorkspaceZip(root, paths, base, output, secrets), output.Close())
	}
	if err != nil {
		_ = os.RemoveAll(directory)
		return failure("share_file_failed", err)
	}
	return event{"ok": true, "path": path, "filename": filename, "mime_type": "application/zip"}
}

func writeWorkspaceZip(root *os.Root, paths []string, base string, archive io.Writer, secrets config.SecretFilter) error {
	writer := zip.NewWriter(archive)
	seen := make(map[string]bool)
	add := func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if slices.Contains(paths, name) {
				return os.ErrInvalid
			}
			return nil
		}
		relative, err := filepath.Rel(base, name)
		if err != nil {
			return err
		}
		zipName := safeExportPath(secrets, filepath.ToSlash(relative))
		if seen[zipName] {
			return os.ErrInvalid
		}
		seen[zipName] = true
		if entry.IsDir() {
			if zipName == "." {
				return nil
			}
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
		return secrets.CopyRedactedFile(destination, source, strings.EqualFold(filepath.Ext(name), ".json"))
	}
	for _, path := range paths {
		if err := fs.WalkDir(root.FS(), filepath.ToSlash(path), add); err != nil {
			return errors.Join(err, writer.Close())
		}
	}
	return writer.Close()
}

func safeExportPath(secrets config.SecretFilter, path string) string {
	clean := secrets.Redact(path)
	if clean != "." && !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "redacted"
	}
	return clean
}
