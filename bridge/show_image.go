package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/mcp"
	"github.com/rock-lab/fedlite/internal/tools"
	_ "golang.org/x/image/tiff"
)

const mobileDisplayServer = "federaide_app"
const mobileDisplayTool = "show_image"
const displayMediaLimit = 16 << 20

var displayMediaID = regexp.MustCompile(`^[a-f0-9]{32}\.(png|jpg|gif|webp|bmp|ico|avif|svg|pdf)$`)

func isMobileDisplayTool(name string) bool {
	return name == mobileDisplayToolName()
}

func displayToolArguments(args map[string]any) map[string]any {
	display := make(map[string]any, 2)
	for _, field := range []string{"path", "command"} {
		if value, ok := args[field]; ok {
			display[field] = value
		}
	}
	return display
}

func mobileDisplayToolName() string {
	return mobileDisplayToolScopedName(mobileDisplayTool)
}

func mobileDisplayToolScopedName(tool string) string {
	// Fedlite scopes MCP functions by server and remote name.
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s%s", len(mobileDisplayServer), mobileDisplayServer, tool)))
	return fmt.Sprintf("mcp_%s_%s_%x", mobileDisplayServer, tool, sum[:12])
}

func enableMobileDisplayByDefault(agent *config.AgentConfig) bool {
	changed := false
	for _, tool := range []string{mobileDisplayTool, mobileYouTubeTool} {
		name := mobileDisplayToolScopedName(tool)
		if slices.Contains(agent.DisabledTools, name) || slices.Contains(agent.EnabledTools, name) ||
			slices.Contains(agent.AllowedMCPTools, name) {
			continue
		}
		agent.SetToolPermission(name, config.ToolSafe)
		changed = true
	}
	return changed
}

func displayWorkspaceFile() string {
	return filepath.Join(config.SysDir(), "mobile-display-workspace")
}

func (b *bridge) updateDisplayWorkspace() error {
	return config.AtomicWriteFile(displayWorkspaceFile(), []byte(b.engine.Paths.WorkspaceDir()), 0600)
}

func mobileDisplayConfig(raw string) (string, error) {
	command, err := os.Executable()
	if err != nil {
		return "", err
	}
	document := make(map[string]json.RawMessage)
	if err := json.Unmarshal([]byte(raw), &document); err != nil || document == nil {
		return "", errors.New("invalid MCP configuration")
	}
	servers := make(map[string]json.RawMessage)
	if entry := document["mcpServers"]; entry != nil {
		if err := json.Unmarshal(entry, &servers); err != nil {
			return "", err
		}
		if servers == nil {
			servers = make(map[string]json.RawMessage)
		}
	}
	if old := servers[mobileDisplayServer]; old != nil {
		var server mcp.ServerConfig
		if err := json.Unmarshal(old, &server); err != nil || server.URL != "" || len(server.Args) != 1 ||
			server.Args[0] != "--mobile-display-mcp" {
			return "", fmt.Errorf("MCP server name %q is reserved by the mobile app", mobileDisplayServer)
		}
	}
	servers[mobileDisplayServer], err = json.Marshal(mcp.ServerConfig{Command: command, Args: []string{"--mobile-display-mcp"}})
	if err != nil {
		return "", err
	}
	document["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(document)
	return string(data), err
}

func (b *bridge) installMobileDisplay() error {
	if err := b.updateDisplayWorkspace(); err != nil {
		return err
	}
	manager := b.engine.MCP
	raw, err := manager.LoadConfigRaw()
	if err != nil {
		return err
	}
	merged, err := mobileDisplayConfig(raw)
	if err != nil {
		return err
	}
	if raw != merged {
		if err := manager.SaveConfigRaw(merged); err != nil {
			return err
		}
	}
	for _, agent := range b.engine.Agents.AllAgents() {
		if enableMobileDisplayByDefault(&agent) {
			if err := b.engine.Agents.SaveAgent(agent); err != nil {
				return err
			}
		}
	}
	return nil
}

type displayImageArgs struct {
	Path    string `json:"path,omitempty" jsonschema:"Workspace-relative or absolute workspace path. With command, the expected output file."`
	Base64  string `json:"base64,omitempty" jsonschema:"Raw base64 or a base64 data URL containing an image or PDF."`
	Command string `json:"command,omitempty" jsonschema:"Optional non-interactive workspace shell command. Specify path for the file it generates, or have it print base64 on the last nonempty stdout line."`
}

func runMobileDisplayMCP(ctx context.Context) error {
	server := sdk.NewServer(&sdk.Implementation{Name: "federaide-mobile", Version: "1.0"}, nil)
	sdk.AddTool(server, &sdk.Tool{
		Name: mobileDisplayTool, Title: "Show image",
		Description: "Display an image or PDF immediately in the Android conversation, including in compact tool view. A successful renderpdf call already previews its PDF in Android, so do not call this tool for the same file. Supply path, base64, or command. For a command, use path for its generated file or emit a base64 image or PDF on the final nonempty stdout line.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args displayImageArgs) (*sdk.CallToolResult, any, error) {
		workspace, err := os.ReadFile(displayWorkspaceFile())
		if err != nil {
			return nil, nil, err
		}
		id, err := prepareMobileDisplay(ctx, string(workspace), args)
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "[Mobile Display: " + id + "]"}}}, nil, nil
	})
	registerMobileYouTubeTool(server)
	return server.Run(ctx, &sdk.StdioTransport{})
}

func displayMediaDir(workspace string) string {
	cache := os.Getenv("CACHE_DIR")
	if cache == "" {
		cache = config.SysDir()
	}
	key := sha256.Sum256([]byte(workspace))
	return filepath.Join(cache, "fedlite-display", fmt.Sprintf("%x", key[:16]))
}

