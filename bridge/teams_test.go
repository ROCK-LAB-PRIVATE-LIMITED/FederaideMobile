package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/internal/teamgit"
)

func mockVisibility(t *testing.T) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = testHTTPTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.URL.User != nil {
			t.Error("credential in visibility request")
		}
		if strings.Contains(r.URL.Path, "public") {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/x-git-upload-pack-advertisement"}}, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 401, Header: http.Header{"Www-Authenticate": {"Basic"}}, Body: http.NoBody}, nil
	})
}

func TestTeamsKeepCredentialsWriteOnlyAcrossEdits(t *testing.T) {
	mockVisibility(t)
	t.Setenv("HOME", t.TempDir())
	config.SetLightKDF(true)
	t.Cleanup(func() { config.SetLightKDF(false) })
	paths := config.NewPaths(t.TempDir())
	keys := config.NewKeystore(paths, false)
	if err := keys.Unlock("fixture"); err != nil {
		t.Fatal(err)
	}
	b := bridge{engine: &orchestrator.Orchestrator{Paths: paths, Keystore: keys}}
	identity := "Local charter"
	dir := filepath.Join(t.TempDir(), "test-team")
	req := request{Action: "save_team", Name: "Test team", Path: dir, TeamForm: teamForm{
		Remote: "https://example.invalid/team.git", Relay: "https://example.invalid/relay.git", GitUser: "private-team-username", GitPAT: "private-team-pat",
		RelayUser: "private-relay-username", RelayPAT: "private-relay-pat", Seed: "private-channel-seed", Identity: &identity}}
	form := req.TeamForm
	for _, action := range []string{"save_team", "restore_team"} {
		bad := req
		bad.Action = action
		bad.TeamForm.Remote = "https://example.invalid/public.git"
		bad.TeamForm.AllowPublicRelay = true
		if b.manageTeam(bad)["code"] != "team_repo_public" {
			t.Fatal("public team accepted")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("public team changed files")
		}
	}
	warned := req
	warned.TeamForm.Relay = "https://example.invalid/public.git"
	if b.manageTeam(warned)["code"] != "relay_repo_public" {
		t.Fatal("public relay warning missing")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("wrote team before relay confirmation")
	}
	warned.TeamForm.AllowPublicRelay = true
	if _, denied := checkTeamAccess(warned.TeamForm); denied != nil {
		t.Fatal(denied)
	}
	check := func(result event) {
		t.Helper()
		if result["ok"] != true {
			t.Fatalf("save failed: %v", result["code"])
		}
		edit := result["editing_team"].(event)
		if edit["identity"] != identity {
			t.Fatal("charter did not round trip")
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "example.invalid") || strings.Contains(string(encoded), "private-") {
			t.Fatal("sensitive value leaked in bridge reply")
		}
		for prefix, expected := range form.secrets() {
			if !edit["configured"].(map[string]bool)[prefix] {
				t.Fatal("missing presence flag")
			}
			key := prefix + config.TeamTagForDir(dir)
			origin := map[string]string{"git_pat_": form.Remote, "mesh_relay_pat_": form.Relay}[prefix]
			if origin == "" {
				actual, err := keys.Get(key)
				if err != nil || actual != expected {
					t.Fatal("credential lost")
				}
				continue
			}
			// Check the mismatched URL first. A legacy, unscoped
			// token would get bound to it on first use.
			if wrong, err := gitauth.GetToken(keys, key, "https://other.invalid/repo"); err != nil || len(wrong) != 0 {
				t.Fatal("token was available to a different destination")
			}
			actual, err := gitauth.GetToken(keys, key, origin)
			defer clear(actual)
			if err != nil || string(actual) != expected {
				t.Fatal("token lost")
			}
		}
	}
	check(b.manageTeam(req))
	req.SourcePath = dir
	req.TeamForm = teamForm{}
	req.Name = "Updated team"
	check(b.manageTeam(req))
	// Both pre-upgrade credentials are still unscoped until first use.
	tag := config.TeamTagForDir(dir)
	for _, prefix := range []string{"git_pat_", "mesh_relay_pat_"} {
		if err := keys.Set(prefix+tag, "unused-legacy-token"); err != nil {
			t.Fatal(err)
		}
	}
	req.TeamForm = teamForm{Remote: "https://new.invalid/team.git", Relay: "https://new.invalid/relay.git"}
	result := b.manageTeam(req)
	if result["ok"] != true {
		t.Fatalf("URL-only edit failed: %v", result)
	}
	configured := result["editing_team"].(event)["configured"].(map[string]bool)
	if configured["git_user_"] || configured["mesh_relay_user_"] || !configured["mesh_seed_"] {
		t.Fatal("URL edit should clear prior Git usernames and preserve the coordination secret")
	}
	for prefix, destination := range map[string]string{"git_pat_": req.TeamForm.Remote, "mesh_relay_pat_": req.TeamForm.Relay} {
		token, err := gitauth.GetToken(keys, prefix+tag, destination)
		defer clear(token)
		if err != nil || len(token) != 0 || configured[prefix] {
			t.Fatalf("%s reused a token after the remote changed", prefix)
		}
	}

	req.TeamForm.Remote = "https://user:token@example.invalid/team.git"
	if result := b.manageTeam(req); result["code"] != "team_invalid_url" {
		t.Fatal("accepted embedded credentials")
	}
	req.SourcePath = ""
	req.Path = filepath.Join(t.TempDir(), "Test_Team")
	if result := b.manageTeam(req); result["code"] != "team_tag_collision" {
		t.Fatal("accepted overlapping credential namespace")
	}
}

