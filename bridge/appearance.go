package main

import (
	_ "embed"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/rock-lab/fedlite/internal/config"
)

// This catalog is exported from BuiltinThemeNames and LoadTheme at the mobile pin.
//
//go:embed theme-palettes.json
var mobileThemeCatalog []byte

var mobileBuiltinThemes = sync.OnceValue(func() map[string][]string {
	var source struct {
		Palettes map[string][]string `json:"palettes"`
	}
	if err := json.Unmarshal(mobileThemeCatalog, &source); err != nil {
		panic(err)
	}
	return source.Palettes
})

var appearanceThemeName = regexp.MustCompile(`^[a-z0-9_][a-z0-9_-]{0,79}$`)
var appearanceHex = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)
var appearanceFontPath = regexp.MustCompile(`(?i)\.(woff2?|otf|ttf)$`)
var appearanceFamily = regexp.MustCompile(`^[\pL\pN][\pL\pM\pN .-]{0,79}$`)

type appearanceFonts struct {
	Header        string   `json:"header"`
	Body          string   `json:"body"`
	Code          string   `json:"code"`
	FontScale     *int     `json:"font_scale,omitempty"`
	Feather       *int     `json:"feather,omitempty"`
	FeatherBase   *float64 `json:"feather_base,omitempty"`
	FeatherTop    *int     `json:"feather_top,omitempty"`
	FeatherBottom *int     `json:"feather_bottom,omitempty"`
	Radius        *int     `json:"radius,omitempty"`
}

type appearanceCustomTheme struct {
	Background string `json:"background"`
	Foreground string `json:"foreground"`
	Accent     string `json:"accent"`
	Primary    string `json:"primary,omitempty"`
	Secondary  string `json:"secondary,omitempty"`
}

func (theme appearanceCustomTheme) valid() bool {
	if strings.EqualFold(theme.Background, theme.Foreground) {
		return false
	}
	return appearanceHex.MatchString(theme.Background) && appearanceHex.MatchString(theme.Foreground) &&
		appearanceHex.MatchString(theme.Accent) &&
		(theme.Primary == "" || appearanceHex.MatchString(theme.Primary)) &&
		(theme.Secondary == "" || appearanceHex.MatchString(theme.Secondary))
}

func appearanceThemeDir() string { return filepath.Join(config.SysDir(), "themes") }

func readAppearanceTheme(root *os.Root, name string) (theme appearanceCustomTheme, ok bool) {
	if !appearanceThemeName.MatchString(name) {
		return theme, false
	}
	info, err := root.Lstat(name + ".json")
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<10 {
		return theme, false
	}
	file, err := root.Open(name + ".json")
	if err != nil {
		return theme, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (16<<10)+1))
	if err != nil || len(data) > 16<<10 || json.Unmarshal(data, &theme) != nil || !theme.valid() {
		return appearanceCustomTheme{}, false
	}
	return theme, true
}

func appearanceThemes() (map[string]appearanceCustomTheme, []string) {
	custom := make(map[string]appearanceCustomTheme)
	entries, _ := os.ReadDir(appearanceThemeDir())
	root, err := os.OpenRoot(appearanceThemeDir())
	if err != nil {
		return custom, nil
	}
	defer root.Close()
	var invalid []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") || !entry.Type().IsRegular() {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		if !appearanceThemeName.MatchString(name) {
			continue
		}
		if theme, ok := readAppearanceTheme(root, name); ok {
			custom[name] = theme
		} else {
			invalid = append(invalid, name)
		}
	}
	return custom, invalid
}

func appearanceFontsFile() string { return filepath.Join(config.SysDir(), "mobile_fonts.json") }

func readAppearanceFonts() (fonts appearanceFonts) {
	if data, err := os.ReadFile(appearanceFontsFile()); err == nil {
		_ = json.Unmarshal(data, &fonts)
		fonts.normalize()
	}
	return fonts
}