func prepareMobileDisplay(ctx context.Context, workspace string, args displayImageArgs) (string, error) {
	if !filepath.IsAbs(workspace) {
		return "", os.ErrPermission
	}
	if args.Base64 != "" && (args.Path != "" || args.Command != "") ||
		args.Base64 == "" && args.Path == "" && args.Command == "" {
		return "", errors.New("provide a path, base64, or a command with an optional output path")
	}
	if args.Path != "" {
		var err error
		args.Path, err = ideWorkspacePath(workspace, args.Path)
		if err != nil {
			return "", err
		}
	}
	if args.Command != "" {
		output, err := displayShellOutput(ctx, workspace, args.Command, args.Path == "")
		if err != nil {
			return "", err
		}
		if args.Path == "" {
			args.Base64 = output
		}
	}
	var data []byte
	var err error
	if args.Path == "" {
		data, err = decodeDisplayBase64(args.Base64)
	} else {
		data, err = readDisplayFile(workspace, args.Path)
	}
	if err != nil {
		return "", err
	}
	directory := displayMediaDir(workspace)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	ext := displayMediaExtension(data)
	if ext == "" {
		data, err = normalizeDisplayImage(ctx, directory, data)
		if err != nil {
			return "", err
		}
		ext = ".png"
	}
	sum := sha256.Sum256(data)
	id := fmt.Sprintf("%x", sum[:16]) + ext
	if err := config.AtomicWriteFile(filepath.Join(directory, id), data, 0600); err != nil {
		return "", err
	}
	return id, nil
}

func decodeDisplayBase64(source string) ([]byte, error) {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "data:") {
		header, encoded, ok := strings.Cut(source, ",")
		if !ok || !strings.HasSuffix(strings.ToLower(header), ";base64") {
			return nil, errors.New("expected a base64 data URL")
		}
		source = encoded
	}
	if len(source) > base64.StdEncoding.EncodedLen(displayMediaLimit)+4096 {
		return nil, errors.New("media exceeds the 16 MiB limit")
	}
	source = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\r', '\n', '\t':
			return -1
		case '-':
			return '+'
		case '_':
			return '/'
		}
		return r
	}, source)
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(source, "="))
	if err != nil {
		return nil, errors.New("expected valid base64 image or PDF data")
	}
	if len(data) == 0 || len(data) > displayMediaLimit {
		return nil, errors.New("media must contain between 1 byte and 16 MiB")
	}
	return data, nil
}

func readDisplayFile(workspace, name string) ([]byte, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > displayMediaLimit {
		return nil, errors.New("expected a workspace file of at most 16 MiB")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, displayMediaLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > displayMediaLimit {
		return nil, errors.New("media must contain between 1 byte and 16 MiB")
	}
	return data, nil
}

func displayMediaExtension(data []byte) string {
	head := data[:min(len(data), 1024)]
	if bytes.Contains(head, []byte("%PDF-")) && bytes.HasPrefix(bytes.TrimSpace(head), []byte("%PDF-")) {
		return ".pdf"
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" &&
		(string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		return ".avif"
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	case "image/x-icon":
		return ".ico"
	}
	if bytes.HasPrefix(bytes.TrimSpace(head), []byte("<")) {
		decoder := xml.NewDecoder(bytes.NewReader(head))
		for {
			token, err := decoder.Token()
			if err != nil {
				break
			}
			if element, ok := token.(xml.StartElement); ok {
				if element.Name.Local == "svg" && (element.Name.Space == "" || element.Name.Space == "http://www.w3.org/2000/svg") {
					return ".svg"
				}
				break
			}
		}
	}
	return ""
}

func normalizeDisplayImage(ctx context.Context, directory string, data []byte) ([]byte, error) {
	source, err := os.CreateTemp(directory, "decode-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(source.Name())
	_, err = source.Write(data)
	if closeErr := source.Close(); err != nil || closeErr != nil {
		return nil, errors.Join(err, closeErr)
	}
	frames, err := tools.AttachmentPNGs(ctx, source.Name(), 1)
	if err != nil {
		return nil, fmt.Errorf("could not decode image: %w", err)
	}
	if len(frames) != 1 {
		return nil, errors.New("image decoder returned no image")
	}
	return readDisplayFile(filepath.Dir(frames[0]), filepath.Base(frames[0]))
}

type displayCommandTail struct {
	data []byte
}

func (tail *displayCommandTail) Write(chunk []byte) (int, error) {
	const limit = (displayMediaLimit+2)/3*4 + 4096
	if len(chunk) >= limit {
		tail.data = append(tail.data[:0], chunk[len(chunk)-limit:]...)
	} else {
		if overflow := len(tail.data) + len(chunk) - limit; overflow > 0 {
			copy(tail.data, tail.data[overflow:])
			tail.data = tail.data[:len(tail.data)-overflow]
		}
		tail.data = append(tail.data, chunk...)
	}
	return len(chunk), nil
}

func displayShellOutput(ctx context.Context, workspace, command string, capture bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	shell, err := mobileShellCommand(runtime.GOOS, os.Getenv("PREFIX"))
	if err != nil {
		return "", err
	}
	args := append(shell[1:len(shell)-1], "-c", command)
	cmd := exec.CommandContext(ctx, shell[0], args...)
	cmd.Dir = workspace
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var tail displayCommandTail
	if capture {
		cmd.Stdout = &tail
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("the display command failed: %w", err)
	}
	trimmed := bytes.TrimSpace(tail.data)
	if index := bytes.LastIndexByte(trimmed, '\n'); index >= 0 {
		trimmed = trimmed[index+1:]
	}
	return string(trimmed), nil
}