func TestTeamFolderEditReplacesRegistrationAndLeavesFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	paths := config.NewPaths(t.TempDir())
	keys := config.NewKeystore(paths, false)
	if err := keys.Unlock("fixture"); err != nil {
		t.Fatal(err)
	}
	b := bridge{engine: &orchestrator.Orchestrator{Paths: paths, Keystore: keys}}
	original := filepath.Join(t.TempDir(), "original")
	req := request{Action: "save_team", Name: "Example", Path: original}
	if result := b.manageTeam(req); result["ok"] != true {
		t.Fatalf("add team: %v", result)
	}
	file := filepath.Join(original, "keep.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := b.manageTeam(req); result["code"] != "team_folder_registered" {
		t.Fatalf("add overwrote a registered folder: %v", result)
	}
	duplicate := req
	duplicate.Name, duplicate.Path = "EXAMPLE", filepath.Join(t.TempDir(), "other")
	if result := b.manageTeam(duplicate); result["code"] != "team_name_conflict" {
		t.Fatalf("duplicate display name accepted: %v", result)
	}
	req.SourcePath = original
	req.Path = filepath.Join(t.TempDir(), "missing")
	if result := b.manageTeam(req); result["code"] != "team_folder_unavailable" {
		t.Fatalf("path edit accepted a missing folder: %v", result)
	}
	req.Path = filepath.Join(t.TempDir(), "replacement")
	if err := os.Mkdir(req.Path, 0700); err != nil {
		t.Fatal(err)
	}
	result := b.manageTeam(req)
	if result["ok"] != true || result["editing_team"].(event)["path"] != req.Path {
		t.Fatalf("path edit: %v", result)
	}
	teams := result["teams"].([]event)
	for _, team := range teams {
		if team["path"] == original {
			t.Fatalf("original registration was duplicated: %v", teams)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("original folder changed: %v", err)
	}
}

func TestTeamRestoreUsesCredentialFreeOriginAndPreservesExistingFiles(t *testing.T) {
	mockVisibility(t)
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %s", out)
	}
	remote := "https://example.invalid/restore.git"
	// Feed the fixture through Git itself. Fedlite deliberately strips
	// inherited GIT_CONFIG_* values from the credential-bearing command.
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
unset GIT_ALLOW_PROTOCOL
exec "$TEST_GIT" -c "url.file://$TEST_REPO.insteadOf=$TEST_REMOTE" "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_GIT", git)
	t.Setenv("TEST_REPO", repo)
	t.Setenv("TEST_REMOTE", remote)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := filepath.Join(t.TempDir(), "restore")
	form := teamForm{Remote: remote, GitUser: "private-username"}
	if err := cloneTeam(dir, form, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil || !strings.Contains(string(data), remote) || strings.Contains(string(data), form.GitUser) {
		t.Fatal("incorrect clone origin")
	}
	if err := cloneTeam(dir, form, nil); err == nil {
		t.Fatal("restored over an occupied directory")
	}
}

func TestConflictRequiresCurrentDecisionAndTeam(t *testing.T) {
	h := bridgeHooks{emit: func(event) {}}
	c := teamgit.Conflict{Dir: "/test", Local: "old"}
	h.OnTeamGitConflict(c)
	old := h.merges[0].id
	h.OnTeamGitConflict(c)
	if len(h.merges) != 1 || h.merges[0].id != old {
		t.Fatal("duplicate conflict")
	}
	c.Local = "new"
	h.OnTeamGitConflict(c)
	id := h.merges[0].id
	for _, r := range []request{{Path: c.Dir, CallID: old, Approved: true}, {Path: "/other", CallID: id, Approved: true}, {Path: c.Dir, CallID: id}} {
		if h.takeConflict(r) != nil {
			t.Fatal("accepted invalid decision")
		}
	}
	r := request{Path: c.Dir, CallID: id, Approved: true}
	if got := h.takeConflict(r); got == nil || *got != c || h.takeConflict(r) != nil {
		t.Fatal("expected one use of the newest snapshot")
	}
}
