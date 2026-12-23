package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// GitHubClientID is the OAuth app that device sign-in uses. Empty until the app is registered (README: Sources);
// DAYLINE_GITHUB_CLIENT_ID overrides it. Without one, connect falls back to GITHUB_TOKEN, then the gh CLI.
const GitHubClientID = ""

// githubScope: enough to list notifications. Comment text and review requests in private repositories need
// "repo", which GitHub only offers with write access, so those come through GITHUB_TOKEN or gh instead.
const githubScope = "notifications"

var githubAPI, githubWeb = "https://api.github.com", "https://github.com"

func githubClientID() string {
	if id := os.Getenv("DAYLINE_GITHUB_CLIENT_ID"); id != "" {
		return id
	}
	return GitHubClientID
}

func connectGitHub(ctx context.Context, _ Ask, out io.Writer) error {
	creds := map[string]string{}
	switch id := githubClientID(); {
	case id != "":
		var dev struct {
			DeviceCode string `json:"device_code"`
			UserCode   string `json:"user_code"`
			URI        string `json:"verification_uri"`
			Interval   int    `json:"interval"`
		}
		err := call(ctx, "POST", githubWeb+"/login/device/code", nil, url.Values{"client_id": {id}, "scope": {githubScope}}, &dev)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Open %s and enter the code %s\n", dev.URI, dev.UserCode)
		form := url.Values{"client_id": {id}, "device_code": {dev.DeviceCode},
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}
		for wait := time.Duration(max(dev.Interval, 1)) * time.Second; creds["token"] == ""; {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			var res struct {
				Token string `json:"access_token"`
				Error string `json:"error"`
			}
			if err := call(ctx, "POST", githubWeb+"/login/oauth/access_token", nil, form, &res); err != nil {
				return err
			}
			switch res.Error {
			case "", "authorization_pending":
				creds["token"] = res.Token
			case "slow_down":
				wait += 5 * time.Second
			default:
				return fmt.Errorf("sign-in failed: %s", res.Error)
			}
		}
		creds["auth"] = "signed in"
	case os.Getenv("GITHUB_TOKEN") != "":
		creds["auth"] = "GITHUB_TOKEN" // read from the environment on every run, never stored
	default:
		if _, err := exec.LookPath("gh"); err != nil {
			return errors.New("no way to sign in: set GITHUB_TOKEN, or install the gh CLI and run `gh auth login`")
		}
		creds["auth"] = "gh"
	}
	tok, err := githubToken(creds)
	if err != nil {
		return err
	}
	var me struct{ Login string }
	if err := call(ctx, "GET", githubAPI+"/user", githubHeader(tok), nil, &me); err != nil {
		return err
	}
	creds["user"] = me.Login
	fmt.Fprintf(out, "github: connected as %s (%s)\n", me.Login, creds["auth"])
	return save("github", creds)
}

func githubToken(creds map[string]string) (string, error) {
	switch creds["auth"] {
	case "GITHUB_TOKEN":
		if t := os.Getenv("GITHUB_TOKEN"); t != "" {
			return t, nil
		}
		return "", errors.New("GITHUB_TOKEN is not set")
	case "gh":
		out, err := exec.Command("gh", "auth", "token").Output()
		if err != nil {
			return "", errors.New("`gh auth token` failed: run `gh auth login`")
		}
		return strings.TrimSpace(string(out)), nil
	}
	return creds["token"], nil
}

func githubHeader(tok string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + tok, "X-GitHub-Api-Version": "2022-11-28"}
}

// subject turns an API url (.../repos/o/r/pulls/7) into "o/r#7" and the page a person opens.
func subject(api string) (ref, link string) {
	_, path, ok := strings.Cut(api, "/repos/")
	p := strings.Split(path, "/")
	if !ok || len(p) < 4 {
		return "", ""
	}
	kind := map[string]string{"pulls": "pull"}[p[2]]
	if kind == "" {
		kind = p[2]
	}
	return p[0] + "/" + p[1] + "#" + p[3], githubWeb + "/" + p[0] + "/" + p[1] + "/" + kind + "/" + p[3]
}

func fetchGitHub(ctx context.Context, since time.Time, step func(string, string)) ([]Message, error) {
	creds, _ := Load("github")
	tok, err := githubToken(creds)
	if err != nil {
		return nil, err
	}
	hdr, me := githubHeader(tok), creds["user"]

	var notes []struct {
		ID        string
		Reason    string
		UpdatedAt string `json:"updated_at"`
		Subject   struct {
			Title, URL, Type string
			Comment          string `json:"latest_comment_url"`
		}
		Repository struct {
			Name string `json:"full_name"`
			HTML string `json:"html_url"`
		}
	}
	q := url.Values{"since": {since.UTC().Format(time.RFC3339)}, "per_page": {"50"}, "participating": {"true"}} // not everything watched
	if err := call(ctx, "GET", githubAPI+"/notifications?"+q.Encode(), hdr, nil, &notes); err != nil {
		return nil, err
	}
	var out []Message
	seen := map[string]bool{}
	for i, n := range notes {
		ref, link := subject(n.Subject.URL)
		if ref == "" {
			ref, link = "thread-"+n.ID, n.Repository.HTML
		}
		seen[ref] = true
		// One item per thread per day of activity: a re-run does not duplicate, and news on a thread
		// the person already closed still shows up.
		m := Message{Source: "github", ID: ref + "@" + n.UpdatedAt[:min(10, len(n.UpdatedAt))], When: n.UpdatedAt,
			Where: n.Repository.Name, Link: link, Text: n.Reason + " · " + n.Subject.Type + " · " + n.Subject.Title}
		if c := n.Subject.Comment; c != "" && c != n.Subject.URL && i < 20 { // who wrote last and what; best effort
			var last struct {
				Body string
				User struct{ Login string }
			}
			if call(ctx, "GET", c, hdr, nil, &last) == nil {
				m.Who, m.Mine = last.User.Login, last.User.Login == me
				m.Text += "\n" + clip(last.Body, 1500)
			}
		}
		out = append(out, m)
	}
	step("GitHub", fmt.Sprintf("%d notification(s)", len(notes)))

	var reviews struct {
		Items []struct {
			Number    int
			Title     string
			HTML      string `json:"html_url"`
			UpdatedAt string `json:"updated_at"`
			Repo      string `json:"repository_url"`
			User      struct{ Login string }
		}
	}
	q = url.Values{"q": {"is:open is:pr review-requested:@me archived:false"}, "per_page": {"30"}}
	if err := call(ctx, "GET", githubAPI+"/search/issues?"+q.Encode(), hdr, nil, &reviews); err != nil {
		return out, err
	}
	for _, r := range reviews.Items {
		_, repo, _ := strings.Cut(r.Repo, "/repos/")
		ref := fmt.Sprintf("%s#%d", repo, r.Number)
		if seen[ref] {
			continue
		}
		out = append(out, Message{Source: "github", ID: ref + "@review", Who: r.User.Login, When: r.UpdatedAt, Where: repo,
			Link: r.HTML, Text: "review_requested · PullRequest · " + r.Title})
	}
	step("GitHub", fmt.Sprintf("%d open review request(s)", len(reviews.Items)))
	return out, nil
}
