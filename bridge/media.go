package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-pdfkit/reader"
	"github.com/go-pdfkit/render"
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
	pdf := req.Operation == "pdf" || req.Operation == "pdf_fallback"
	path, err := chatMediaPath(workspace, req.Path, !pdf)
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
	if pdf {
		if !strings.EqualFold(filepath.Ext(path), ".pdf") || req.Page < 0 {
			return fail(os.ErrInvalid)
		}
		if req.Operation == "pdf_fallback" {
			result, err := renderPreviewPDFPage(path, req.Page)
			if err != nil {
				return fail(err)
			}
			result["value"] = req.Value
			return result
		}
		return event{"ok": true, "value": req.Value, "pdf_path": path, "page": req.Page}
	}

	if info.Size() > chatImageLimit {
		return fail(os.ErrInvalid)
	}
	file, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, chatImageLimit+1))
	if err != nil || len(data) > chatImageLimit {
		return fail(err)
	}
	mediaType := http.DetectContentType(data)
	if len(data) >= 12 && string(data[4:8]) == "ftyp" &&
		(string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		mediaType = "image/avif"
	}
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/avif":
		return event{"ok": true, "value": req.Value, "data": "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)}
	default:
		return fail(os.ErrInvalid)
	}
}

// Android's renderer handles the common case. Reuse Fedlite's PDF libraries
// for documents Android rejects, with a bounded preview resolution.
func renderPreviewPDFPage(path string, index int) (_ event, retErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			retErr = fmt.Errorf("PDF renderer: %v", recovered)
		}
	}()
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 64 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("fallback PDF exceeds %d MiB", limit>>20)
	}
	doc, err := reader.Open(data)
	if err != nil {
		return nil, err
	}
	total := doc.PageCount()
	if index < 0 || index >= total {
		return nil, fmt.Errorf("page %d is outside the document's %d pages", index+1, total)
	}
	page, err := render.Page(doc, index+1, render.Options{DPI: 100, MaxPixels: 2_000_000, MaxDuration: 15 * time.Second})
	if err != nil {
		return nil, err
	}
	pixels := page.ToNRGBA()
	var image bytes.Buffer
	if err := jpeg.Encode(&image, pixels, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return event{"ok": true, "total": total, "width": pixels.Bounds().Dx(), "height": pixels.Bounds().Dy(),
		"data": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(image.Bytes())}, nil
}
