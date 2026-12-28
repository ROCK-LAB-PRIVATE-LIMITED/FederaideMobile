package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/tools"
)

var errIDELimit = errors.New("editor limit")

// The shared renderer has different defaults and execution tabs.
var mobileFile = config.IDELimit{Key: "file", Bytes: true, Default: 1 << 20}
var mobileRuns = config.IDELimit{Key: "runs", Default: 8}
var mobileLimits = []config.IDELimit{
	mobileFile, config.ImageSearchCount, config.EditorLines, config.SelectionCopy, config.SelectionEntries,
	{Key: "tabs", Default: 12}, mobileRuns,
	{Key: "csv_rows", Default: 10000}, {Key: "csv_columns", Default: 500},
	{Key: "csv_undo", Default: 25}, {Key: "csv_paste_chars", Default: 1048576},
	{Key: "diff_chars", Default: 160000}, {Key: "highlight_chars", Default: 160000},
}

func mobileLimitValues(limits config.IDELimits) config.IDELimits {
	result := config.IDELimits{}
	for _, spec := range mobileLimits {
		n := spec.Value(limits, false)
		if n == math.MaxInt {
			n = 0
		}
		result[spec.Key] = int64(n)
	}
	return result
}

func ideLimitCommand(text string) event {
	values, spec, _, err := config.ApplyIDELimits(mobileLimits, strings.Fields(text))
	if err == config.ErrInvalidIDELimit {
		return failure("ide_limits_usage", nil)
	}
	if err != nil {
		return failure("ide_save_failed", err)
	}
	return event{"ok": true, "limits": mobileLimitValues(values), "key": spec.Key, "defaults": mobileLimitValues(nil)}
}

// Keep at most one partial save. A new transfer supersedes an interrupted
// one. Only a complete, ordered upload enters the normal revision-checked save.
type ideUpload struct {
	id, workspace, path, revision string
	next                          int
	text                          strings.Builder
}

func (b *bridge) appendIDEPart(req request, workspace, path string) (string, event) {
	if req.SessionID == "" || req.Page < 0 || (req.Operation != "more" && req.Operation != "finish") {
		return "", failure("ide_save_failed", nil)
	}
	if req.Page == 0 {
		b.ideUpload = &ideUpload{id: req.SessionID, workspace: workspace, path: path, revision: req.Revision}
	}
	u := b.ideUpload
	if u == nil || u.id != req.SessionID || u.workspace != workspace || u.path != path || u.revision != req.Revision || u.next != req.Page {
		return "", failure("ide_save_failed", nil)
	}
	limit := mobileFile.Value(config.LoadGlobalSettings().IDELimits, false)
	if len(req.Text) > limit-u.text.Len() {
		b.ideUpload = nil
		return "", failure("ide_limit_exceeded", nil)
	}
	u.text.WriteString(req.Text)
	u.next++
	if req.Operation == "more" {
		return "", event{"ok": true}
	}
	b.ideUpload = nil
	return u.text.String(), nil
}

type ideRunner struct {
	Executable string `json:"executable"`
	Flags      string `json:"flags"`
}

var ideExtensions = map[string]string{
	".py": "python", ".go": "go", ".js": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".sh": "bash", ".bash": "bash", ".ps1": "powershell", ".bat": "batch", ".cmd": "batch",
	".jl": "julia", ".nim": "nim", ".zig": "zig", ".c": "c", ".cc": "cpp", ".cpp": "cpp", ".cxx": "cpp",
	".rs": "rust", ".f": "fortran", ".f90": "fortran", ".html": "html", ".htm": "html",
	".lua": "lua", ".rb": "ruby", ".php": "php", ".pl": "perl", ".ts": "typescript", ".mts": "typescript",
}

