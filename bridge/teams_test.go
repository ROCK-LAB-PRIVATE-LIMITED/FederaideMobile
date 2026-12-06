package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestTeamsKeepCredentialsWriteOnlyAcrossEdits(t *testing.T) {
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
			actual, err := keys.Get(prefix + config.TeamTagForDir(dir))
			if err != nil || actual != expected {
				t.Fatal("credential lost")
			}
		}
	}
	check(b.manageTeam(req))
	req.TeamForm = teamForm{}
	req.Name = "Updated team"
	check(b.manageTeam(req))
	req.TeamForm.Remote = "https://user:token@example.invalid/team.git"
	if result := b.manageTeam(req); result["code"] != "team_invalid_url" {
		t.Fatal("accepted embedded credentials")
	}
	req.Path = filepath.Join(t.TempDir(), "Test_Team")
	if result := b.manageTeam(req); result["code"] != "team_tag_collision" {
		t.Fatal("accepted overlapping credential namespace")
	}
}

func TestTeamRestoreUsesCredentialFreeOriginAndPreservesExistingFiles(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %s", out)
	}
	remote := "https://example.invalid/restore.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", remote)
	dir := filepath.Join(t.TempDir(), "restore")
	form := teamForm{Remote: remote, GitUser: "private-username"}
	if err := cloneTeam(dir, form); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil || !strings.Contains(string(data), remote) || strings.Contains(string(data), form.GitUser) {
		t.Fatal("incorrect clone origin")
	}
	if err := cloneTeam(dir, form); err == nil {
		t.Fatal("restored over an occupied directory")
	}
}
