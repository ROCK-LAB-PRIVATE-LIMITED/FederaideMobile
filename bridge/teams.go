package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/gitrepo"
	"github.com/rock-lab/fedlite/internal/mesh"
	"github.com/rock-lab/fedlite/internal/teamgit"
)

// The WebView sends replacements only. A blank credential retains its keystore entry.
type teamForm struct {
	AllowPublicRelay bool
	WorkspaceRemote  string
	WorkspaceUser    string
	WorkspacePAT     string
	Remote           string
	Relay            string
	GitUser          string
	GitPAT           string
	RelayUser        string
	RelayPAT         string
	Seed             string
	Identity         *string
}

func validGitURL(value string) bool {
	if value == "" {
		return true
	}
	_, err := gitauth.ValidateRemoteURL(value)
	return err == nil
}

// Check both destinations before cloning, writing settings or changing the
// keyring. Workspace remotes can be public.
func checkTeamAccess(f teamForm) (teamgit.CheckedRemote, event) {
	var empty teamgit.CheckedRemote
	if !validGitURL(f.Remote) || !validGitURL(f.Relay) || !validGitURL(f.WorkspaceRemote) {
		return empty, failure("team_invalid_url", nil)
	}
	ctx := context.Background()
	checked, err := teamgit.CheckRemote(ctx, f.Remote)
	if err != nil {
		return empty, accessFailure(err)
	}
	if f.Relay != "" && !f.AllowPublicRelay {
		if err := gitauth.CheckRepositoryAccess(ctx, f.Relay, true); err != nil {
			return empty, accessFailure(err)
		}
	}
	return checked, nil
}

func accessFailure(err error) event {
	if access, ok := err.(gitauth.AccessError); ok {
		return failure(string(access), nil)
	}
	return failure("team_invalid_url", nil)
}

func (f teamForm) secrets() map[string]string {
	return map[string]string{"git_user_": f.GitUser, "git_pat_": f.GitPAT, "mesh_relay_user_": f.RelayUser, "mesh_relay_pat_": f.RelayPAT, "mesh_seed_": f.Seed}
}

func (b *bridge) saveTeamDetails(dir string, f teamForm) error {
	paths, ks := b.engine.Paths, b.engine.Keystore
	tag := config.TeamTagForDir(dir)
	previousRemote, _ := teamgit.TeamGitRemote(paths, nil, dir)
	previousRelay, _ := mesh.RelayRemote(paths, nil, dir)
	for _, remote := range []struct {
		prefix, usernamePrefix, username, suppliedURL, previousURL, token string
	}{
		{"git_pat_", "git_user_", f.GitUser, f.Remote, previousRemote, f.GitPAT},
		{"mesh_relay_pat_", "mesh_relay_user_", f.RelayUser, f.Relay, previousRelay, f.RelayPAT},
	} {
		target := remote.previousURL
		if remote.suppliedURL != "" {
			var err error
			target, err = gitauth.ValidateRemoteURL(remote.suppliedURL)
			if err != nil {
				return err
			}
		}
		pat := strings.TrimSpace(remote.token)
		if pat == "" && target == remote.previousURL {
			continue
		}
		if target == "" {
			return errors.New("remote required for Git token")
		}
		// Replace or invalidate the credential before publishing the new URL.
		// An old, unscoped PAT must never be claimed by a changed destination.
		if err := gitauth.SaveToken(ks, remote.prefix+tag, target, []byte(pat)); err != nil {
			return err
		}
		marker := "0"
		if pat != "" {
			marker = "1"
		}
		if err := ks.Set("mobile_present_"+remote.prefix+tag, marker); err != nil {
			return err
		}
		if target != remote.previousURL && strings.TrimSpace(remote.username) == "" {
			if err := ks.Delete(remote.usernamePrefix + tag); err != nil {
				return err
			}
			if err := ks.Set("mobile_present_"+remote.usernamePrefix+tag, "0"); err != nil {
				return err
			}
		}
	}
	for prefix, input := range map[string]string{"git_user_": f.GitUser, "mesh_relay_user_": f.RelayUser, "mesh_seed_": f.Seed} {
		if value := strings.TrimSpace(input); value != "" {
			if err := ks.Set(prefix+tag, value); err != nil {
				return err
			}
			if err := ks.Set("mobile_present_"+prefix+tag, "1"); err != nil {
				return err
			}
		}
	}
	if f.Identity != nil {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		if fi, err := root.Lstat("README.md"); err == nil && !fi.Mode().IsRegular() {
			return errors.New("invalid charter")
		}
		return root.WriteFile("README.md", []byte(*f.Identity), 0644)
	}
	return nil
}