func ideDefaults(team string) map[string]ideRunner {
	file := "\"{file}\""
	build := file + " -o \"{output}\" && \"{output}\""
	python := filepath.Join(team, "defaultVenv", "bin", "python")
	if _, err := os.Stat(python); err != nil {
		python = "python3"
	}
	return map[string]ideRunner{
		"python": {python, "-u " + file}, "go": {"go", "run " + file}, "javascript": {"node", file},
		"bash": {"bash", file}, "powershell": {"pwsh", "-NoProfile -File " + file}, "batch": {}, "html": {},
		"julia": {"julia", file}, "nim": {"nim", "c -r " + file}, "zig": {"zig", "run " + file},
		"c": {"clang", build}, "cpp": {"clang++", build}, "rust": {"rustc", build}, "fortran": {"gfortran", build},
		"lua": {"lua", file}, "ruby": {"ruby", file}, "php": {"php", file}, "perl": {"perl", file},
		"typescript": {"tsx", file},
	}
}

func ideSettingsPath() string { return filepath.Join(config.SysDir(), "ide_run.json") }

func loadIDERunners() (map[string]ideRunner, error) {
	configs := make(map[string]ideRunner)
	data, err := os.ReadFile(ideSettingsPath())
	if os.IsNotExist(err) {
		return configs, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &configs); err != nil {
		return nil, err
	}
	if configs == nil {
		configs = make(map[string]ideRunner)
	}
	return configs, nil
}

func (b *bridge) ideSettings(req request) event {
	configs, err := loadIDERunners()
	if err != nil {
		return failure("ide_settings_failed", err)
	}
	defaults := ideDefaults(b.engine.Paths.TeamDir())
	if req.Action == "ide_save_settings" {
		if _, ok := defaults[req.Name]; !ok {
			return failure("ide_settings_failed", nil)
		}
		if req.Operation == "reset" {
			delete(configs, req.Name)
		} else {
			var runner ideRunner
			if err := json.Unmarshal(req.Settings, &runner); err != nil {
				return failure("ide_settings_failed", err)
			}
			runner.Executable = strings.TrimSpace(runner.Executable)
			if len(runner.Executable) > 4096 || len(runner.Flags) > 4096 || strings.ContainsAny(runner.Executable+runner.Flags, "\x00\r\n") {
				return failure("ide_settings_failed", nil)
			}
			configs[req.Name] = runner
		}
		data, err := json.MarshalIndent(configs, "", "  ")
		if err == nil {
			err = config.AtomicWriteFile(ideSettingsPath(), data, 0600)
		}
		if err != nil {
			return failure("ide_settings_failed", err)
		}
	}
	for name := range defaults {
		if runner, ok := configs[name]; ok {
			defaults[name] = runner
		}
	}
	return event{"ok": true, "runners": defaults}
}

func ideWorkspacePath(workspace, path string) (string, error) {
	if path == "" {
		return ".", nil
	}
	if filepath.IsAbs(path) {
		relative, err := filepath.Rel(workspace, path)
		if err != nil {
			return "", err
		}
		path = relative
	}
	if !filepath.IsLocal(path) || strings.ContainsAny(path, "\x00\r\n") {
		return "", os.ErrInvalid
	}
	return filepath.Clean(path), nil
}

