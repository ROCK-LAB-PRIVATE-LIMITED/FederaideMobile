package main

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/mesh"
	"github.com/rock-lab/fedlite/internal/teamgit"
)

// The WebView sends replacements only. A blank credential retains its keystore entry.
type teamForm struct {
	Remote    string
	Relay     string
	GitUser   string
	GitPAT    string
	RelayUser string
	RelayPAT  string
	Seed      string
	Identity  *string
}

func publicGitURL(value string) bool {
	if value == "" {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(value, "?#\\\r\n\t ")
}

func (f teamForm) secrets() map[string]string {
	return map[string]string{"git_user_": f.GitUser, "git_pat_": f.GitPAT, "mesh_relay_user_": f.RelayUser, "mesh_relay_pat_": f.RelayPAT, "mesh_seed_": f.Seed}
}

func (b *bridge) saveTeamDetails(dir string, f teamForm) error {
	ks := b.engine.Keystore
	tag := config.TeamTagForDir(dir)
	for prefix, input := range f.secrets() {
		if value := strings.TrimSpace(input); value != "" {
			if err := ks.Set(prefix+tag, value); err != nil {
				return err
			}
			// A separate presence marker avoids reading credentials when opening Teams.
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
	_, gitErr := exec.LookPath("git")
	team["git_missing"] = gitErr != nil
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
	for _, team := range teams {
		other := config.ExpandPath(team.Path)
		if other != dir && config.TeamTagForDir(other) == config.TeamTagForDir(dir) {
			return false
		}
	}
	return true
}

// Clone with a credential-free origin. Git gets the PAT only through Fedlite's broker.
func cloneTeam(dir string, f teamForm) error {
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
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	user := strings.TrimSpace(f.GitUser)
	if user == "" {
		user = "git"
	}
	return gitauth.WithAskpassContext(ctx, f.GitPAT, nil, func(env []string) error {
		cmd := exec.CommandContext(ctx, "git", "-c", "credential.helper=", "-c", "credential.username="+user, "clone", "--", f.Remote, dir)
		cmd.Env = env
		return cmd.Run()
	})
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
		if _, err := exec.LookPath("git"); err != nil {
			return failure("team_git_missing", nil)
		}
		e := b.engine
		var ok bool
		switch req.Operation {
		case "peers":
			ok = mesh.SyncRelayRepo(e.Paths, e.Keystore, req.Path, nil)
		case "publish":
			name := team["name"].(string)
			if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
				return failure("invalid_team", nil)
			}
			identity, err := readTeamIdentity(req.Path)
			if err != nil {
				return failure("team_operation_failed", nil)
			}
			ok = mesh.PublishTeamManifest(e.Paths, e.Keystore, name, identity, req.Path, "", nil)
		case "pull", "push", "sync":
			if _, err := os.Stat(filepath.Join(req.Path, ".git")); err != nil {
				return failure("team_repo_missing", nil)
			}
			var msg string
			ok, msg = teamgit.SyncTeamRemote(e.Paths, e.Keystore, e.DB, req.Operation, req.Path, nil)
			if !ok && msg == "CONFLICT" {
				return failure("team_conflict", nil)
			}
			if ok && req.Path == e.Paths.TeamDir() && req.Operation != "push" {
				e.Agents.LoadAgents()
				e.Sessions.SyncAllSessions()
			}
		default:
			return failure("invalid_team", nil)
		}
		if !ok {
			return failure("team_operation_failed", nil)
		}
		return event{"ok": true, "teams": teams, "editing_team": b.teamDetails(team)}
	}
	return failure("invalid_team", nil)
}
