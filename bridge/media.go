package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/tools"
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
	if req.Operation == "font" {
		if strings.HasPrefix(req.Path, "@fonts/") {
			workspace = fontLibrary()
			req.Path = strings.TrimPrefix(req.Path, "@fonts/")
			if !filepath.IsLocal(req.Path) || filepath.Base(req.Path) != req.Path {
				return fail(os.ErrInvalid)
			}
		}
		path, err := chatMediaPath(workspace, req.Path, false)
		if err != nil {
			return fail(err)
		}
		data, err := readDisplayFile(filepath.Dir(path), filepath.Base(path))
		if err != nil {
			return fail(err)
		}
		mimeType := ""
		switch {
		case bytes.HasPrefix(data, []byte("wOFF")):
			mimeType = "font/woff"
		case bytes.HasPrefix(data, []byte("wOF2")):
			mimeType = "font/woff2"
		case bytes.HasPrefix(data, []byte("OTTO")):
			mimeType = "font/otf"
		case bytes.HasPrefix(data, []byte{0, 1, 0, 0}):
			mimeType = "font/ttf"
		}
		if mimeType == "" {
			return fail(os.ErrInvalid)
		}
		return event{"ok": true, "value": req.Value, "data": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)}
	}
	recoverPDF := req.Operation == "pdf_recovery" || req.Operation == "display_pdf_recovery"
	sharing := req.Operation == "share_display" || req.Operation == "share_pdf"
	display := req.Operation == "display_image" || req.Operation == "display_pdf" || req.Operation == "display_pdf_recovery" || req.Operation == "share_display"
	pdf := req.Operation == "pdf" || req.Operation == "display_pdf" || req.Operation == "share_pdf" || recoverPDF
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
		secrets, err := b.engine.Keystore.ManagedSecretFilter(b.engine.Paths.TeamDir())
		if err != nil {
			return fail(err)
		}
		export := stageWorkspaceFile(root, filepath.Base(path), os.Getenv("CACHE_DIR"), secrets)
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
		if recoverPDF {
			ctx, cancel := context.WithTimeout(b.ctx, 35*time.Second)
			defer cancel()
			result, err := recoverPDFPreview(ctx, path, req.Page)
			if err != nil {
				return fail(err)
			}
			result["value"] = req.Value
			return result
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

var pdfPreviewPageCount = regexp.MustCompile(`of ([0-9]+) rendered as PNG\)`)

// Reuse Fedlite's read renderer in the bridge process when the native
// renderers are unavailable. Only its app-owned PNG output is returned.
func recoverPDFPreview(ctx context.Context, source string, index int) (event, error) {
	info, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	if info.Size() > 40<<20 || index < 0 || index >= 1<<20 {
		return nil, os.ErrInvalid
	}
	result := tools.ReadPath(ctx, filepath.Dir(source), filepath.Base(source), 0, 0, index+1, index+1, nil)
	count := pdfPreviewPageCount.FindStringSubmatch(result)
	_, file, found := strings.Cut(result, "\n[Attached Image: ")
	if !found || len(count) != 2 {
		return nil, fmt.Errorf("PDF preview: %s", result)
	}
	file, _, _ = strings.Cut(file, "]")
	file, err = chatMediaPath(filepath.Join(config.SysDir(), "pdf_pages"), file, false)
	if err != nil {
		return nil, err
	}
	data, err := readDisplayFile(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return nil, err
	}
	dimensions, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	total, err := strconv.Atoi(count[1])
	if err != nil || total <= index {
		return nil, os.ErrInvalid
	}
	return event{"ok": true, "total": total, "width": dimensions.Width, "height": dimensions.Height,
		"data": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}, nil
}
