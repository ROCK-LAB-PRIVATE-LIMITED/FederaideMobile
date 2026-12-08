package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitrepo"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestIDEGitDelegatesRepositoryAndKeepsRemoteCredentialsPrivate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("HOME", t.TempDir())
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
	for _, setting := range [][]string{{"user.name", "Test"}, {"user.email", "test@example.invalid"}} {
		cmd := exec.Command("git", append([]string{"config", "--local"}, setting...)...)
		cmd.Dir = workspace
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Git config: %s", out)
		}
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
	snapshot := run(request{Operation: "commit", Text: "Initial commit"})["snapshot"].(gitrepo.Snapshot)
	if len(snapshot.Commits) != 1 || snapshot.Commits[0].Subject != "Initial commit" {
		t.Fatalf("commit history missing: %#v", snapshot)
	}
	if msg := run(request{Operation: "commit_diff", Git: ideGitInput{Commit: snapshot.Head}}); len(msg["files"].([]gitrepo.File)) != 1 {
		t.Fatalf("commit file list missing: %v", msg)
	}

	const origin = "https://example.invalid/repo.git"
	const username = "private-git-user"
	const pat = "private-git-token"
	saved := run(request{Operation: "remote_save", Git: ideGitInput{Remote: origin, Username: username, PAT: pat}})
	settings := run(request{Operation: "remote_settings"})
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

	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(workspace, "escape")); err != nil {
		t.Fatal(err)
	}
	if msg := b.ideGit(request{Operation: "init", Approved: true, Workspace: workspace, Path: "escape"}); msg["ok"] == true {
		t.Fatal("Git accessed a folder outside the IDE workspace")
	}
}
