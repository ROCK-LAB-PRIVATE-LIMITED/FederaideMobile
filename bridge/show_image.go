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
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/mcp"
	"github.com/rock-lab/fedlite/internal/tools"
	_ "golang.org/x/image/tiff"
)

const mobileDisplayServer = "federaide_app"
const mobileDisplayTool = "show_image"
const displayMediaLimit = 16 << 20
const displayEncodedLimit = (displayMediaLimit + 2) / 3 * 4
const displayBase64Limit = displayEncodedLimit + displayEncodedLimit/16 + 4096
const displayPipeCommand = "federaide-show-image"

var displayMediaID = regexp.MustCompile(`^[a-f0-9]{32}\.(png|jpg|gif|webp|bmp|ico|avif|svg|pdf)$`)

func isMobileDisplayTool(name string) bool {
	return name == mobileDisplayToolName()
}

func displayToolArguments(args map[string]any) map[string]any {
	display := make(map[string]any, 1)
	if value, ok := args["path"]; ok {
		display["path"] = value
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
	Path    string `json:"path,omitempty" jsonschema:"Workspace-relative or absolute workspace path to an existing image or PDF."`
	Base64  string `json:"base64,omitempty" jsonschema:"Raw base64 or a base64 data URL containing an image or PDF."`
	Command string `json:"command,omitempty" jsonschema:"Deprecated. Use the terminal tool and pipe base64 output into federaide-show-image, or pass the generated file's path."`
}

func runMobileDisplayMCP(ctx context.Context) error {
	server := sdk.NewServer(&sdk.Implementation{Name: "federaide-mobile", Version: "1.0"}, nil)
	sdk.AddTool(server, &sdk.Tool{
		Name: mobileDisplayTool, Title: "Show image",
		Description: "Display an image or PDF immediately in the conversation, including in compact tool view. Supply the path of an existing workspace file or base64 data. If a terminal command prints base64, pipe its stdout into federaide-show-image in the terminal tool to preview it directly. A successful renderpdf call already previews its PDF.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, args displayImageArgs) (*sdk.CallToolResult, any, error) {
		workspace, err := os.ReadFile(displayWorkspaceFile())
		if err != nil {
			return nil, nil, err
		}
		id, err := prepareMobileDisplay(ctx, string(workspace), args)
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: displayMarker(id)}}}, nil, nil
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

func displayMarker(id string) string { return "[Mobile Display: " + id + "]" }

func runDisplayPipe(ctx context.Context, workspace string, input io.Reader, output io.Writer) error {
	payload, err := io.ReadAll(io.LimitReader(input, displayBase64Limit+1))
	if err != nil {
		return err
	}
	if len(payload) > displayBase64Limit {
		return errors.New("media exceeds the 16 MiB limit")
	}
	id, err := prepareMobileDisplay(ctx, workspace, displayImageArgs{Base64: string(payload)})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, displayMarker(id))
	return err
}

func displayPipeWorkspace() (string, error) {
	data, err := os.ReadFile(displayWorkspaceFile())
	if err != nil {
		return "", err
	}
	workspace := string(data)
	if !filepath.IsAbs(workspace) {
		return "", os.ErrPermission
	}
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return "", err
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if _, err := ideWorkspacePath(root, dir); err != nil {
		return "", errors.New("run federaide-show-image from the active workspace")
	}
	return workspace, nil
}

func prepareMobileDisplay(ctx context.Context, workspace string, args displayImageArgs) (string, error) {
	if !filepath.IsAbs(workspace) {
		return "", os.ErrPermission
	}
	if args.Command != "" {
		return "", errors.New("use the terminal tool first and pipe base64 stdout into federaide-show-image, or pass the generated file's workspace path")
	}
	if (args.Base64 == "") == (args.Path == "") {
		return "", errors.New("provide either a workspace path or base64 data")
	}
	if args.Path != "" {
		var err error
		args.Path, err = ideWorkspacePath(workspace, args.Path)
		if err != nil {
			return "", err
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
	if len(source) > displayBase64Limit {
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
