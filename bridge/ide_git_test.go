package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitrepo"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestIDEGitSeparatesCommittedModifiedAndUntrackedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	workspace := t.TempDir()
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	run := func(operation string, input ideGitInput) event {
		t.Helper()
		result := b.ideGit(request{Operation: operation, Workspace: workspace, Git: input, Approved: true, Text: "Initial commit"})
		if result["ok"] != true {
			t.Fatalf("%s: %v", operation, result)
		}
		return result
	}
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(workspace, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", ideGitInput{})
	run("set_author", ideGitInput{AuthorName: "Test Author", AuthorEmail: "test@example.invalid"})
	write(".gitignore", "*.ignore\n")
	write("src/clean.go", "clean\n")
	write("src/modified.go", "old\n")
	run("stage", ideGitInput{Paths: []string{".gitignore", "src/clean.go", "src/modified.go"}})
	run("commit", ideGitInput{})
	write("src/modified.go", "new\n")
	write("src/nested/untracked.go", "untracked\n")
	write("src/nested/private.ignore", "ignored\n")
	result := run("snapshot", ideGitInput{Tracked: true})
	wantTracked := []string{".gitignore", "src/clean.go", "src/modified.go"}
	if tracked := result["tracked"].([]string); !slices.Equal(tracked, wantTracked) {
		t.Fatalf("index = %v, want %v", tracked, wantTracked)
	}
	files := result["snapshot"].(gitrepo.Snapshot).Files
	status := map[string]byte{}
	for _, file := range files {
		status[file.Path] = file.Status
	}
	if len(files) != 2 || status["src/modified.go"] != 'M' || status["src/nested/untracked.go"] != '?' {
		t.Fatalf("incorrect status: %+v", files)
	}
}

func TestIDEGitDelegatesRepositoryAndKeepsRemoteCredentialsPrivate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	workspace := t.TempDir()
	nested := filepath.Join(workspace, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	paths := config.NewPaths(workspace)
	keys := config.NewKeystore(paths, false)
	if err := keys.Unlock("test-password"); err != nil {
		t.Fatal(err)
	}
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: paths, Keystore: keys}}
	run := func(req request) event {
		t.Helper()
		req.Workspace = workspace
		result := b.ideGit(req)
		if result["ok"] != true {
			t.Fatalf("Git %s: %v", req.Operation, result)
		}
		return result
	}
	if msg := run(request{Operation: "snapshot"}); msg["repository"] != false {
		t.Fatalf("unexpected repo: %v", msg)
	}
	run(request{Operation: "init", Approved: true})
	cmd := exec.Command("git", "config", "--local", "user.useConfigOnly", "true")
	cmd.Dir = workspace
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Git config: %s", out)
	}
	if err := os.WriteFile(filepath.Join(nested, "file.txt"), []byte("first line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := "nested/file.txt"
	if msg := run(request{Operation: "snapshot", Path: "nested"}); msg["root"] != "." {
		t.Fatalf("nested folder did not resolve the repo: %v", msg)
	}
	input := ideGitInput{Paths: []string{path}}
	if diff := run(request{Operation: "diff", Git: input})["diff"].(gitrepo.Diff); !strings.Contains(diff.Text, "+first line") {
		t.Fatalf("untracked diff missing: %v", diff)
	}
	run(request{Operation: "stage", Git: input})
	firstCommit := request{Operation: "commit", Text: "Initial commit", Workspace: workspace}
	if msg := b.ideGit(firstCommit); msg["code"] != "ide_git_author_required" || msg["detail"] != nil {
		t.Fatalf("commit without identity did not report a safe actionable error: %v", msg)
	}
	run(request{Operation: "set_author", Git: ideGitInput{AuthorName: "Test Author", AuthorEmail: "test@example.invalid"}})

	snapshot := run(request{Operation: "commit", Text: "Initial commit"})["snapshot"].(gitrepo.Snapshot)
	if len(snapshot.Commits) != 1 || snapshot.Commits[0].Subject != "Initial commit" || snapshot.Commits[0].Author != "Test Author" {
		t.Fatalf("commit history missing: %#v", snapshot)
	}
	if msg := b.ideGit(firstCommit); msg["code"] != "ide_git_nothing_staged" {
		t.Fatalf("empty commit did not report its cause: %v", msg)
	}
	if msg := run(request{Operation: "commit_diff", Git: ideGitInput{Commit: snapshot.Head}}); len(msg["files"].([]gitrepo.File)) != 1 {
		t.Fatalf("commit file list missing: %v", msg)
	}

	const origin = "https://example.invalid/repo.git"
	const username = "private-git-user"
	const pat = "private-git-token"
	saved := run(request{Operation: "remote_save", Git: ideGitInput{Remote: origin, Username: username, PAT: pat}})
	settings := run(request{Operation: "remote_settings"})
	if settings["remote"].(event)["managed"] != false || saved["snapshot"].(gitrepo.Snapshot).ManagedRemote {
		t.Fatal("ordinary repository should display its remote")
	}
	if settings["remote"].(event)["has_pat"] != true {
		t.Fatal("PAT presence missing")
	}
	for _, result := range []event{saved, settings} {
		raw, err := json.Marshal(result)
		if err != nil || strings.Contains(string(raw), username) || strings.Contains(string(raw), pat) {
			t.Fatal("Git credentials escaped the bridge")
		}
	}
	raw, err := os.ReadFile(filepath.Join(workspace, ".git", "config"))
	if err != nil || strings.Contains(string(raw), username) || strings.Contains(string(raw), pat) || !strings.Contains(string(raw), origin) {
		t.Fatal("origin configuration contains credentials or is missing")
	}
	run(request{Operation: "remote_save", Git: ideGitInput{Remote: origin, BaseRemote: origin, ClearPAT: true}})
	if msg := run(request{Operation: "remote_settings"}); msg["remote"].(event)["has_pat"] != false {
		t.Fatal("PAT was not cleared")
	}

	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "sandbox-alias")
	if err := os.Symlink(workspace, alias); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
case "$*" in
    *"rev-parse --show-toplevel") printf '%s\n' "$TEST_GIT_ALIAS"; exit 0 ;;
