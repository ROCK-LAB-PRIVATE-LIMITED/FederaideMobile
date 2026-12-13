package main

import "testing"

func TestSearchPresentationEventsOmitResultPayloads(t *testing.T) {
	for _, test := range []struct {
		kind, result string
		failed       bool
	}{
		{"tool_result", "Found 1 web result: private result", false},
		{"tool_result", "Search failed: private provider response", true},
		{"tool_error", "private aborted response", true},
	} {
		presentation := hideSearchResult(event{"type": test.kind, "tool_name": "search_web", "summary": test.result})
		if _, ok := presentation["summary"]; ok || presentation["search_failed"] != test.failed {
			t.Fatal("search event exposed its payload or classified its outcome incorrectly")
		}
	}
	if result := (&bridge{}).toolOutput(request{Operation: "search_web", SessionID: "chat", Text: "private result"}); result["content"] != nil {
		t.Fatal("search output can be retrieved for display")
	}
}