func (b *bridge) teamDetails(team event) event {
	team = maps.Clone(team)
	dir := team["path"].(string)
	ts := b.engine.Paths.LoadTeamSettingsAt(dir)
	set := map[string]bool{"Remote": ts.RemoteURL != "", "Relay": ts.MeshRelayURL != "" || config.LoadGlobalSettings().MeshRelayURL != ""}
	tag := config.TeamTagForDir(dir)
	for prefix := range (teamForm{}).secrets() {
		marker, _ := b.engine.Keystore.Get("mobile_present_" + prefix + tag)
		set[prefix] = marker == "1"
	}
	team["git_missing"] = !termuxGitAvailable()
	team["workspace_configured"] = ts.WorkspaceRemote != ""
	team["workspace_path"] = config.WorkspaceForTeam(dir)
	if ts.WorkspaceRemote != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		remote := gitrepo.WorkspaceRemoteSettings(ctx, b.engine.Paths, b.engine.Keystore, dir)
		cancel()
		set["WorkspaceRemote"], set["WorkspaceUser"], set["WorkspacePAT"] = true, remote.Username != "", remote.HasPAT
	}
	team["configured"] = set
	paths := config.NewPaths(b.engine.Paths.WorkspaceDir())
	paths.SetTeamDir(dir)
	team["peers"] = mesh.PeerTeamNames(paths, dir)
	identity, err := readTeamIdentity(dir)
	team["identity"] = identity
	team["identity_unavailable"] = err != nil
	return team
}

func readTeamIdentity(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat("README.md")
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", errors.New("charter unavailable")
	}
	data, err := root.ReadFile("README.md")
	return string(data), err
}

func uniqueTeamTag(teams []config.TeamEntry, dir string) bool {
	return uniqueTeamTagExcept(teams, dir, "")
}

func uniqueTeamTagExcept(teams []config.TeamEntry, dir, movingFrom string) bool {
	for _, team := range teams {
		other := config.ExpandPath(team.Path)
		if other != movingFrom && other != dir && config.TeamTagForDir(other) == config.TeamTagForDir(dir) {
			return false
		}
	}
	return true
}

// Clone with a credential-free origin. Git gets the PAT only through Fedlite's broker.
func cloneTeam(dir string, f teamForm, onCompromised func()) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(entries) != 0 {
		return errors.New("destination occupied")
	}
	if f.Remote == "" {
		return errors.New("missing remote")
	}
	if _, err := teamgit.CheckRemote(context.Background(), f.Remote); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err = gitauth.RunRemote(ctx, filepath.Dir(dir), f.Remote, f.GitUser, []byte(f.GitPAT), onCompromised, []string{"clone"}, dir)
	if err != nil {
		return err
	}
	repo, err := gitrepo.Open(ctx, dir, false)
	if err != nil {
		return err
	}
	if err := repo.Do(ctx, "remote", "set-url", "origin", f.Remote); err != nil {
		return err
	}
	// An empty remote can accept a new team. A dangling default branch
	// with existing commits must never masquerade as an empty team.
	if repo.Do(ctx, "rev-parse", "--verify", "HEAD") == nil {
		return nil
	}
	refs, err := exec.CommandContext(ctx, "git", "-C", dir, "for-each-ref", "--format=%(refname:strip=3)", "refs/remotes/origin/").Output()
	if err != nil {
		return err
	}
	branches := strings.Fields(string(refs))
	if len(branches) == 0 {
		return nil
	}
	if len(branches) != 1 || strings.HasPrefix(branches[0], "-") {
		return errors.New("ambiguous remote default branch")
	}
	return repo.Do(ctx, "checkout", "-b", branches[0], "--track", "refs/remotes/origin/"+branches[0])
}

