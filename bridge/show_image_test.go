package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/tools"
)

func TestMobileDisplayStagesAndSharesWorkspaceMedia(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CACHE_DIR", t.TempDir())
	dir := t.TempDir()
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image #1.png"), pngData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	source := base64.StdEncoding.EncodeToString(pngData.Bytes())
	pathID, err := prepareMobileDisplay(t.Context(), dir, displayImageArgs{Path: "image #1.png"})
	if err != nil {
		t.Fatal(err)
	}
	base64ID, err := prepareMobileDisplay(t.Context(), dir, displayImageArgs{Base64: "data:image/png;base64," + source})
	if err != nil || pathID != base64ID {
		t.Fatalf("base64 display: %q, %v", base64ID, err)
	}
	b := bridge{engine: &orchestrator.Orchestrator{Paths: config.NewPaths(dir)}}
	preview := b.chatMedia(request{Workspace: dir, Operation: "display_image", Path: pathID})
	if preview["ok"] != true || preview["data"] != "data:image/png;base64,"+source {
		t.Fatalf("image preview: %v", preview)
	}
	sharing := b.chatMedia(request{Workspace: dir, Operation: "share_display", Path: pathID})
	if sharing["ok"] != true || sharing["mime_type"] != "image/png" {
		t.Fatalf("image sharing: %v", sharing)
	}
	if external := b.chatMedia(request{Workspace: t.TempDir(), Operation: "display_image", Path: pathID}); external["ok"] == true {
		t.Fatal("another workspace accessed a display asset")
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "other.png"), filepath.Join(dir, "outside.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareMobileDisplay(t.Context(), dir, displayImageArgs{Path: "outside.png"}); err == nil {
		t.Fatal("workspace escape accepted")
	}
	tools.RenderMarkdownToPDF(t.Context(), dir, "# Example", "", "example.pdf", "", nil, nil)
	pdfID, err := prepareMobileDisplay(t.Context(), dir, displayImageArgs{Path: "example.pdf"})
	if err != nil || !strings.HasSuffix(pdfID, ".pdf") {
		t.Fatalf("PDF display: %q, %v", pdfID, err)
	}
	if preview := b.chatMedia(request{Workspace: dir, Operation: "display_pdf", Path: pdfID}); preview["ok"] != true || preview["pdf_path"] == nil {
		t.Fatalf("PDF preview route: %v", preview)
	}
	if sharing := b.chatMedia(request{Workspace: dir, Operation: "share_pdf", Path: "example.pdf"}); sharing["ok"] != true || sharing["mime_type"] != "application/pdf" {
		t.Fatalf("rendered PDF sharing: %v", sharing)
	}
}

func TestMobileDisplayRejectsLegacyInlineCommand(t *testing.T) {
	dir := t.TempDir()
	const command = "touch generated.png"
	for _, args := range []displayImageArgs{
		{Command: command},
		{Command: command, Path: "generated.png"},
		{Command: command, Base64: "fixture"},
	} {
		if _, err := prepareMobileDisplay(t.Context(), dir, args); err == nil || !strings.Contains(err.Error(), "terminal tool first") {
			t.Fatalf("expected guidance for a legacy command, got %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "generated.png")); !os.IsNotExist(err) {
		t.Fatalf("display processing created a file: %v", err)
	}
}

func TestDisplayPipeStagesWrappedBase64AndEmitsOnlyPreviewMarker(t *testing.T) {
	t.Setenv("CACHE_DIR", t.TempDir())
	dir := t.TempDir()
	var imageBytes, output bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(imageBytes.Bytes())
	wrapped := "\n" + encoded[:32] + "\r\n" + encoded[32:] + "\n"
	if err := runDisplayPipe(t.Context(), dir, strings.NewReader(wrapped), &output); err != nil {
		t.Fatal(err)
	}
	id, err := prepareMobileDisplay(t.Context(), dir, displayImageArgs{Base64: encoded})
	if err != nil || output.String() != displayMarker(id)+"\n" {
		t.Fatalf("expected just the preview marker, got %q (%v)", output.String(), err)
	}
	if err := runDisplayPipe(t.Context(), dir, strings.NewReader("not base64!"), &output); err == nil {
		t.Fatal("invalid stdin accepted")
	}
}
