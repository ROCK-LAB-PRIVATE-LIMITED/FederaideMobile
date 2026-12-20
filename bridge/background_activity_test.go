package main

import (
	"testing"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/orchestrator"
)

func TestBackgroundActivitySummarizesLiveItemsForCurrentTeam(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	team := t.TempDir()
	paths.SetTeamDir(team)
	closed := make(chan struct{})
	close(closed)
	b := &bridge{
		engine: &orchestrator.Orchestrator{Paths: paths},
		hooks: &bridgeHooks{backgroundSessions: map[string]*backgroundSession{
			"waiting": {id: "waiting", team: team, state: "running", pending: map[string]event{"id": {}}},
			"queued":  {id: "queued", team: team, state: "queued"},
			"done":    {id: "done", team: team, state: "complete"},
			"other":   {id: "other", team: "/other", state: "running"},
		}},
		terminal: &mobileTerminal{id: "shell", done: make(chan struct{})},
		ideRuns: map[string]*mobileTerminal{
			"recent": {id: "recent", done: make(chan struct{}), lastOutput: time.Now()},
			"closed": {id: "closed", done: closed},
		},
	}
	response := b.backgroundActivity(request{Value: "request"})
	if response["team"] != team || response["value"] != "request" {
		t.Fatalf("unscoped activity response: %v", response)
	}
	items := response["items"].([]backgroundActivityItem)
	if len(items) != 4 {
		t.Fatalf("unexpected activity: %v", items)
	}
	expected := map[string]string{"queued": "queued", "waiting": "waiting", "recent": "output", "shell": "quiet"}
	for _, item := range items {
		if expected[item.ID] != item.State {
			t.Errorf("unexpected status for %s: %s", item.ID, item.State)
		}
	}
}
