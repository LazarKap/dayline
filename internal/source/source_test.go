package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

var since = time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)

// fake serves canned JSON by path and points every source at itself; secrets go to a file in a temp folder.
func fake(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("DAYLINE_SECRETS", "file")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if q := r.URL.Query().Get("query"); routes[r.URL.Path+" "+q] != "" { // one answer per Slack search
			body = routes[r.URL.Path+" "+q]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, strings.ReplaceAll(body, "SRV", srv.URL))
	}))
	t.Cleanup(srv.Close)
	githubAPI, githubWeb, slackAPI, granolaMCP = srv.URL, srv.URL, srv.URL, srv.URL+"/mcp"
	return srv
}

func TestFetch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		creds  map[string]string
		routes map[string]string
		fetch  func(context.Context, time.Time, func(string, string)) ([]Message, error)
		want   []Message
		steps  int
	}{
		{"github", map[string]string{"auth": "signed in", "token": "t", "user": "sam"}, map[string]string{
			"/notifications": `[
				{"id":"1","reason":"mention","updated_at":"2026-03-02T09:00:00Z","repository":{"full_name":"acme/app"},
				 "subject":{"title":"Retry on timeout","type":"PullRequest","url":"SRV/repos/acme/app/pulls/42","latest_comment_url":"SRV/repos/acme/app/issues/comments/9"}},
				{"id":"2","reason":"ci_activity","updated_at":"2026-03-02T10:00:00Z","repository":{"full_name":"acme/app","html_url":"https://example.com/acme/app"},
				 "subject":{"title":"build failed","type":"CheckSuite"}}]`,
			"/repos/acme/app/issues/comments/9": `{"body":"@sam can you look at the backoff?","user":{"login":"priya"}}`,
			"/search/issues": `{"items":[
				{"number":42,"title":"Retry on timeout","html_url":"https://example.com/acme/app/pull/42","repository_url":"SRV/repos/acme/app","user":{"login":"priya"}},
				{"number":7,"title":"Pin the base image","html_url":"https://example.com/acme/infra/pull/7","updated_at":"2026-02-20T08:00:00Z","repository_url":"SRV/repos/acme/infra","user":{"login":"dana"}}]}`,
		}, fetchGitHub, []Message{
			{Source: "github", ID: "acme/app#42@2026-03-02", Who: "priya", When: "2026-03-02T09:00:00Z", Where: "acme/app",
				Link: "SRV/acme/app/pull/42", Text: "mention · PullRequest · Retry on timeout\n@sam can you look at the backoff?"},
			{Source: "github", ID: "thread-2@2026-03-02", When: "2026-03-02T10:00:00Z", Where: "acme/app",
				Link: "https://example.com/acme/app", Text: "ci_activity · CheckSuite · build failed"},
			// #42 is not repeated: the notification already carries it
			{Source: "github", ID: "acme/infra#7@review", Who: "dana", When: "2026-02-20T08:00:00Z", Where: "acme/infra",
				Link: "https://example.com/acme/infra/pull/7", Text: "review_requested · PullRequest · Pin the base image"},
		}, 2},
		{"atlassian", map[string]string{"site": "SRV", "email": "sam@example.com", "token": "t", "account": "a-sam", "user": "Sam"}, map[string]string{
			"/rest/api/2/search/jql": `{"issues":[
				{"key":"OPS-7","fields":{"summary":"Renew the staging certificate","updated":"2026-03-02T11:00:00.000+0000","duedate":"2026-03-05",
				 "status":{"name":"In Progress"},"assignee":{"displayName":"Sam"},"reporter":{"displayName":"Dana"},
				 "comment":{"comments":[{"id":"31","body":"Which domain first?","created":"2026-03-02T10:59:00.000+0000","author":{"accountId":"a-priya","displayName":"Priya"}}]}}},
				{"key":"OPS-8","fields":{"summary":"Rotate the deploy key","updated":"2026-03-02T08:00:00.000+0000",
				 "status":{"name":"To Do"},"assignee":{"displayName":"Sam"},"reporter":{"displayName":"Dana"},
				 "comment":{"comments":[{"id":"12","body":"Old note","created":"2026-01-10T10:00:00.000+0000","author":{"accountId":"a-sam","displayName":"Sam"}}]}}}]}`,
			"/wiki/rest/api/search": `{"results":[
				{"title":"Rollout plan","excerpt":"@@@hl@@@Sam@@@endhl@@@ to confirm the date","url":"/spaces/OPS/pages/88",
				 "content":{"id":"88","version":{"when":"2026-03-02T12:00:00.000Z","by":{"accountId":"a-dana","displayName":"Dana"}}}},
				{"title":"A person, not a page","content":{}}]}`,
		}, fetchAtlassian, []Message{
			{Source: "jira", ID: "OPS-7@c31", Who: "Priya", When: "2026-03-02T11:00:00.000+0000", Where: "OPS-7", Link: "SRV/browse/OPS-7",
				Text: "Renew the staging certificate · status In Progress · assignee Sam · due 2026-03-05\nlast comment, by Priya: Which domain first?"},
			{Source: "jira", ID: "OPS-8", Who: "Dana", When: "2026-03-02T08:00:00.000+0000", Where: "OPS-8", Link: "SRV/browse/OPS-8",
				Text: "Rotate the deploy key · status To Do · assignee Sam\nlast comment, by Sam: Old note"},
			{Source: "confluence", ID: "88", Who: "Dana", When: "2026-03-02T12:00:00.000Z", Where: "Rollout plan",
				Link: "SRV/wiki/spaces/OPS/pages/88", Text: "mentions me · Rollout plan\nSam to confirm the date"},
		}, 2},
		{"slack", map[string]string{"token": "t", "user_id": "U1", "user": "sam"}, map[string]string{
			"/search.messages": `{"ok":true}`,
			"/search.messages <@U1> after:2026-03-01": `{"ok":true,"messages":{"matches":[
				{"channel":{"id":"C1","name":"launch"},"user":"U2","username":"dana","ts":"1772442000.000100","text":"<@U1> does Thursday still hold?","permalink":"https://example.com/archives/C1/p1"},
				{"channel":{"id":"C1","name":"launch"},"user":"U2","username":"dana","ts":"1772300000.000100","text":"<@U1> before the window","permalink":"https://example.com/archives/C1/p0"}]}}`,
			"/search.messages to:me after:2026-03-01": `{"ok":true,"messages":{"matches":[
				{"channel":{"id":"D1","name":"U3","is_im":true},"user":"U3","username":"priya","ts":"1772445600.000200","text":"can you review #42 today?","permalink":"https://example.com/archives/D1/p2"}]}}`,
			"/search.messages from:me after:2026-03-01": `{"ok":true,"messages":{"matches":[
				{"channel":{"id":"C1","name":"launch"},"user":"U1","username":"sam","ts":"1772449200.000300","text":"Thursday holds.","permalink":"https://example.com/archives/C1/p3"}]}}`,
		}, fetchSlack, []Message{
			{Source: "slack", ID: "C1-1772442000.000100", Who: "dana", When: time.Unix(1772442000, 0).Format(time.RFC3339), Where: "#launch",
				Text: "@me does Thursday still hold?", Link: "https://example.com/archives/C1/p1"},
			{Source: "slack", ID: "D1-1772445600.000200", Who: "priya", When: time.Unix(1772445600, 0).Format(time.RFC3339), Where: "direct message",
				Text: "can you review #42 today?", Link: "https://example.com/archives/D1/p2"},
			{Source: "slack", ID: "C1-1772449200.000300", Who: "sam", When: time.Unix(1772449200, 0).Format(time.RFC3339), Where: "#launch",
				Text: "Thursday holds.", Link: "https://example.com/archives/C1/p3", Mine: true},
		}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fake(t, tc.routes)
			for k, v := range tc.creds {
				tc.creds[k] = strings.ReplaceAll(v, "SRV", srv.URL)
			}
			if err := save(tc.name, tc.creds); err != nil {
				t.Fatal(err)
			}
			steps := 0
			got, err := tc.fetch(context.Background(), since, func(string, string) { steps++ })
			if err != nil {
				t.Fatal(err)
			}
			for i := range tc.want {
				tc.want[i].Link = strings.ReplaceAll(tc.want[i].Link, "SRV", srv.URL)
			}
			if !reflect.DeepEqual(got, tc.want) {
				g, _ := json.MarshalIndent(got, "", " ")
				w, _ := json.MarshalIndent(tc.want, "", " ")
				t.Errorf("got %s\nwant %s", g, w)
			}
			if steps != tc.steps {
				t.Errorf("%d progress steps, want %d", steps, tc.steps)
			}
		})
	}
}

