package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestMobileAppearancePersistsThemesAndFonts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	paths := config.NewPaths(t.TempDir())
	b := bridge{engine: &orchestrator.Orchestrator{Paths: paths}}
	firstTeam := paths.TeamDir()

	if len(mobileBuiltinThemes()) < 300 || len(mobileBuiltinThemes()["tokyo-night"]) != 19 {
		t.Fatal("incomplete Fedlite theme catalog")
	}
	for _, invalid := range []string{`{"feather_base":1}`, `{"feather_top":-513}`, `{"feather_bottom":97}`, `{"font_scale":74}`, `{"font_scale":151}`} {
		if result := b.appearance(request{Action: "appearance_set_fonts", Settings: json.RawMessage(invalid)}); result["ok"] != false {
			t.Fatalf("accepted invalid appearance setting %s: %v", invalid, result)
		}
	}

	if result := b.appearance(request{Action: "appearance_set_theme", Path: firstTeam, Name: "default-light"}); result["ok"] != true {
		t.Fatalf("select built-in: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_fonts", Settings: json.RawMessage(
		`{"header":"Michroma","body":"Noto Sans Thai","code":"JetBrains Mono","font_scale":125,"radius":0,"feather":0,"feather_base":30.5,"feather_top":-56,"feather_bottom":-512}`)}); result["ok"] != true {
		t.Fatalf("set three fonts: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_save_custom", Name: "test-custom",
		Text: `{"background":"#101010","foreground":"#eeeeee","accent":"#89abcd"}`}); result["ok"] != true {
		t.Fatalf("save Fedlite custom theme: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_theme", Name: "test-custom"}); result["theme"] != "test-custom" {
		t.Fatalf("select custom theme: %v", result)
	}
	if _, err := os.Stat(filepath.Join(config.SysDir(), "themes", "test-custom.json")); err != nil {
		t.Fatal(err)
	}
	paths.SetTeamDir(t.TempDir())
	result := b.appearance(request{Action: "appearance_get"})
	fonts := result["fonts"].(appearanceFonts)
	if result["theme"] != "tokyo-night" || fonts.Header != "Michroma" || fonts.Body != "Noto Sans Thai" ||
		fonts.Code != "JetBrains Mono" || fonts.FontScale == nil || *fonts.FontScale != 125 ||
		fonts.Radius == nil || *fonts.Radius != 0 || fonts.Feather == nil || *fonts.Feather != 0 ||
		fonts.FeatherBase == nil || *fonts.FeatherBase != 30.5 || fonts.FeatherTop == nil || *fonts.FeatherTop != -56 ||
		fonts.FeatherBottom == nil || *fonts.FeatherBottom != -512 {
		t.Fatalf("team theme and global appearance: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_fonts", Settings: json.RawMessage(
		`{"radius":41}`)}); result["ok"] != false {
		t.Fatalf("accepted invalid corner radius: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_theme", Path: firstTeam, Name: "default-light"}); result["code"] != "appearance_team_changed" {
		t.Fatalf("stale team request accepted: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_fonts", Settings: json.RawMessage(
		`{"header":"a; color:red"}`)}); result["ok"] != false {
		t.Fatalf("accepted invalid font: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_save_custom", Name: "../unsafe",
		Text: `{"background":"#101010","foreground":"#eeeeee","accent":"#89abcd"}`}); result["ok"] != false {
		t.Fatalf("accepted invalid theme path: %v", result)
	}
}

func TestMobileAppearanceListsWorkspaceFonts(t *testing.T) {
	workspace := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, "fonts"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fonts/CustomNerdFont.ttf", "fonts/heading.WOFF2", "fonts/draft.md"} {
		if err := os.WriteFile(filepath.Join(workspace, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(workspace, "external.ttf")); err != nil {
		t.Fatal(err)
	}
	fonts := appearanceWorkspaceFonts(workspace)
	if len(fonts) != 2 || fonts[0] != "fonts/CustomNerdFont.ttf" || fonts[1] != "fonts/heading.WOFF2" {
		t.Fatalf("workspace fonts: %v", fonts)
	}
}
