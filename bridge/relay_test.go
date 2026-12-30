package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/mesh"
	"github.com/rock-lab/fedlite/internal/orchestrator"
	"github.com/rock-lab/fedlite/tests/_fixtures"
)

func TestRelayBridge(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "missingHEAD"}[stale], func(t *testing.T) {
			base, root := fixtures.GitService(t)
			url := base + "/relay.git"
			paths := config.NewPaths(t.TempDir())
			keys := config.NewKeystore(paths, false)
			if err := keys.Unlock("fixture"); err != nil {
				t.Fatal(err)
			}
			a := filepath.Join(os.Getenv("HOME"), "Terminal")
			if err := os.MkdirAll(a, 0700); err != nil {
				t.Fatal(err)
			}
			if err := mesh.SaveRelayRemote(paths, keys, url, "tester", []byte("fixture-only"), a); err != nil {
				t.Fatal(err)
			}
			if !mesh.PublishTeamManifest(paths, keys, "Terminal", "Info", a, "", nil) {
				t.Fatal("publish terminal")
			}
			if stale {
				if err := os.WriteFile(filepath.Join(root, "relay.git", "HEAD"), []byte("ref: refs/heads/absent\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(os.Getenv("HOME"), "Mobile")
			b := bridge{engine: &orchestrator.Orchestrator{Paths: paths, Keystore: keys}, hooks: &bridgeHooks{emit: func(event) {}}}
			res := b.manageTeam(request{Action: "save_team", Name: "Mobile", Path: dir, TeamForm: teamForm{Relay: url, RelayUser: "tester", RelayPAT: "fixture-only", Seed: "test", AllowPublicRelay: true}})
			if res["ok"] != true {
				t.Fatal(res["code"])
			}
			for _, op := range []string{"peers", "publish"} {
				reply := b.teamOperation(request{Operation: op, Path: dir})
				if reply["ok"] != true || reply["operation"] != op {
					t.Fatal(op, reply["code"])
				}
				peers := reply["editing_team"].(event)["peers"].([]string)
				if len(peers) != 1 || peers[0] != "Terminal" {
					t.Fatal(op, peers)
				}
			}
			if !mesh.SyncRelayRepo(paths, keys, a, nil) {
				t.Fatal("terminal could not refresh")
			}
			if _, err := os.Stat(filepath.Join(mesh.RelayLocalDir(paths, a), "teams", "Mobile", "identity.json")); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(root, "relay.git"), filepath.Join(root, "offline.git")); err != nil {
				t.Fatal(err)
			}
			if got := b.teamOperation(request{Operation: "peers", Path: dir}); got["code"] != "relay_refresh_failed" {
				t.Fatal("offline refresh", got["code"])
			}
		})
	}
}