func ideRevision(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

var errIDEUnsupported = errors.New("unsupported IDE file")
var errIDEConflict = errors.New("IDE file changed")

func readIDEFile(root *os.Root, path string) ([]byte, os.FileMode, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	limits := config.LoadGlobalSettings().IDELimits
	limit := mobileFile.Value(limits, false)
	if info.Size() > int64(limit) {
		return nil, 0, errIDELimit
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errIDEUnsupported
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, min(int64(limit), math.MaxInt64-1)+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > limit || bytes.Count(data, []byte{'\n'}) >= config.EditorLines.Value(limits, false) {
		return nil, 0, errIDELimit
	}
	if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		return nil, 0, errIDEUnsupported
	}
	return data, info.Mode().Perm(), nil
}

func saveIDEFile(root *os.Root, path, text, revision string) error {
	limits := config.LoadGlobalSettings().IDELimits
	if len(text) > mobileFile.Value(limits, false) || strings.Count(text, "\n") >= config.EditorLines.Value(limits, false) {
		return errIDELimit
	}
	if !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 {
		return errIDEUnsupported
	}
	if revision == "" {
		if _, err := root.Lstat(path); !os.IsNotExist(err) {
			if err != nil {
				return err
			}
			return errIDEConflict
		}
	}
	mode := os.FileMode(0644)
	checkRevision := func() error {
		data, permissions, err := readIDEFile(root, path)
		if os.IsNotExist(err) || errors.Is(err, errIDEUnsupported) || err == nil && ideRevision(data) != revision {
			return errIDEConflict
		}
		mode = permissions
		return err
	}
	if revision != "" {
		if err := checkRevision(); err != nil {
			return err
		}
	}
	var salt [12]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return err
	}
	temp := filepath.Join(filepath.Dir(path), ".federaide-edit-"+hex.EncodeToString(salt[:]))
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	_, err = io.WriteString(file, text)
	if err == nil && revision != "" {
		err = file.Chmod(mode)
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if revision == "" {
		parent, err := root.Open(filepath.Dir(path))
		if err != nil {
			return err
		}
		defer parent.Close()
		if err := renameIDEEntry(parent, filepath.Base(temp), parent, filepath.Base(path)); errors.Is(err, os.ErrExist) {
			return errIDEConflict
		} else {
			return err
		}
	}
	if err := checkRevision(); err != nil {
		return err
	}
	return root.Rename(temp, path)
}

func (b *bridge) ide(req request) event {
	switch req.Action {
	case "ide_limits":
		return ideLimitCommand(req.Text)
	case "ide_get_settings", "ide_save_settings":
		return b.ideSettings(req)
	case "ide_write", "ide_resize", "ide_stop":
		if run := b.ideRuns[req.SessionID]; run != nil {
			req.Action = map[string]string{"ide_write": "terminal_write", "ide_resize": "terminal_resize", "ide_stop": "terminal_close"}[req.Action]
			if req.Action == "terminal_close" {
				delete(b.ideRuns, req.SessionID)
			}
			return terminalIO(run, req)
		}
		return failure("terminal_session_closed", nil)
	}

	workspace := b.engine.Paths.WorkspaceDir()
	if req.Workspace != "" && req.Workspace != workspace {
		return failure("ide_workspace_changed", nil)
	}
	if req.Action == "ide_copy" {
		return b.ideCopySelection(workspace, req.Args)
	}
	path, err := ideWorkspacePath(workspace, req.Path)
	if err != nil {
		return failure("invalid_workspace", err)
	}
	switch req.Action {
	case "ide_share":
		if len(req.Args) > 0 {
			secrets, err := b.engine.Keystore.ManagedSecretFilter(b.engine.Paths.TeamDir())
			if err != nil {
				return failure("share_file_failed", nil)
			}
			return shareIDESelection(workspace, req.Args, secrets)
		}
		req.Action, req.Path = "prepare_share", path
		return b.workspace(req)
	case "ide_zip":
		return compressIDESelection(workspace, path, req.Args)
	case "ide_paste":
		if b.engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		return pasteIDESelection(b.ctx, workspace, path, req.Args, req.Operation)
	case "ide_delete":
		if b.engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		req.Action, req.Path = "delete_workspace_item", path
		return b.workspace(req)
	case "ide_clear_exports":
		req.Action = "clear_workspace_cache"
		return b.workspace(req)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return failure("workspace_failed", err)
	}
	defer root.Close()
	if req.Action == "ide_mkdir" {
		if b.engine.IsBusy() {
			return failure("engine_busy", nil)
		}
		if err := root.Mkdir(path, 0o755); err != nil {
			return failure("ide_mkdir_failed", err)
		}
		return event{"ok": true, "workspace": workspace, "path": path}
	}
	info, statErr := root.Stat(path)
	switch req.Action {
	case "ide_open":
		if statErr == nil && info.IsDir() {
			// Directory browsing is the same confined listing used by the workspace picker.
			req.Action, req.Path = "list_workspace", path
			result := b.workspace(req)
			result["workspace"], result["path"], result["directory"] = workspace, path, true
			return result
		}
		if statErr == nil && info.Mode().IsRegular() {
			switch filepath.Ext(strings.ToLower(path)) {
			case ".pdf":
				return event{"ok": true, "workspace": workspace, "path": path, "media_kind": "pdf"}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".avif":
				return event{"ok": true, "workspace": workspace, "path": path, "media_kind": "image"}
			}
		}
		data, _, err := readIDEFile(root, path)
		if errors.Is(err, errIDELimit) {
			return failure("ide_limit_exceeded", nil)
		}
		if errors.Is(err, errIDEUnsupported) {
			return failure("ide_file_unsupported", nil)
		}
		if err != nil {
			return failure("ide_open_failed", err)
		}
		return event{"ok": true, "workspace": workspace, "path": path, "text": string(data), "revision": ideRevision(data),
			"language": ideExtensions[strings.ToLower(filepath.Ext(path))]}
	case "ide_save", "ide_save_part":
		if req.Action == "ide_save_part" {
			text, reply := b.appendIDEPart(req, workspace, path)
			if reply != nil {
				return reply
			}
			req.Text = text
		}
		err := saveIDEFile(root, path, req.Text, req.Revision)
		if errors.Is(err, errIDEConflict) {
			return failure("ide_file_conflict", nil)
		}
		if errors.Is(err, errIDELimit) {
			return failure("ide_limit_exceeded", nil)
		}
		if errors.Is(err, errIDEUnsupported) {
			return failure("ide_file_unsupported", nil)
		}
		if err != nil {
			return failure("ide_save_failed", err)
		}
		return event{"ok": true, "workspace": workspace, "path": path, "revision": ideRevision([]byte(req.Text)),
			"language": ideExtensions[strings.ToLower(filepath.Ext(path))]}
	case "ide_run":
		data, _, err := readIDEFile(root, path)
		if errors.Is(err, errIDELimit) {
			return failure("ide_limit_exceeded", nil)
		}
		if err != nil {
			return failure("ide_open_failed", err)
		}
		if ideRevision(data) != req.Revision {
			return failure("ide_file_conflict", nil)
		}
		absolute, err := filepath.EvalSymlinks(filepath.Join(workspace, path))
		if err != nil {
			return failure("ide_open_failed", err)
		}
		resolvedRoot, err := filepath.EvalSymlinks(workspace)
		if err != nil {
			return failure("invalid_workspace", err)
		}
		if _, err := ideWorkspacePath(resolvedRoot, absolute); err != nil {
			return failure("invalid_workspace", err)
		}
		return b.startIDERun(req, absolute)
	default:
		return failure("unknown_action", nil)
	}
}

func (b *bridge) ideCopySelection(workspace string, args []string) event {
	if len(args) == 0 {
		return failure("ide_copy_failed", nil)
	}
	base, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return failure("invalid_workspace", err)
	}
	withinWorkspace := func(path string) bool {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return false
		}
		_, err = ideWorkspacePath(base, real)
		return err == nil
	}
	roots := make([]string, 0, len(args))
	for _, arg := range args {
		path, err := ideWorkspacePath(base, arg)
		if err != nil || !withinWorkspace(filepath.Join(base, path)) {
			return failure("invalid_workspace", err)
		}
		roots = append(roots, filepath.Join(base, path))
	}
	selection, err := tools.CollectTextSelection(b.ctx, base, roots, withinWorkspace, false, false)
	if err != nil {
		return failure("ide_copy_failed", err)
	}
	if selection.Files == 0 {
		return failure("ide_copy_failed", nil)
	}
	return event{"ok": true, "text": selection.Text, "limited": selection.Limited}
}