func TestSlackError(t *testing.T) {
	fake(t, map[string]string{"/search.messages": `{"ok":false,"error":"missing_scope"}`})
	save("slack", map[string]string{"token": "t", "user_id": "U1"})
	if _, err := fetchSlack(context.Background(), since, func(string, string) {}); err == nil || !strings.Contains(err.Error(), "missing_scope") {
		t.Errorf("want missing_scope, got %v", err)
	}
}

func TestSecretsFile(t *testing.T) {
	fake(t, nil)
	if got := Connected(); len(got) != 0 {
		t.Fatalf("nothing stored yet, got %v", got)
	}
	save("slack", map[string]string{"token": "t"})
	save("github", map[string]string{"auth": "gh"})
	if got := Connected(); !reflect.DeepEqual(got, []string{"github", "slack"}) {
		t.Errorf("connected: %v", got)
	}
	if fi, err := os.Stat(secretsFile()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("secrets file must be owner-only: %v %v", fi, err)
	}
	Remove("slack")
	if _, ok := Load("slack"); ok {
		t.Error("slack is still there after Remove")
	}
}

// Opt-in, because it writes to the real login Keychain: DAYLINE_KEYCHAIN_TEST=1 go test ./internal/source -run Keychain
func TestKeychain(t *testing.T) {
	if os.Getenv("DAYLINE_KEYCHAIN_TEST") == "" || !keychain() {
		t.Skip("set DAYLINE_KEYCHAIN_TEST=1 on macOS")
	}
	want := map[string]string{"token": `not a secret: "quotes" and spaces`}
	t.Cleanup(func() { Remove("selftest") })
	if err := save("selftest", want); err != nil {
		t.Fatal(err)
	}
	if got, ok := Load("selftest"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("round trip failed: ok=%v", ok)
	}
	Remove("selftest")
	if _, ok := Load("selftest"); ok {
		t.Error("still there after Remove")
	}
}

