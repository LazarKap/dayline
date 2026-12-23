package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/store"
)

func TestSince(t *testing.T) {
	for now, want := range map[string]string{
		"2026-03-03 07:00": "2026-03-02", // Tuesday: Monday
		"2026-03-02 07:00": "2026-02-27", // Monday: Friday, so the weekend is read too
		"2026-03-01 07:00": "2026-02-27", // Sunday
	} {
		n, _ := time.ParseInLocation("2006-01-02 15:04", now, time.Local)
		if got := since(n).Format("2006-01-02 15:04"); got != want+" 00:00" {
			t.Errorf("%s: got %s, want %s", now, got, want)
		}
	}
}

// Which path collect takes, and one native run against a fake source and a fake model.
func TestCollect(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("DAYLINE_SECRETS", "file")
	t.Setenv("DAYLINE_DB", filepath.Join(dir, "test.db"))
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("PATH", dir) // no claude here: the agent path must fail at the prompt, before it starts anything

	if err := collect(nil); err == nil || !strings.Contains(err.Error(), "no collection prompt") {
		t.Errorf("nothing connected: want the agent path, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/2/search/jql":
			io.WriteString(w, `{"issues":[{"key":"OPS-7","fields":{"summary":"Renew the staging certificate","reporter":{"displayName":"Dana"}}}]}`)
		case "/wiki/rest/api/search":
			io.WriteString(w, `{"results":[]}`)
		case "/model":
			var req struct{ Messages []struct{ Content string } }
			json.NewDecoder(r.Body).Decode(&req)
			if len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "Renew the staging certificate") {
				t.Errorf("the model was not sent the fetched message")
			}
			answer := `{"items":[{"id":"OPS-7","kind":"ask","title":"Renew the staging certificate"}]}`
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
		}
	}))
	defer srv.Close()
	secrets, _ := json.Marshal(map[string]any{"atlassian": map[string]string{"site": srv.URL, "email": "sam@example.com", "token": "t"}})
	os.MkdirAll(filepath.Dir(config.Path()), 0o700)
	os.WriteFile(filepath.Join(filepath.Dir(config.Path()), "secrets.json"), secrets, 0o600)

	if err := collect([]string{"--agent"}); err == nil || !strings.Contains(err.Error(), "no collection prompt") {
		t.Errorf("--agent: want the agent path, got %v", err)
	}
	if err := collect(nil); err == nil || !strings.Contains(err.Error(), "OpenRouter key") {
		t.Errorf("connected, no key: want to be told about the key, got %v", err)
	}

	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("DAYLINE_AI_URL", srv.URL+"/model")
	for range 2 { // the second run must not duplicate
		if err := collect(nil); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := store.Open(config.DBPath())
	v, _ := st.Day(store.Today())
	if len(v.Inbox) != 1 || v.Inbox[0].Ref != "OPS-7" || v.Inbox[0].Source != "jira" || v.Inbox[0].Who != "Dana" ||
		!strings.HasSuffix(v.Inbox[0].URL, "/browse/OPS-7") {
		t.Errorf("inbox: %+v", v.Inbox)
	}
}
