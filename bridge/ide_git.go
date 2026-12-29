package main

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/gitrepo"
)

type ideGitInput struct {
	Page        int      `json:"page"`
	Tracked     bool     `json:"tracked"`
	Index       bool     `json:"index"`
	Commit      string   `json:"commit"`
	Remote      string   `json:"remote"`
	BaseRemote  string   `json:"base_remote"`
	Branch      string   `json:"branch"`
	Paths       []string `json:"paths"`
	Username    string   `json:"username"`
	PAT         string   `json:"pat"`
	ClearPAT    bool     `json:"clear_pat"`
	AuthorName  string   `json:"author_name"`
	AuthorEmail string   `json:"author_email"`
}

// Only allowlisted error codes leave the bridge. Git diagnostics can include
// repository configuration, command output, or URLs containing credentials.
func ideGitFailure(fallback string, err error) event {
	if err == nil {
		return failure(fallback, nil)
	}
	text := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return failure("ide_git_timeout", nil)
	case strings.Contains(text, "dubious ownership"):
		return failure("ide_git_untrusted", nil)
	case errors.Is(err, syscall.ENOEXEC), strings.Contains(text, "cannot link executable"),
		strings.Contains(text, "error while loading shared libraries"):
		return failure("ide_git_unlaunchable", nil)
	case errors.Is(err, os.ErrPermission), strings.Contains(text, "permission denied"),
		strings.Contains(text, "read-only file system"):
		return failure("ide_git_permission", nil)
	case strings.Contains(text, "bad config line"), strings.Contains(text, "unable to read config file"):
		return failure("ide_git_config", nil)
	case strings.Contains(text, "must be run in a work tree"):
		return failure("ide_git_worktree_required", nil)
	}
	return failure(fallback, nil)
}

func ideGitCommitFailure(err error) event {
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "identity unknown"),
		strings.Contains(text, "unable to auto-detect email address"),
		strings.Contains(text, "no email was given"),
		strings.Contains(text, "no name was given"),
		strings.Contains(text, "empty ident name"):
		return failure("ide_git_author_required", nil)
	case strings.Contains(text, "failed to sign"), strings.Contains(text, "no signing key"),
		strings.Contains(text, "usersigningkey"):
		return failure("ide_git_signing_failed", nil)
	case strings.Contains(text, "nothing to commit"), strings.Contains(text, "no changes added to commit"):
		return failure("ide_git_nothing_staged", nil)
	case strings.Contains(text, "unmerged files"):
		return failure("ide_git_commit_conflicts", nil)
	case strings.Contains(text, "index.lock") && strings.Contains(text, "file exists"):
		return failure("ide_git_index_locked", nil)
	}
	return ideGitFailure("ide_git_commit_failed", err)
}

func termuxGitAvailable() bool {
	path := "git"
	if runtime.GOOS == "android" {
		prefix := os.Getenv("TERMUX__PREFIX")
		if prefix == "" {
			prefix = os.Getenv("PREFIX")
		}
		if !filepath.IsAbs(prefix) {
			return false
		}
		path = filepath.Join(prefix, "bin", "git")
	}
	_, err := exec.LookPath(path)
	return err == nil
}

