package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func generateKeyringPassword() event {
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return failure("keyring_generation_failed", nil)
	}
	defer clear(entropy[:])
	return event{"ok": true, "password": base64.RawURLEncoding.EncodeToString(entropy[:])}
}

func (b *bridge) authenticate(req request) event {
	if req.Password == "" {
		return failure("authentication_required", nil)
	}
	if b.engine != nil {
		hash := sha256.Sum256([]byte(req.Password))
		if subtle.ConstantTimeCompare(b.passwordHash[:], hash[:]) != 1 {
			return failure("authentication_failed", nil)
		}
		return nil
	}
	if req.Action != "keyring_unlock" && req.Action != "keyring_initialize" && !(req.Action == "keyring_reset" && req.Approved) {
		return failure("authentication_required", nil)
	}

	lock, err := os.OpenFile(filepath.Join(config.HomeDir(), ".fedlite-mobile.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return failure("authentication_failed", nil)
	}
	defer func() {
		if b.lock != lock {
			_ = lock.Close()
		}
	}()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return failure("engine_in_use", nil)
	}

	_, statErr := os.Lstat(filepath.Join(config.HomeDir(), ".fedlite", "keystore.enc.json"))
	fresh := errors.Is(statErr, os.ErrNotExist)
	if fresh && req.Action != "keyring_initialize" {
		return failure("keyring_uninitialized", nil)
	}
	if !fresh && req.Action == "keyring_initialize" {
		return failure("keyring_exists", nil)
	}
	if !fresh && statErr != nil {
		return failure("authentication_failed", nil)
	}

	keystore := config.NewKeystore(nil, false)
	if req.Action == "keyring_reset" {
		if err := keystore.ResetFallbackKeystore(req.Password); err != nil {
			return failure("authentication_failed", nil)
		}
	} else if err := keystore.Unlock(req.Password); err != nil {
		return failure("authentication_failed", nil)
	}
	if fresh {
		// Persist even an empty keystore before allowing any engine action.
		if err := keystore.Set("mobile_initialized", "1"); err != nil {
			return failure("authentication_failed", nil)
		}
	}
	workspace := filepath.Join(config.HomeDir(), "FedLiteWorkspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return failure("initialization_failed", err)
	}
	engine, err := orchestrator.New(workspace, b.hooks)
	if err != nil {
		return failure("initialization_failed", err)
	}
	if err := engine.Keystore.Unlock(req.Password); err != nil {
		_ = engine.Close()
		return failure("authentication_failed", nil)
	}
	// Earlier mobile releases discarded the marker required by Fedlite's runner.
	for _, agent := range engine.Agents.AllAgents() {
		agent.UseBackup = false
		if llm.IsChatGPTOAuthAgent(agent) && engine.Keystore.GetAgentAPIKey(agent.Name, false) == "" {
			if err := engine.Keystore.SetAgentAPIKey(agent.Name, false, llm.ChatGPTOAuthMarkerKey); err != nil {
				_ = engine.Close()
				return failure("initialization_failed", err)
			}
		}
	}
	b.engine = engine
	b.configureVideoDictation(engine)
	b.hooks.paths.Store(engine.Paths)
	b.passwordHash = sha256.Sum256([]byte(req.Password))
	b.lock = lock
	b.initializeMCP()
	return nil
}