func (b *bridge) teamOperation(req request) event {
	if b.engine.IsBusy() {
		return failure("engine_busy", nil)
	}
	teams := b.teams()
	for _, team := range teams {
		if team["path"] != req.Path {
			continue
		}
		if !uniqueTeamTag(config.LoadGlobalSettings().RegisteredTeams, req.Path) {
			return failure("team_tag_collision", nil)
		}
		if !termuxGitAvailable() {
			return failure("team_git_missing", nil)
		}
		e := b.engine
		onAlert := func(text string) {
			if text == gitauth.PublicTeam.Error() || text == gitauth.UnknownTeam.Error() {
				return
			}
			b.hooks.emit(event{"type": "error", "code": "ide_git_credential_alert"})
		}
		var ok bool
		switch req.Operation {
		case "workspace_off", "workspace_pull", "workspace_push", "workspace_sync":
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			op := strings.TrimPrefix(req.Operation, "workspace_")
			var err error
			if op == "off" {
				err = gitrepo.SaveWorkspaceRemote(ctx, e.Paths, e.Keystore, req.Path, "", "", nil)
			} else {
				err = gitrepo.WorkspaceOperation(ctx, e.Paths, e.Keystore, req.Path, op, e.RedactChatText(config.LoadGlobalSettings().UserName+" workspace checkpoint"), func() { onAlert("") })
			}
			if err != nil {
				return failure("workspace_git_failed", nil)
			}
			ok = true
		case "peers", "publish":
			if url, _ := mesh.RelayRemote(e.Paths, nil, req.Path); url == "" {
				return failure("relay_missing", nil)
			}
			if req.Operation == "peers" {
				if !mesh.SyncRelayRepo(e.Paths, e.Keystore, req.Path, onAlert) {
					return failure("relay_refresh_failed", nil)
				}
				ok = true
				break
			}
			name := team["name"].(string)
			if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
				return failure("invalid_team", nil)
			}
			identity, err := readTeamIdentity(req.Path)
			if err != nil {
				return failure("relay_identity_failed", nil)
			}
			ok = mesh.PublishTeamManifest(e.Paths, e.Keystore, name, identity, req.Path, "", onAlert)
			if !ok {
				return failure("relay_publish_failed", nil)
			}
		case "pull", "push", "sync", "keep_local", "keep_remote":
			action := req.Operation
			var expected, conflict *teamgit.Conflict
			if action == "keep_local" || action == "keep_remote" {
				expected = b.hooks.takeConflict(req)
				if expected == nil {
					return failure("team_git_changed", nil)
				}
				if action == "keep_local" {
					action = "force-push"
				} else {
					action = "hard-reset-remote"
				}
			}
			if _, err := os.Stat(filepath.Join(req.Path, ".git")); err != nil {
				return failure("team_repo_missing", nil)
			}
			var msg string
			if req.Path == e.Paths.TeamDir() {
				ok, msg, conflict = e.TeamGitAction(req.Path, action, expected)
			} else {
				ctx := b.ctx
				if ctx == nil {
					ctx = context.Background()
				}
				ok, msg, conflict = teamgit.SyncWithConflict(ctx, e.Paths, e.Keystore, e.DB, action, req.Path, onAlert, expected)
			}
			for _, code := range []gitauth.AccessError{gitauth.PublicTeam, gitauth.UnknownTeam} {
				if !ok && msg == code.Error() {
					return accessFailure(code)
				}
			}
			if conflict != nil {
				b.hooks.OnTeamGitConflict(*conflict)
			}
			if !ok && expected != nil {
				return failure("team_git_changed", nil)
			}
			if !ok && msg == "CONFLICT" {
				if conflict == nil {
					return failure("team_git_unmerged", nil)
				}
				return failure("team_conflict", nil)
			}
		default:
			return failure("invalid_team", nil)
		}
		if !ok {
			return failure("team_operation_failed", nil)
		}
		return event{"ok": true, "operation": req.Operation, "teams": teams, "editing_team": b.teamDetails(team)}
	}
	return failure("invalid_team", nil)
}