func (b *bridge) ideGit(req request) event {
	input := req.Git
	if req.Workspace == "" || req.Workspace != b.engine.Paths.WorkspaceDir() {
		return failure("ide_workspace_changed", nil)
	}
	if input.Page < 0 || input.Page > 100000 || len(input.Paths) > 5000 {
		return failure("ide_git_failed", nil)
	}
	if !termuxGitAvailable() {
		return failure("ide_git_missing", nil)
	}
	if b.gitPending.Load() {
		return failure("engine_busy", nil)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 45*time.Second)
	defer cancel()
	workspace, err := filepath.EvalSymlinks(req.Workspace)
	if err != nil {
		return failure("invalid_workspace", nil)
	}
	folder, err := ideWorkspacePath(req.Workspace, req.Path)
	if err != nil {
		return failure("invalid_workspace", nil)
	}
	folder, err = filepath.EvalSymlinks(filepath.Join(workspace, folder))
	if err != nil {
		return failure("invalid_workspace", nil)
	}
	if _, err = ideWorkspacePath(workspace, folder); err != nil {
		return failure("invalid_workspace", nil)
	}
	if gitrepo.ManagedWorkspaceContains(b.engine.Paths, req.Workspace) {
		settings := b.engine.Paths.LoadTeamSettings()
		if settings.WorkspaceRemote == "" || req.Operation == "init" || req.Operation == "remote_save" {
			return failure("workspace_git_disabled", nil)
		}
	}
	repo, err := gitrepo.Open(ctx, folder, true)
	if err != nil {
		return ideGitFailure("ide_git_open_failed", err)
	}
	if repo.Root == "" && req.Operation == "init" && req.Approved {
		if err := gitrepo.Init(ctx, folder); err != nil {
			return ideGitFailure("ide_git_init_failed", err)
		}
		repo, err = gitrepo.Open(ctx, folder, true)
	}
	if err != nil || repo.Root == "" {
		if req.Operation == "snapshot" && err == nil {
			return event{"ok": true, "repository": false}
		}
		return ideGitFailure("ide_git_open_failed", err)
	}
	// Git may report an Android sandbox path through a different symlink
	// alias than the workspace. Compare canonical directory paths.
	repoRoot, err := filepath.EvalSymlinks(repo.Root)
	if err != nil {
		return ideGitFailure("ide_git_open_failed", err)
	}
	root, err := ideWorkspacePath(workspace, repoRoot)
	if err != nil {
		return failure("ide_git_outside_workspace", nil)
	}
	keys := b.engine.Keystore
	result := event{"ok": true, "repository": true, "root": root}
	if req.Operation == "set_author" {
		name, email := strings.TrimSpace(input.AuthorName), strings.TrimSpace(input.AuthorEmail)
		at := strings.IndexByte(email, '@')
		if name == "" || at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 ||
			strings.ContainsAny(name+email, "<>") || strings.ContainsFunc(name+email, unicode.IsControl) ||
			strings.ContainsFunc(email, unicode.IsSpace) {
			return failure("ide_git_author_invalid", nil)
		}
		if err := repo.Do(ctx, "config", "--local", "--replace-all", "user.name", name); err != nil {
			return ideGitFailure("ide_git_author_save_failed", err)
		}
		if err := repo.Do(ctx, "config", "--local", "--replace-all", "user.email", email); err != nil {
			return ideGitFailure("ide_git_author_save_failed", err)
		}
		return result
	}
	if req.Operation == "remote_settings" || req.Operation == "remote_save" {
		settings, err := repo.RemoteSettings(ctx, keys)
		if err != nil {
			return failure("ide_git_remote_failed", nil)
		}
		if req.Operation == "remote_settings" {
			result["remote"] = event{"url": settings.URL, "managed": repo.ManagedRemote(), "has_username": settings.Username != "", "has_pat": settings.HasPAT}
			return result
		}
		if input.BaseRemote != settings.URL {
			return failure("ide_git_remote_failed", nil)
		}
		username := input.Username
		if username == "" && input.Remote == settings.URL {
			username = settings.Username
		}
		if err := repo.SaveRemote(ctx, keys, input.Remote, username, []byte(input.PAT), input.ClearPAT); err != nil {
			if _, blocked := err.(gitauth.AccessError); blocked {
				return accessFailure(err)
			}
			return failure("ide_git_remote_failed", nil)
		}
	}
	if slices.Contains([]string{"fetch", "pull", "push"}, req.Operation) {
		if req.Operation == "push" && !req.Approved {
			return failure("ide_git_failed", nil)
		}
		b.gitPending.Store(true)
		go func() {
			syncCtx, stop := context.WithTimeout(b.ctx, 135*time.Second)
			defer stop()
			compromised := false
			err := repo.Sync(syncCtx, keys, req.Operation, input.Remote, input.Branch, func() { compromised = true })
			reply := event{"type": "response", "action": "ide_git", "value": req.Value, "ok": err == nil}
			if err != nil {
				reply["code"] = "ide_git_remote_failed"
				if code, blocked := err.(gitauth.AccessError); blocked {
					reply["code"] = string(code)
				}
			}
			if compromised {
				b.hooks.emit(event{"type": "error", "code": "ide_git_credential_alert"})
			}
			b.gitPending.Store(false)
			b.hooks.emit(reply)
		}()
		return event{"ok": true, "pending": true}
	}
	snapshot, err := repo.Snapshot(ctx, input.Page)
	if err != nil {
		return ideGitFailure("ide_git_status_failed", err)
	}
	result["snapshot"] = snapshot
	if req.Operation == "snapshot" && input.Tracked {
		paths, limited, err := repo.TrackedFiles(ctx)
		if err != nil {
			return ideGitFailure("ide_git_status_failed", err)
		}
		result["tracked"], result["tracked_truncated"] = paths, limited
	}
	if slices.Contains([]string{"snapshot", "init", "remote_save"}, req.Operation) {
		return result
	}

	files := make([]gitrepo.File, 0, len(input.Paths))
	if len(input.Paths) != 0 {
		selected := make(map[string]bool, len(input.Paths))
		for _, path := range input.Paths {
			selected[path] = true
		}
		for _, file := range snapshot.Files {
			if selected[file.Path] && (file.Staged == input.Index || file.Status == 'U') {
				files = append(files, file)
			}
		}
	}
	text := strings.TrimSpace(req.Text)
	switch req.Operation {
	case "diff", "commit_diff":
		var file *gitrepo.File
		if req.Operation == "commit_diff" {
			commitFiles, truncated, err := repo.CommitFiles(ctx, input.Commit)
			if err != nil {
				return ideGitFailure("ide_git_diff_failed", err)
			}
			result["files"], result["truncated"] = commitFiles, truncated
			files = commitFiles
		}
		if len(input.Paths) != 0 {
			i := slices.IndexFunc(files, func(file gitrepo.File) bool { return file.Path == input.Paths[0] })
			if i == -1 {
				return failure("ide_git_failed", nil)
			}
			file = &files[i]
		}
		var diff gitrepo.Diff
		if req.Operation == "diff" && file == nil && !input.Index {
			diff, err = repo.WorktreeDiff(ctx, snapshot.Files)
		} else {
			diff, err = repo.Diff(ctx, input.Commit, input.Index, file)
		}
		if err != nil {
			return ideGitFailure("ide_git_diff_failed", err)
		}
		result["diff"] = diff
		return result
	case "stage", "unstage", "discard":
		files = slices.DeleteFunc(files, func(f gitrepo.File) bool { return f.Status == 'U' })
		if len(files) == 0 {
			return failure("ide_git_failed", nil)
		}
		switch {
		case req.Operation == "stage" && !input.Index:
			err = repo.Stage(ctx, files)
		case req.Operation == "unstage" && input.Index:
			err = repo.Unstage(ctx, snapshot.Head, files)
		case req.Operation == "discard" && !input.Index && req.Approved:
			err = repo.Discard(ctx, files)
		default:
			return failure("ide_git_failed", nil)
		}
	case "stage_all", "unstage_all":
		err = repo.SetAllStaged(ctx, req.Operation == "stage_all", snapshot.Head)
	case "resolve":
		if len(files) != 1 || files[0].Status != 'U' {
			return failure("ide_git_failed", nil)
		}
		err = repo.StageResolution(ctx, files[0].Path)
	case "commit":
		if text == "" {
			return failure("ide_git_failed", nil)
		}
		err = repo.WithWorkspaceRules(b.engine.Paths).Commit(ctx, keys, text, false)
	case "amend":
		if !req.Approved || text == "" || snapshot.Head == "" {
			return failure("ide_git_failed", nil)
		}
		err = repo.WithWorkspaceRules(b.engine.Paths).Commit(ctx, keys, text, true)
	case "branch", "tag":
		if text == "" || strings.HasPrefix(text, "-") {
			return failure("ide_git_failed", nil)
		}
		if req.Operation == "branch" {
			err = repo.Do(ctx, "branch", "--", text)
		} else {
			if _, err := hex.DecodeString(input.Commit); err != nil || (len(input.Commit) != 40 && len(input.Commit) != 64) {
				return failure("ide_git_failed", nil)
			}
			err = repo.Do(ctx, "tag", "--", text, input.Commit)
		}
	case "checkout", "merge", "delete_branch":
		if !slices.ContainsFunc(snapshot.Branches, func(branch gitrepo.Branch) bool {
			return !branch.Current && branch.Name == input.Branch
		}) || !req.Approved {
			return failure("ide_git_failed", nil)
		}
		switch req.Operation {
		case "checkout":
			err = repo.Do(ctx, "checkout", input.Branch, "--")
		case "merge":
			err = repo.Do(ctx, "merge", "--no-edit", "--", input.Branch)
		case "delete_branch":
			err = repo.Do(ctx, "branch", "-d", "--", input.Branch)
		}
	case "abort_merge":
		if !req.Approved || !snapshot.MergeInProgress {
			return failure("ide_git_failed", nil)
		}
		err = repo.Do(ctx, "merge", "--abort")
	default:
		return failure("ide_git_failed", nil)
	}
	if err != nil {
		if req.Operation == "commit" || req.Operation == "amend" {
			return ideGitCommitFailure(err)
		}
		return ideGitFailure("ide_git_failed", err)
	}
	snapshot, err = repo.Snapshot(ctx, input.Page)
	if err != nil {
		return ideGitFailure("ide_git_status_failed", err)
	}
	result["snapshot"] = snapshot
	return result
}
