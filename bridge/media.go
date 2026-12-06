package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/rock-lab/fedlite/internal/config"
)

const chatImageLimit = 12 << 20

func chatMediaPath(workspace, path string, allowCache bool) (string, error) {
	if path == "" || strings.ContainsAny(path, "\x00\r\n") {
		return "", os.ErrInvalid
	}
	if !filepath.IsAbs(path) {
		if !filepath.IsLocal(path) {
			return "", os.ErrInvalid
		}
		path = filepath.Join(workspace, path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	roots := []string{workspace}
	if allowCache {
		roots = append(roots, filepath.Join(config.SysDir(), "pdf_pages"), filepath.Join(config.SysDir(), "image_pages"))
	}
	for _, directory := range roots {
		root, err := filepath.EvalSymlinks(directory)
		if err != nil {
			continue
		}
		relative, err := filepath.Rel(root, resolved)
		if err == nil && filepath.IsLocal(relative) && relative != "." {
			return resolved, nil
		}
	}
	return "", os.ErrPermission
}

func (b *bridge) chatMedia(req request) event {
	fail := func(err error) event {
		result := failure("chat_media_failed", err)
		result["value"] = req.Value
		return result
	}
	workspace := b.engine.Paths.WorkspaceDir()
	if req.Workspace != "" && workspace != req.Workspace {
		return fail(os.ErrPermission)
	}
	sharing := req.Operation == "share_display" || req.Operation == "share_pdf"
	display := req.Operation == "display_image" || req.Operation == "display_pdf" || req.Operation == "share_display"
	pdf := req.Operation == "pdf" || req.Operation == "display_pdf" || req.Operation == "share_pdf"
	var path string
	var err error
	if display {
		if !displayMediaID.MatchString(req.Path) || (!sharing && pdf != strings.HasSuffix(req.Path, ".pdf")) {
			return fail(os.ErrInvalid)
		}
		path, err = chatMediaPath(displayMediaDir(workspace), req.Path, false)
	} else {
		path, err = chatMediaPath(workspace, req.Path, !pdf)
	}
	if err != nil {
		return fail(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fail(err)
	}
	if !info.Mode().IsRegular() {
		return fail(os.ErrInvalid)
	}
	if sharing {
		if !display && !strings.EqualFold(filepath.Ext(path), ".pdf") {
			return fail(os.ErrInvalid)
		}
		root, err := os.OpenRoot(filepath.Dir(path))
		if err != nil {
			return fail(err)
		}
		defer root.Close()
		export := stageWorkspaceFile(root, filepath.Base(path), os.Getenv("CACHE_DIR"))
		export["value"] = req.Value
		if export["ok"] == true {
			export["share_path"] = export["path"]
			if strings.EqualFold(filepath.Ext(path), ".pdf") {
				export["pdf_path"], export["page"] = path, req.Page
			}
		}
		return export
	}
	if pdf {
		if !strings.EqualFold(filepath.Ext(path), ".pdf") || req.Page < 0 {
			return fail(os.ErrInvalid)
		}
		return event{"ok": true, "value": req.Value, "pdf_path": path, "page": req.Page}
	}

	limit := chatImageLimit
	if display {
		limit = displayMediaLimit
	}
	if info.Size() > int64(limit) {
		return fail(os.ErrInvalid)
	}
	file, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil || len(data) > limit {
		return fail(err)
	}
	mediaType := http.DetectContentType(data)
	if len(data) >= 12 && string(data[4:8]) == "ftyp" &&
		(string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		mediaType = "image/avif"
	}
	if display && filepath.Ext(path) == ".svg" && displayMediaExtension(data) == ".svg" {
		mediaType = "image/svg+xml"
	}
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/avif", "image/svg+xml":
		return event{"ok": true, "value": req.Value, "data": "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)}
	default:
		return fail(os.ErrInvalid)
	}
}
