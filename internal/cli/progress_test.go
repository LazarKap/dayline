package cli

import "testing"

func TestParseStep(t *testing.T) {
	for line, want := range map[string]step{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__claude_ai_Slack__slack_search_public_and_private","input":{"query":"release  date"}}]}}`: {Source: "Slack", Detail: "search public and private: release date"},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"dayline add '[{\"kind\":\"ask\"},{\"kind\":\"fyi\"}]'"}}]}}`:        {Source: "dayline", Detail: "add 2 item(s)"},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/home/x/context/daily/2026-12-22.md"}}]}}`:                        {Source: "notes", Detail: "read daily/2026-12-22.md"},
		`{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":"Permission denied. IMPORTANT: more"}]}}`:                                     {Source: "refused", Detail: "Permission denied", Failed: true},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__github__search_issues","input":{"query":"is:pr review-requested:@me"}}]}}`:               {Source: "GitHub", Detail: "search issues: is:pr review-requested:@me"},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__claude_ai_Atlassian__getConfluencePage","input":{"pageId":"42"}}]}}`:                     {Source: "Confluence", Detail: "get confluence page: 42"},
		`{"type":"result","result":" 3 items sent ","total_cost_usd":1.5}`:                                                                                                  {Detail: "3 items sent", Final: true, Cost: 1.5},
	} {
		got := parseStep([]byte(line))
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s\n got %+v\nwant %+v", line, got, want)
		}
	}
	for _, line := range []string{`not json`, `{"type":"user","message":{"content":"plain text"}}`, `{"type":"system","subtype":"init"}`} {
		if got := parseStep([]byte(line)); got != nil {
			t.Errorf("%s: want nothing, got %+v", line, got)
		}
	}
}
