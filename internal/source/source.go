// Package source fetches raw messages from the places work arrives. No model here: internal/ai classifies them.
package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Message is one raw thing a source found: who said what, where and when.
type Message struct {
	Source string `json:"source"` // github, jira, confluence, slack, granola
	ID     string `json:"id"`     // stable: the same message has the same id on every run
	Who    string `json:"who,omitempty"`
	When   string `json:"when,omitempty"`
	Where  string `json:"where,omitempty"`
	Text   string `json:"text"`
	Link   string `json:"link,omitempty"`
	Mine   bool   `json:"mine,omitempty"` // the person wrote it: context for what is already answered
}

// Ask reads one answer from the person; secret answers are not echoed.
type Ask func(label string, secret bool) (string, error)

// Source is one place to fetch from. Connect signs in and stores what Fetch needs; step reports each thing Fetch did.
type Source struct {
	Name    string
	Connect func(ctx context.Context, ask Ask, out io.Writer) error
	Fetch   func(ctx context.Context, since time.Time, step func(label, detail string)) ([]Message, error)
}

var All = []Source{
	{"github", connectGitHub, fetchGitHub},
	{"atlassian", connectAtlassian, fetchAtlassian},
	{"slack", connectSlack, fetchSlack},
	{"granola", connectGranola, fetchGranola},
}

func Find(name string) (Source, bool) {
	for _, s := range All {
		if s.Name == name {
			return s, true
		}
	}
	return Source{}, false
}

// Names lists every source, for messages.
func Names() string {
	var n []string
	for _, s := range All {
		n = append(n, s.Name)
	}
	return strings.Join(n, " | ")
}

var client = &http.Client{Timeout: 30 * time.Second}

// call does one JSON request. form, when set, is sent as a POST body. Errors name the host and status, never a header.
func call(ctx context.Context, method, u string, hdr map[string]string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s%s: %s", req.URL.Host, req.URL.Path, res.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s%s: not JSON", req.URL.Host, req.URL.Path)
	}
	return nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
