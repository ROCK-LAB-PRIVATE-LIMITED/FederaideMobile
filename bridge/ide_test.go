package main

import (
	"archive/zip"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestIDECopySelectionLargeText(t *testing.T) {
	workspace := t.TempDir()
	b := &bridge{ctx: t.Context()}
	var paths []string
	var want strings.Builder
	for i := 0; i < 65; i++ {
		name := fmt.Sprintf("%02d.txt", i)
		text := strings.Repeat("x", 32768) + name
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, name)
		if i > 0 {
			want.WriteString("\n\n")
		}
		fmt.Fprintf(&want, "--- %s ---\n%s", name, text)
	}
	got := b.ideCopySelection(workspace, paths)
	if got["ok"] != true || got["limited"] != false || got["text"] != want.String() {
		t.Fatal("incomplete copy", got["error"])
	}
	for _, bad := range [][]string{nil, {"../outside.txt"}} {
		if b.ideCopySelection(workspace, bad)["ok"] == true {
			t.Fatal("accepted invalid selection", bad)
		}
	}
}

func TestIDEMixedSelectionShareCopyAndCut(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("CACHE_DIR", t.TempDir())
	for _, dir := range []string{"src/folder/child", "copy", "move"} {
		if err := os.MkdirAll(filepath.Join(workspace, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"src/run.sh", "src/folder/child/notes.txt"} {
		if err := os.WriteFile(filepath.Join(workspace, path), []byte(path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	selection := []string{"src/folder", "src/folder/child/notes.txt", "src/run.sh"}
	share := shareIDESelection(workspace, selection, config.SecretFilter{})
	if share["ok"] != true {
		t.Fatalf("share selection: %v", share)
	}
	archive, err := zip.OpenReader(share["path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"src/folder/", "src/folder/child/", "src/folder/child/notes.txt", "src/run.sh"}) {
		t.Fatalf("unexpected archive contents %v", names)
	}

	for _, test := range []struct {
		directory, operation, code string
	}{
		{"src/folder/child", "copy", "ide_transfer_inside_source"},
		{"copy", "copy", ""},
		{"copy", "cut", "ide_transfer_exists"},
		{"move", "cut", ""},
	} {
		result := pasteIDESelection(t.Context(), workspace, test.directory, selection, test.operation)
		if test.code == "" && result["ok"] != true || test.code != "" && result["code"] != test.code {
			t.Fatalf("paste %+v: %v", test, result)
		}
	}
	for _, dir := range []string{"copy", "move"} {
		for _, path := range []string{"run.sh", "folder/child/notes.txt"} {
			data, err := os.ReadFile(filepath.Join(workspace, dir, path))
			if err != nil || string(data) != "src/"+path {
				t.Fatalf("unexpected file %s/%s: %q (%v)", dir, path, data, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(workspace, "src/run.sh")); !os.IsNotExist(err) {
		t.Fatalf("cut left the original behind: %v", err)
	}
}

func TestIDEFileSaveUsesRevision(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	path := "notes.csv"
	original := "a,\"b,c\"\r\n"
	if err := saveIDEFile(root, path, original, ""); err != nil {
		t.Fatal(err)
	}
	if err := saveIDEFile(root, path, "second tab", ""); !errors.Is(err, errIDEConflict) {
		t.Fatalf("create should refuse to overwrite, got %v", err)
	}
	saved, _, err := readIDEFile(root, path)
	if err != nil || string(saved) != original {
		t.Fatalf("read = %q, %v", saved, err)
	}
	if err := saveIDEFile(root, path, "edited", ideRevision(saved)); err != nil {
		t.Fatal(err)
	}
	if err := saveIDEFile(root, path, "stale tab", ideRevision(saved)); !errors.Is(err, errIDEConflict) {
		t.Fatalf("stale revision should refuse to overwrite, got %v", err)
	}
	if final, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(final) != "edited" {
		t.Fatalf("stale tab modified file: %q, %v", final, err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readIDEFile(root, "link"); !errors.Is(err, errIDEUnsupported) {
		t.Fatalf("symlink should not be opened as a file, got %v", err)
	}
	if _, err := ideWorkspacePath(dir, "../outside"); err == nil {
		t.Fatal("parent traversal accepted")
	}
}

func TestIDEFlagsKeepFilenameOutOfShellSyntax(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("test requires a POSIX shell")
	}
	name := "a 'quoted' $(false) name.csv"
	for _, flags := range []string{"{file}", "\"{file}\"", "'{file}'"} {
		cmd := exec.Command(shell, "-c", "printf %s "+expandIDEFlags(flags))
		cmd.Env = append(os.Environ(), "FEDLITE_IDE_FILE="+name)
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != name {
			t.Fatalf("flags %q expanded to %q (%v)", flags, output, err)
		}
	}
}

func TestIDEExecutionTabsHaveIndependentPTYs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	paths := config.NewPaths(dir)
	workspace := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(workspace, 0755); err != nil {
		t.Fatal(err)
	}
	paths.SetWorkspaceDir(workspace)
	events := make(chan event, 64)
	b := bridge{
		ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: paths},
		hooks: &bridgeHooks{emit: func(message event) {
			select {
			case events <- message:
			case <-t.Context().Done():
			}
		}},
	}
	source := "printf 'ready\\n'; IFS= read -r input; printf 'received:%s\\n' \"$input\"\n"
	for _, name := range []string{"first", "second"} {
		file := name + " file.sh"
		if err := os.WriteFile(filepath.Join(workspace, file), []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		result := b.ide(request{Action: "ide_run", SessionID: "ide-" + name, Workspace: workspace, Path: file,
			Revision: ideRevision([]byte(source)), Cols: 80, Rows: 24})
		if result["ok"] != true {
			t.Fatalf("could not start %s: %v", name, result)
		}
		t.Cleanup(func() { stopTerminal(b.ideRuns["ide-"+name]) })
	}
	for _, name := range []string{"first", "second"} {
		if result := b.ide(request{Action: "ide_write", SessionID: "ide-" + name, Text: name + "\n"}); result["ok"] != true {
			t.Fatalf("write to %s: %v", name, result)
		}
	}
	output := map[string]string{}
	finished := map[string]bool{}
	exited := map[string]bool{}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for len(exited) < 2 {
		select {
		case message := <-events:
			id := message["session_id"].(string)
			switch message["type"] {
			case "terminal_output":
				data, err := base64.StdEncoding.DecodeString(message["data"].(string))
				if err != nil {
					t.Fatal(err)
				}
				output[id] += string(data)
				name := strings.TrimPrefix(id, "ide-")
				if !finished[id] && strings.Contains(output[id], "received:"+name) {
					finished[id] = true
					if result := b.ide(request{Action: "ide_write", SessionID: id, Text: "exit\n"}); result["ok"] != true {
						t.Fatalf("execution shell closed with the program: %v", result)
					}
				}
			case "terminal_exited":
				exited[id] = true
				if message["ok"] != true {
					t.Fatalf("run %s failed: %q", id, output[id])
				}
			}
		case <-timer.C:
			t.Fatalf("execution tabs did not finish: %v", output)
		}
	}
	for _, name := range []string{"first", "second"} {
		if !strings.Contains(output["ide-"+name], "received:"+name) {
			t.Fatalf("incorrect output for %s: %q", name, output["ide-"+name])
		}
	}
}

func TestIDEWorkspaceFileActions(t *testing.T) {
	workspace := t.TempDir()
	cache := t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	b.engine.Paths.SetWorkspaceDir(workspace)
	const name = "report #1.pdf"
	const contents = "%PDF-test file"
	if err := os.WriteFile(filepath.Join(workspace, name), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}

	open := b.ide(request{Action: "ide_open", Workspace: workspace, Path: name})
	if open["ok"] != true || open["media_kind"] != "pdf" {
		t.Fatalf("open PDF: %v", open)
	}
	share := b.ide(request{Action: "ide_share", Workspace: workspace, Path: name})
	path, _ := share["path"].(string)
	if share["ok"] != true || filepath.Dir(filepath.Dir(path)) != filepath.Join(cache, "fedlite-shares") ||
		filepath.Base(path) != name || share["mime_type"] != "application/pdf" {
		t.Fatalf("share regular file: %v", share)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != contents {
		t.Fatalf("export contents = %q, %v", data, err)
	}
	if result := b.ide(request{Action: "ide_delete", Workspace: workspace, Path: name}); result["ok"] != true {
		t.Fatalf("delete file: %v", result)
	}
	if _, err := os.Stat(filepath.Join(workspace, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file still exists: %v", err)
	}
	if result := b.ide(request{Action: "ide_clear_exports", Workspace: workspace}); result["count"] != 1 {
		t.Fatalf("clear exports: %v", result)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("export still exists: %v", err)
	}
	if result := b.ide(request{Action: "ide_delete", Workspace: workspace, Path: "."}); result["ok"] == true {
		t.Fatal("deleted workspace root")
	}
}

func TestIDECreateFolderStaysInTheActiveWorkspace(t *testing.T) {
	workspace, outside := t.TempDir(), t.TempDir()
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	b.engine.Paths.SetWorkspaceDir(workspace)
	req := request{Action: "ide_mkdir", Workspace: workspace, Path: "New folder"}
	if result := b.ide(req); result["ok"] != true {
		t.Fatalf("create folder: %v", result)
	}
	if info, err := os.Stat(filepath.Join(workspace, req.Path)); err != nil || !info.IsDir() {
		t.Fatalf("expected workspace directory: %v", err)
	}
	if result := b.ide(req); result["code"] != "ide_mkdir_failed" {
		t.Fatalf("duplicate folder: %v", result)
	}
	if err := os.Symlink(outside, filepath.Join(workspace, "link")); err != nil {
		t.Fatal(err)
	}
	req.Path = "link/escaped"
	if result := b.ide(req); result["ok"] == true {
		t.Fatalf("folder escaped the workspace: %v", result)
	}
	req.Path = "../escaped"
	if result := b.ide(req); result["code"] != "invalid_workspace" {
		t.Fatalf("parent path accepted: %v", result)
	}
}

func TestIDESharesFolderAndCreatesWorkspaceZIP(t *testing.T) {
	workspace, cache := t.TempDir(), t.TempDir()
	t.Setenv("CACHE_DIR", cache)
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	const folder = "folder with spaces"
	if err := os.Mkdir(filepath.Join(workspace, folder), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, folder, "a.txt"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	const filename = folder + ".zip"
	for _, action := range []string{"ide_share", "ide_zip"} {
		result := b.ide(request{Action: action, Workspace: workspace, Path: folder})
		if result["ok"] != true || result["filename"] != filename {
			t.Fatalf("%s: %v", action, result)
		}
		path := result["path"].(string)
		if action == "ide_zip" {
			path = filepath.Join(workspace, path)
		} else if filepath.Dir(filepath.Dir(path)) != filepath.Join(cache, "fedlite-shares") {
			t.Fatalf("folder export outside share provider: %s", path)
		}
		archive, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(archive.File) != 2 || archive.File[1].Name != folder+"/a.txt" {
			t.Errorf("%s contents: %v", action, archive.File)
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if result := b.ide(request{Action: "ide_zip", Workspace: workspace, Path: folder}); result["code"] != "ide_zip_exists" {
		t.Fatalf("ZIP should preserve the existing file: %v", result)
	}
}

func TestMobileIDELimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	text := strings.Repeat("a", 1<<20+1)
	save := func() error { return saveIDEFile(root, "large", text, "") }
	if !errors.Is(save(), errIDELimit) {
		t.Fatal("default")
	}
	if ideLimitCommand("file 2 MiB")["ok"] != true {
		t.Fatal("override")
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if ideLimitCommand("file -1")["ok"] == true {
		t.Fatal("negative")
	}
	if ideLimitCommand("file unlimited")["ok"] != true {
		t.Fatal("unlimited")
	}
	if data, _, err := readIDEFile(root, "large"); err != nil || string(data) != text {
		t.Fatal("read", err)
	}
	ideLimitCommand("reset")
	if _, _, err := readIDEFile(root, "large"); !errors.Is(err, errIDELimit) {
		t.Fatal("reset", err)
	}
}

func TestIDELargeSaveParts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	workspace := t.TempDir()
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	b.engine.Paths.SetWorkspaceDir(workspace)
	ideLimitCommand("file unlimited")
	req := request{Action: "ide_save_part", SessionID: "a", Workspace: workspace, Path: "big.txt", Text: strings.Repeat("x", 2<<20), Operation: "more"}
	path := filepath.Join(workspace, req.Path)
	if result := b.ide(req); result["ok"] != true {
		t.Fatal(result)
	}
	req.Operation = "finish"
	req.Page = 2
	if b.ide(req)["ok"] == true {
		t.Fatal("accepted missing page")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("incomplete file written")
	}
	req.Page = 1
	req.Text = "🦊"
	if result := b.ide(req); result["ok"] != true {
		t.Fatal(result)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != strings.Repeat("x", 2<<20)+"🦊" {
		t.Fatal("incomplete save", err)
	}
	if b.ideUpload != nil {
		t.Fatal("retained upload")
	}
}