func removeIDEOutput(dir string) {
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (b *bridge) startIDERun(req request, path string) event {
	if !validTerminalSize(req) {
		return failure("invalid_terminal_size", nil)
	}
	if !strings.HasPrefix(req.SessionID, "ide-") || len(req.SessionID) > 80 {
		return failure("ide_run_failed", nil)
	}
	if b.ideRuns == nil {
		b.ideRuns = make(map[string]*mobileTerminal)
	}
	for id, run := range b.ideRuns {
		select {
		case <-run.done:
			delete(b.ideRuns, id)
		default:
		}
	}
	if len(b.ideRuns) >= mobileRuns.Value(config.LoadGlobalSettings().IDELimits, false) || b.ideRuns[req.SessionID] != nil {
		return failure("ide_run_limit", nil)
	}
	language := ideExtensions[strings.ToLower(filepath.Ext(path))]
	configs, err := loadIDERunners()
	if err != nil {
		return failure("ide_settings_failed", err)
	}
	team := b.engine.Paths.TeamDir()
	runner, configured := configs[language]
	if !configured {
		runner = ideDefaults(team)[language]
	}
	if runner.Executable == "" {
		return failure("ide_no_runner", nil)
	}
	shell, err := mobileShellCommand(runtime.GOOS, os.Getenv("PREFIX"))
	if err != nil {
		return failure("ide_run_failed", err)
	}
	var temp string
	if strings.Contains(runner.Flags, "{output}") {
		temp, err = os.MkdirTemp("", "fedlite-run-")
		if err != nil {
			return failure("ide_run_failed", err)
		}
	}
	env := []string{"TERM=xterm-256color", "FEDLITE_IDE_EXECUTABLE=" + runner.Executable,
		"FEDLITE_IDE_FILE=" + path, "FEDLITE_IDE_FILE_NO_EXT=" + strings.TrimSuffix(path, filepath.Ext(path))}
	if temp != "" {
		env = append(env, "FEDLITE_IDE_OUTPUT="+filepath.Join(temp, "run"))
	}
	command := "\"$FEDLITE_IDE_EXECUTABLE\" " + expandIDEFlags(runner.Flags)
	pty, err := tools.StartInteractivePTY(shell, env, filepath.Dir(path), team, req.Cols, req.Rows)
	if err != nil {
		removeIDEOutput(temp)
		return failure("ide_run_failed", err)
	}
	run := &mobileTerminal{id: req.SessionID, label: filepath.Base(path), pty: pty, input: make(chan string, 64), done: make(chan struct{}),
		workspace: filepath.Dir(path), executable: runner.Executable, cleanup: func() { removeIDEOutput(temp) }}
	b.ideRuns[run.id] = run
	run.attach(b.hooks.emit)
	// Run as a foreground job in the tab's shell, which remains available
	// for inspection and input after the selected program returns.
	run.input <- command + "\r"
	go run.run(b.hooks.emit)
	return event{"ok": true, "session_id": run.id}
}

// Substitute shell variables instead of interpolating file names into shell syntax.
func expandIDEFlags(flags string) string {
	var out strings.Builder
	var quote byte
	for i := 0; i < len(flags); {
		c := flags[i]
		if c == '\\' && quote != '\'' && i+1 < len(flags) {
			out.WriteString(flags[i : i+2])
			i += 2
			continue
		}
		if c == '"' || c == '\'' {
			if quote == 0 {
				quote = c
			} else if quote == c {
				quote = 0
			}
		}
		token, name := "", ""
		if c == '{' {
			for _, item := range [][2]string{{"{file}", "FILE"}, {"{file_no_ext}", "FILE_NO_EXT"}, {"{output}", "OUTPUT"}} {
				if strings.HasPrefix(flags[i:], item[0]) {
					token, name = item[0], item[1]
					break
				}
			}
		}
		if token == "" {
			out.WriteByte(c)
			i++
			continue
		}
		reference := fmt.Sprintf("${FEDLITE_IDE_%s}", name)
		switch quote {
		case '"':
			out.WriteString(reference)
		case '\'':
			out.WriteString("'\"" + reference + "\"'")
		default:
			out.WriteString("\"" + reference + "\"")
		}
		i += len(token)
	}
	return out.String()
}