esac
exec "$TEST_REAL_GIT" "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_GIT_ALIAS", alias)
	t.Setenv("TEST_REAL_GIT", git)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if msg := run(request{Operation: "snapshot"}); msg["root"] != "." {
		t.Fatalf("Git's alias for the workspace was rejected: %v", msg)
	}

	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(workspace, "escape")); err != nil {
		t.Fatal(err)
	}
	if msg := b.ideGit(request{Operation: "init", Approved: true, Workspace: workspace, Path: "escape"}); msg["ok"] == true {
		t.Fatal("Git accessed a folder outside the IDE workspace")
	}
}

func TestIDEGitOpenReportsSafeDiagnostics(t *testing.T) {
	workspace := t.TempDir()
	bin := t.TempDir()
	git := filepath.Join(bin, "git")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	b := bridge{ctx: t.Context(), engine: &orchestrator.Orchestrator{Paths: config.NewPaths(workspace)}}
	req := request{Operation: "snapshot", Workspace: workspace}
	for _, tc := range []struct{ script, code string }{
		{"printf 'fatal: detected dubious ownership: private-url' >&2; exit 128", "ide_git_untrusted"},
		{"printf 'CANNOT LINK EXECUTABLE: private-path' >&2; exit 1", "ide_git_unlaunchable"},
		{"printf 'fatal: bad config line 1' >&2; exit 128", "ide_git_config"},
		{"printf 'fatal: private-url' >&2; exit 128", "ide_git_open_failed"},
	} {
		if err := os.WriteFile(git, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		result := b.ideGit(req)
		if result["code"] != tc.code || result["detail"] != nil {
			t.Fatalf("unexpected diagnostic: %v", result)
		}
	}
	if msg := ideGitFailure("ide_git_status_failed", errors.Join(context.DeadlineExceeded)); msg["code"] != "ide_git_timeout" {
		t.Fatalf("deadline should be reported as a timeout: %v", msg)
	}
}
