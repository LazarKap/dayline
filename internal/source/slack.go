package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// SlackClientID is the distributed Slack app that browser sign-in uses (PKCE, no client secret). Empty until
// that app exists (docs/slack.md); DAYLINE_SLACK_CLIENT_ID overrides it. Pasting a token always works.
const SlackClientID = ""

// slackScope is the one user scope: search what the person can already see. Nothing can be posted with it.
const slackScope = "search:read"

var slackAPI, slackAuthorize = "https://slack.com/api", "https://slack.com/oauth/v2/authorize"

func slackClientID() string {
	if id := os.Getenv("DAYLINE_SLACK_CLIENT_ID"); id != "" {
		return id
	}
	return SlackClientID
}

// slackCall is call plus Slack's own envelope: errors arrive as {"ok": false, "error": "..."} with status 200.
func slackCall(ctx context.Context, tok, method string, q url.Values, out interface{ fail() string }) error {
	if err := call(ctx, "GET", slackAPI+"/"+method+"?"+q.Encode(), map[string]string{"Authorization": "Bearer " + tok}, nil, out); err != nil {
		return err
	}
	if e := out.fail(); e != "" {
		return fmt.Errorf("slack %s: %s", method, e)
	}
	return nil
}

type slackEnvelope struct {
	OK    bool
	Error string
}

func (e slackEnvelope) fail() string {
	if e.OK {
		return ""
	}
	return "error " + e.Error
}

func connectSlack(ctx context.Context, ask Ask, out io.Writer) error {
	creds := map[string]string{}
	label := "User token (xoxp-..., see docs/slack.md)"
	if slackClientID() != "" {
		label += ", or enter to sign in with the browser"
	}
	tok, err := ask(label, true)
	if err != nil {
		return err
	}
	switch {
	case tok != "":
		creds["token"] = tok
	case slackClientID() == "":
		return errors.New("no token given")
	default:
		creds["client_id"] = slackClientID()
		code, verifier, err := signIn(ctx, slackAuthorize, url.Values{"client_id": {creds["client_id"]}, "user_scope": {slackScope}}, out)
		if err != nil {
			return err
		}
		form := url.Values{"client_id": {creds["client_id"]}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirectURI()}}
		if err := token(ctx, slackAPI+"/oauth.v2.access", form, creds); err != nil {
			return err
		}
	}
	var me struct {
		slackEnvelope
		Team, User string
		UserID     string `json:"user_id"`
	}
	if err := slackCall(ctx, creds["token"], "auth.test", nil, &me); err != nil {
		return err
	}
	creds["user_id"], creds["user"], creds["team"] = me.UserID, me.User, me.Team
	fmt.Fprintf(out, "slack: connected to %s as %s\n", me.Team, me.User)
	return save("slack", creds)
}

// fetchSlack is three searches: messages that mention the person, direct messages to them, and what they wrote
// themselves, so the classifier can see what is already answered.
// ponytail: search returns one match for a burst of messages and has no thread view. If that loses asks,
// read the DM and thread history instead (im:history, mpim:history, channels:history, groups:history).
func fetchSlack(ctx context.Context, since time.Time, step func(string, string)) ([]Message, error) {
	tok, creds, err := access(ctx, "slack")
	if err != nil {
		return nil, err
	}
	me := creds["user_id"]
	after := " after:" + since.AddDate(0, 0, -1).Format("2006-01-02") // after: is exclusive and by day; exact cut below
	var out []Message
	seen := map[string]bool{}
	for _, s := range []struct{ query, label string }{
		{"<@" + me + ">" + after, "mention(s)"}, {"to:me" + after, "direct message(s)"}, {"from:me" + after, "of your own message(s)"}} {
		var res struct {
			slackEnvelope
			Messages struct {
				Matches []struct {
					Channel struct {
						ID, Name string
						IsIM     bool `json:"is_im"`
						IsMPIM   bool `json:"is_mpim"`
					}
					User, Username, Text, TS, Permalink string
				}
			}
		}
		q := url.Values{"query": {s.query}, "count": {"50"}, "sort": {"timestamp"}, "sort_dir": {"desc"}}
		if err := slackCall(ctx, tok, "search.messages", q, &res); err != nil {
			return out, err
		}
		n := 0
		for _, m := range res.Messages.Matches {
			sec, _ := strconv.ParseFloat(m.TS, 64)
			when := time.Unix(int64(sec), 0)
			id := m.Channel.ID + "-" + m.TS
			if when.Before(since) || seen[id] {
				continue
			}
			seen[id] = true
			n++
			where := "#" + m.Channel.Name
			if m.Channel.IsIM || m.Channel.IsMPIM {
				where = "direct message"
			}
			out = append(out, Message{Source: "slack", ID: id, Who: m.Username, When: when.Format(time.RFC3339), Where: where,
				Text: clip(strings.ReplaceAll(m.Text, "<@"+me+">", "@me"), 2000), Link: m.Permalink, Mine: m.User == me})
		}
		step("Slack", fmt.Sprintf("%d %s", n, s.label))
	}
	return out, nil
}
