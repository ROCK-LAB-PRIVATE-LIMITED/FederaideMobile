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
	"github.com/rock-lab/fedlite/internal/memory"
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
	if result := b.manageTeam(req); result["code"] != "team_token_required" {
		t.Fatal("changed team URL without a PAT")
	}
	if previous, _ := teamgit.TeamGitRemote(paths, keys, dir); previous != form.Remote {
		t.Fatal("rejected edit changed the team URL")
	}
	req.TeamForm.GitPAT = "replacement-team-token"
	result := b.manageTeam(req)
	if result["ok"] != true {
		t.Fatal("replacement failed", result["code"])
	}
	configured := result["editing_team"].(event)["configured"].(map[string]bool)
	if configured["git_user_"] || configured["mesh_relay_user_"] || !configured["mesh_seed_"] {
		t.Fatal("URL edit should clear prior Git usernames and preserve the coordination secret")
	}
	for prefix, destination := range map[string]string{"git_pat_": req.TeamForm.Remote, "mesh_relay_pat_": req.TeamForm.Relay} {
		token, err := gitauth.GetToken(keys, prefix+tag, destination)
		defer clear(token)
		want := ""
		if prefix == "git_pat_" {
			want = req.TeamForm.GitPAT
		}
		if err != nil || string(token) != want || configured[prefix] != (want != "") {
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
	if result := b.manageTeam(req); result["code"] != "team_folder_changed" {
		t.Fatalf("path edit accepted an unconfirmed move: %v", result)
	}
	req.Operation = "rebind"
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
	// Simulate a remote whose default HEAD still names an uncreated branch.
	seed := t.TempDir()
	gitRun := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(git, append([]string{"-C", seed}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	gitRun("init", "-b", "live")
	if err := os.Mkdir(filepath.Join(seed, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, "agents", "Theo.json"), []byte(`{"name":"Theo"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("Remote charter"), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun("add", "agents", "README.md")
	gitRun("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "seed")
	gitRun("push", repo, "live")
	gitRun("--git-dir="+repo, "symbolic-ref", "HEAD", "refs/heads/missing")
	t.Setenv("HOME", t.TempDir())
	config.SetLightKDF(true)
	t.Cleanup(func() { config.SetLightKDF(false) })
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		config.SetDefaultEmbeddingProvider("")
		memory.SetLocalEmbeddingsDisabled(false)
	})
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(event) {}}}
	if result := b.handle(request{Action: "keyring_initialize", Password: "fixture"}); result["ok"] != true {
		t.Fatal(result["code"])
	}
	defer b.lock.Close()
	defer b.engine.Close()
	created := b.handle(request{Action: "save_team", Name: "Fresh", Password: "fixture", TeamForm: form})
	if created["ok"] != true || created["status"].(event)["needs_onboarding"] != true {
		t.Fatal("Save Team imported agents", created["code"])
	}
	identity := "unrelated draft"
	form.Identity = &identity
	result := b.handle(request{Action: "restore_team", Name: "Imported", Password: "fixture", TeamForm: form})
	if result["ok"] != true {
		t.Fatal(result["code"])
	}
	restored := result["editing_team"].(event)["path"].(string)
	status := result["status"].(event)
	if status["team"] != restored || status["needs_onboarding"] != false || status["active_agent"] != "Theo" || result["cleared"] != true {
		t.Fatal("restore did not activate Theo", status)
	}
	if result["editing_team"].(event)["identity"] != "Remote charter" {
		t.Fatal("restore overwrote the charter")
	}
	gitRun("-C", restored, "merge-base", "--is-ancestor", "origin/live", "HEAD")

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

func TestMobileMoveTeamKeepsChatAndKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	defer config.SetDisableOSKeychain(false)
	defer config.SetDefaultEmbeddingProvider("")
	defer memory.SetLocalEmbeddingsDisabled(false)
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(event) {}}}
	if res := b.handle(request{Action: "keyring_initialize", Password: "test-password"}); res["ok"] != true {
		t.Fatal(res)
	}
	defer b.lock.Close()
	defer b.engine.Close()
	o := b.engine
	if err := o.Agents.SaveAgent(config.DefaultAgentConfig("Leila")); err != nil {
		t.Fatal(err)
	}
	if err := o.Keystore.SetAgentAPIKey("Leila", false, "fixture"); err != nil {
		t.Fatal(err)
	}
	o.SelectAgent("Leila")
	before, ws := o.Sessions.CurrentSessionID(), o.Paths.WorkspaceDir()
	from := o.Paths.TeamDir()
	to := filepath.Join(filepath.Dir(from), "darkstar")
	r := request{Action: "check_team_folder", SourcePath: from, Path: "darkstar", Name: "Darkstar", Value: "3", Password: "test-password"}
	if res := b.handle(r); res["folder_mode"] != "move" || res["path"] != to || res["value"] != "3" {
		t.Fatal(res)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatal("preview moved team")
	}
	r.Action = "save_team"
	r.Operation = "rebind"
	if res := b.handle(r); res["code"] != "team_folder_changed" {
		t.Fatal("accepted stale confirmation", res)
	}
	r.Operation = "move"
	res := b.handle(r)
	if res["ok"] != true || res["cleared"] == true || res["status"].(event)["team"] != to || res["editing_team"].(event)["name"] != "Darkstar" {
		t.Fatal(res)
	}
	if o.Paths.WorkspaceDir() != ws || o.Sessions.CurrentSessionID() != before || o.Keystore.GetAgentAPIKey("Leila", false) != "fixture" {
		t.Fatal("lost active context")
	}
	if _, err := os.Stat(filepath.Join(to, "agents", "Leila.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatal("source left behind")
	}
}
