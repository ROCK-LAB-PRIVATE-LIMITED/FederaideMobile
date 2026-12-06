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
	if result := b.appearance(request{Action: "appearance_set_theme", Path: firstTeam, Name: "default-light"}); result["ok"] != true {
		t.Fatalf("select built-in: %v", result)
	}
	if result := b.appearance(request{Action: "appearance_set_fonts", Settings: json.RawMessage(
		`{"header":"Michroma","body":"Noto Sans Thai","code":"JetBrains Mono"}`)}); result["ok"] != true {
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
	if result := b.appearance(request{Action: "appearance_get"}); result["theme"] != "tokyo-night" ||
		result["fonts"] != (appearanceFonts{"Michroma", "Noto Sans Thai", "JetBrains Mono"}) {
		t.Fatalf("team theme and global fonts: %v", result)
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
