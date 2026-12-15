package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/memory"
)

func TestManagedSecretsProtocolKeepsValuesPrivateAndScopesMutations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	t.Cleanup(func() {
		config.SetDisableOSKeychain(false)
		config.SetDefaultEmbeddingProvider("")
		memory.SetLocalEmbeddingsDisabled(false)
	})
	b := bridge{ctx: t.Context(), hooks: &bridgeHooks{ctx: t.Context(), emit: func(event) {}}}
	send := func(req request) event {
		t.Helper()
		req.Password = "fixture keystore password"
		response := b.handle(req)
		raw, err := json.Marshal(response)
		if err != nil || strings.Contains(string(raw), "test-only credential") {
			t.Fatal("secret appeared in a bridge response")
		}
		return response
	}
	if reply := b.handle(request{Action: "managed_secrets_list"}); reply["code"] != "authentication_required" {
		t.Fatal("unauthenticated request could reach the secret registry")
	}
	if reply := send(request{Action: "keyring_initialize"}); reply["ok"] != true {
		t.Fatalf("could not initialize fixture: %v", reply)
	}
	t.Cleanup(func() { _ = b.engine.Close(); _ = b.lock.Close() })
	team := b.engine.Paths.TeamDir()
	save := request{Action: "managed_secrets_save", Path: team + "-wrong", Name: "api",
		Secret: config.SecretBytes("test-only credential")}
	if reply := send(save); reply["code"] != "managed_secrets_team_changed" {
		t.Fatal("stale team could save a secret")
	}
	save.Path = team
	if reply := send(save); reply["ok"] != true {
		t.Fatalf("save failed: %v", reply["code"])
	}
	if reply := send(request{Action: "managed_secrets_list"}); reply["team"] != team ||
		len(reply["names"].([]string)) != 1 || reply["names"].([]string)[0] != "api" {
		t.Fatal("secret registry did not return just the mnemonic")
	}
	for _, action := range []string{"managed_secrets_delete", "managed_secrets_purge"} {
		if reply := send(request{Action: action, Path: team, Name: "api"}); reply["code"] != "managed_secrets_invalid" {
			t.Fatalf("%s bypassed the confirmation", action)
		}
	}
	if reply := send(request{Action: "managed_secrets_purge", Path: team, Approved: true}); reply["ok"] != true ||
		len(reply["names"].([]string)) != 0 {
		t.Fatal("confirmed purge did not clear the current team")
	}
}