// approve stands in for the person in the browser: it follows the authorize URL, which redirects back with a code.
func approve(t *testing.T) *string {
	redirectAddr = "localhost:38919"
	var asked string
	openBrowser = func(u string) {
		asked = u
		go func() {
			if res, err := http.Get(u); err == nil {
				res.Body.Close()
			}
		}()
	}
	t.Cleanup(func() { redirectAddr, openBrowser = "localhost:38917", func(string) {} })
	return &asked
}

// authorize is the provider's consent page: it sends the browser straight back with a code and the same state.
func authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	http.Redirect(w, r, q.Get("redirect_uri")+"?code=c0de&state="+q.Get("state"), http.StatusFound)
}

func TestGitHubDeviceSignIn(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/login/device/code":
			if r.Form.Get("client_id") != "client-1" || r.Form.Get("scope") != githubScope {
				t.Errorf("device request: %v", r.Form)
			}
			io.WriteString(w, `{"device_code":"dev","user_code":"ABCD-1234","verification_uri":"https://example.com/device","interval":0}`)
		case "/login/oauth/access_token":
			if polls++; polls == 1 {
				io.WriteString(w, `{"error":"authorization_pending"}`)
				return
			}
			io.WriteString(w, `{"access_token":"tok"}`)
		case "/user":
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("wrong token sent")
			}
			io.WriteString(w, `{"login":"sam"}`)
		}
	}))
	defer srv.Close()
	fake(t, nil)
	githubAPI, githubWeb = srv.URL, srv.URL
	t.Setenv("DAYLINE_GITHUB_CLIENT_ID", "client-1")
	var out strings.Builder
	if err := connectGitHub(context.Background(), nil, &out); err != nil {
		t.Fatal(err)
	}
	c, _ := Load("github")
	if c["token"] != "tok" || c["user"] != "sam" || !strings.Contains(out.String(), "ABCD-1234") {
		t.Errorf("stored user %q, printed %q", c["user"], out.String())
	}
	if strings.Contains(out.String(), "tok") {
		t.Error("the token was printed")
	}
}

func TestGitHubFallsBackToEnv(t *testing.T) {
	fake(t, map[string]string{"/user": `{"login":"sam"}`})
	t.Setenv("DAYLINE_GITHUB_CLIENT_ID", "")
	t.Setenv("GITHUB_TOKEN", "from-env")
	if err := connectGitHub(context.Background(), nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load("github"); c["auth"] != "GITHUB_TOKEN" || c["token"] != "" {
		t.Errorf("the environment token must not be stored: auth=%q stored=%v", c["auth"], c["token"] != "")
	}
}

func TestSlackConnect(t *testing.T) {
	var exchange url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/authorize":
			authorize(w, r)
		case "/oauth.v2.access":
			exchange = r.Form
			io.WriteString(w, `{"ok":true,"authed_user":{"id":"U1","access_token":"xoxe.xoxp-1","refresh_token":"xoxe-1","expires_in":43200}}`)
		case "/auth.test":
			io.WriteString(w, `{"ok":true,"team":"Demo","user":"sam","user_id":"U1"}`)
		}
	}))
	defer srv.Close()
	fake(t, nil)
	slackAPI, slackAuthorize = srv.URL, srv.URL+"/authorize"

	// pasted token
	paste := func(string, bool) (string, error) { return "xoxp-pasted", nil }
	if err := connectSlack(context.Background(), paste, io.Discard); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load("slack"); c["token"] != "xoxp-pasted" || c["team"] != "Demo" || c["user_id"] != "U1" {
		t.Errorf("paste: team %q user %q", c["team"], c["user_id"])
	}

	// browser sign-in: PKCE, no secret
	t.Setenv("DAYLINE_SLACK_CLIENT_ID", "111.222")
	asked := approve(t)
	enter := func(string, bool) (string, error) { return "", nil }
	if err := connectSlack(context.Background(), enter, io.Discard); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(*asked)
	if q := u.Query(); q.Get("user_scope") != "search:read" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("scope") != "" {
		t.Errorf("authorize url: %v", q)
	}
	if exchange.Get("code") != "c0de" || exchange.Get("code_verifier") == "" || exchange.Get("client_id") != "111.222" || exchange.Has("client_secret") {
		t.Errorf("token exchange: %v", exchange)
	}
	c, _ := Load("slack")
	if c["token"] != "xoxe.xoxp-1" || c["refresh"] != "xoxe-1" || c["expires"] == "" {
		t.Errorf("rotating tokens were not stored")
	}
}

func TestRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old" || r.Form.Get("client_id") != "c1" {
			t.Errorf("refresh request: %v", r.Form)
		}
		io.WriteString(w, `{"access_token":"new","refresh_token":"newer","expires_in":3600}`)
	}))
	defer srv.Close()
	fake(t, nil)
	save("granola", map[string]string{"token": "stale", "refresh": "old", "client_id": "c1", "token_url": srv.URL, "expires": "1"})
	tok, _, err := access(context.Background(), "granola")
	if c, _ := Load("granola"); err != nil || tok != "new" || c["refresh"] != "newer" {
		t.Errorf("tok=%q err=%v stored refresh=%q", tok, err, c["refresh"])
	}
}

// Granola: discovery, registering as an unknown client, sign-in with PKCE, then the two tool calls over MCP.
func TestGranola(t *testing.T) {
	var registered map[string]any
	var exchange url.Values
	var calls []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			fmt.Fprintf(w, `{"authorization_servers":["%s"],"scopes_supported":["mcp"]}`, srv.URL)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":"%[1]s/authorize","token_endpoint":"%[1]s/token","registration_endpoint":"%[1]s/register","scopes_supported":["openid","offline_access"]}`, srv.URL)
		case "/register":
			json.NewDecoder(r.Body).Decode(&registered)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"client_id":"dyn-1"}`)
		case "/authorize":
			authorize(w, r)
		case "/token":
			r.ParseForm()
			exchange = r.Form
			io.WriteString(w, `{"access_token":"at","refresh_token":"rt","expires_in":3600}`)
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer at" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			var req struct {
				Method string
				Params struct {
					Name      string
					Arguments map[string]any
				}
			}
			json.NewDecoder(r.Body).Decode(&req)
			calls = append(calls, strings.TrimSpace(req.Method+" "+req.Params.Name))
			text := ""
			switch {
			case req.Method == "initialize":
				w.Header().Set("Mcp-Session-Id", "s1")
				io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
				return
			case req.Method == "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
				return
			case r.Header.Get("Mcp-Session-Id") != "s1":
				http.Error(w, "no session", http.StatusBadRequest)
				return
			case req.Params.Name == "search_meetings":
				text = `<meeting id="11111111-1111-4111-8111-111111111111" title="Design review"/>`
			case req.Params.Name == "get_meetings":
				text = `<meeting id="11111111-1111-4111-8111-111111111111" title="Design review">Sam to send Dana the rollout plan.</meeting>`
			}
			res, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "result": map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}})
			w.Header().Set("Content-Type", "text/event-stream") // the server may answer as an event stream
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", res)
		}
	}))
	defer srv.Close()
	fake(t, nil)
	granolaMCP = srv.URL + "/mcp"
	asked := approve(t)

	if err := connectGranola(context.Background(), nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if registered["token_endpoint_auth_method"] != "none" || fmt.Sprint(registered["redirect_uris"]) != "[http://localhost:38919/callback]" {
		t.Errorf("registration: %v", registered)
	}
	u, _ := url.Parse(*asked)
	if q := u.Query(); q.Get("client_id") != "dyn-1" || q.Get("scope") != "mcp offline_access" || q.Get("resource") != granolaMCP || q.Get("code_challenge") == "" {
		t.Errorf("authorize url: %v", q)
	}
	if exchange.Get("code_verifier") == "" || exchange.Get("grant_type") != "authorization_code" || exchange.Has("client_secret") {
		t.Errorf("token exchange: %v", exchange)
	}

	got, err := fetchGranola(context.Background(), since, func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{{Source: "granola", ID: "11111111-1111-4111-8111-111111111111", Where: "Design review",
		Text: `<meeting id="11111111-1111-4111-8111-111111111111" title="Design review">Sam to send Dana the rollout plan.</meeting>`}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if strings.Join(calls, ", ") != "initialize, notifications/initialized, tools/call search_meetings, tools/call get_meetings" {
		t.Errorf("calls: %v", calls)
	}
}
