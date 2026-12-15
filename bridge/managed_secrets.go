package main

import (
	"errors"

	"github.com/rock-lab/fedlite/internal/config"
)

func (b *bridge) managedSecrets(req request) event {
	team := b.engine.Paths.TeamDir()
	store := b.engine.Keystore
	var err error
	if req.Action != "managed_secrets_list" {
		if req.Path != team {
			return failure("managed_secrets_team_changed", nil)
		}
		switch req.Action {
		case "managed_secrets_save":
			if len(req.Secret) == 0 {
				return failure("managed_secrets_invalid", nil)
			}
			err = store.UpdateManagedSecret(team, req.Name, req.Secret)
		case "managed_secrets_delete":
			if !req.Approved {
				return failure("managed_secrets_invalid", nil)
			}
			err = store.UpdateManagedSecret(team, req.Name, nil)
		case "managed_secrets_purge":
			if !req.Approved {
				return failure("managed_secrets_invalid", nil)
			}
			err = store.PurgeManagedSecrets(team)
		}
	}
	if errors.Is(err, config.ErrInvalidMnemonic) {
		return failure("managed_secrets_invalid", nil)
	}
	if err != nil {
		return failure("managed_secrets_failed", nil)
	}

	names, err := store.ManagedSecretNames(team)
	if err != nil {
		return failure("managed_secrets_failed", nil)
	}
	return event{"ok": true, "team": team, "names": names}
}