func (fonts *appearanceFonts) normalize() bool {
	valid := true
	if fonts.FontScale != nil && (*fonts.FontScale < 75 || *fonts.FontScale > 150) {
		fonts.FontScale = nil
		valid = false
	}
	if fonts.Feather != nil && (*fonts.Feather < 0 || *fonts.Feather > 64) {
		fonts.Feather = nil
		valid = false
	}
	if fonts.FeatherBase != nil && (*fonts.FeatherBase < 1.1 || *fonts.FeatherBase > 100) {
		fonts.FeatherBase = nil
		valid = false
	}
	for _, offset := range []**int{&fonts.FeatherTop, &fonts.FeatherBottom} {
		if *offset != nil && (**offset < -512 || **offset > 96) {
			*offset = nil
			valid = false
		}
	}
	if fonts.Radius != nil && (*fonts.Radius < 0 || *fonts.Radius > 40) {
		fonts.Radius = nil
		valid = false
	}
	for _, field := range []*string{&fonts.Header, &fonts.Body, &fonts.Code} {
		*field = strings.TrimSpace(*field)
		isFontFile := appearanceFontPath.MatchString(*field) && filepath.IsLocal(*field) &&
			!strings.ContainsAny(*field, "\x00\r\n") && len(*field) <= 512
		if *field != "" && !isFontFile && !appearanceFamily.MatchString(*field) {
			*field = ""
			valid = false
		}
	}
	return valid
}

func appearanceWorkspaceFonts(workspace string) []string {
	fonts := []string{}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return fonts
	}
	defer root.Close()
	visited := 0
	_ = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		visited++
		if visited > 25000 || len(fonts) >= 512 {
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", ".venv":
				return fs.SkipDir
			}
		} else if entry.Type().IsRegular() && appearanceFontPath.MatchString(path) && len(path) <= 512 {
			fonts = append(fonts, path)
		}
		return nil
	})
	return fonts
}

func (b *bridge) appearance(req request) event {
	paths := b.engine.Paths
	team := paths.TeamDir()
	if req.Path != "" && req.Path != team {
		return failure("appearance_team_changed", nil)
	}
	switch req.Action {
	case "appearance_download_font":
		go func() {
			path, err := downloadAppearanceFont(b.ctx, req.Name, req.Text)
			b.hooks.emit(event{"type": "appearance_reply", "value": req.Value, "font": path, "ok": err == nil})
		}()
		return event{"ok": true, "pending": true}
	case "appearance_list_fonts":
		workspace := paths.WorkspaceDir()
		if req.Workspace != "" && req.Workspace != workspace {
			return failure("appearance_team_changed", nil)
		}
		fonts := appearanceWorkspaceFonts(workspace)
		for _, path := range appearanceWorkspaceFonts(fontLibrary()) {
			fonts = append(fonts, "@fonts/"+path)
		}
		return event{"ok": true, "workspace_fonts": fonts}
	case "appearance_get":
	case "appearance_set_theme":
		name := strings.ToLower(strings.TrimSpace(req.Name))
		custom := false
		if root, err := os.OpenRoot(appearanceThemeDir()); err == nil {
			_, custom = readAppearanceTheme(root, name)
			root.Close()
		}
		if !custom && mobileBuiltinThemes()[name] == nil {
			return failure("appearance_unknown_theme", nil)
		}
		settings := paths.LoadTeamSettingsAt(team)
		settings.Theme = name
		if err := paths.SaveTeamSettingsAt(team, settings); err != nil {
			return failure("appearance_save_failed", err)
		}
	case "appearance_set_fonts":
		var fonts appearanceFonts
		if json.Unmarshal(req.Settings, &fonts) != nil || !fonts.normalize() {
			return failure("appearance_invalid_fonts", nil)
		}
		data, err := json.Marshal(fonts)
		if err != nil {
			return failure("appearance_save_failed", err)
		}
		if err := config.AtomicWriteFile(appearanceFontsFile(), data, 0600); err != nil {
			return failure("appearance_save_failed", err)
		}
	case "appearance_save_custom":
		name := strings.ToLower(strings.TrimSpace(req.Name))
		var theme appearanceCustomTheme
		if !appearanceThemeName.MatchString(name) || len(req.Text) > 16<<10 ||
			json.Unmarshal([]byte(req.Text), &theme) != nil || !theme.valid() {
			return failure("appearance_invalid_theme", nil)
		}
		data, err := json.MarshalIndent(theme, "", "  ")
		if err != nil {
			return failure("appearance_save_failed", err)
		}
		if err := os.MkdirAll(appearanceThemeDir(), 0755); err != nil {
			return failure("appearance_save_failed", err)
		}
		if err := config.AtomicWriteFile(filepath.Join(appearanceThemeDir(), name+".json"), data, 0600); err != nil {
			return failure("appearance_save_failed", err)
		}
	}
	custom, invalid := appearanceThemes()
	return event{"ok": true, "team": team, "theme": paths.LoadTeamSettingsAt(team).Theme,
		"fonts": readAppearanceFonts(), "custom": custom, "invalid": invalid}
}
