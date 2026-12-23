package source

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// Atlassian Cloud: Jira and Confluence on one site, with the person's own email and API token (basic auth).

func atlassianHeader(creds map[string]string) map[string]string {
	return map[string]string{"Authorization": "Basic " +
		base64.StdEncoding.EncodeToString([]byte(creds["email"]+":"+creds["token"]))}
}

func connectAtlassian(ctx context.Context, ask Ask, out io.Writer) error {
	fmt.Fprintln(out, "Create an API token at https://id.atlassian.com/manage-profile/security/api-tokens")
	site, err := ask("Site URL (https://your-team.atlassian.net)", false)
	if err != nil {
		return err
	}
	email, err := ask("Email", false)
	if err != nil {
		return err
	}
	tok, err := ask("API token", true)
	if err != nil {
		return err
	}
	site = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(site), "/"), "/wiki")
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	if tok == "" {
		return errors.New("no token given")
	}
	creds := map[string]string{"site": site, "email": email, "token": tok}
	var me person
	if err := call(ctx, "GET", site+"/rest/api/2/myself", atlassianHeader(creds), nil, &me); err != nil {
		return err
	}
	creds["account"], creds["user"] = me.ID, me.Name
	fmt.Fprintf(out, "atlassian: connected to %s as %s\n", site, me.Name)
	return save("atlassian", creds)
}

func fetchAtlassian(ctx context.Context, since time.Time, step func(string, string)) ([]Message, error) {
	creds, _ := Load("atlassian")
	site, hdr := creds["site"], atlassianHeader(creds)
	var out []Message

	// API v2, not v3: comment bodies come as plain text instead of a document tree.
	var jira struct {
		Issues []struct {
			Key    string
			Fields struct {
				Summary  string
				Updated  string
				Due      string `json:"duedate"`
				Status   struct{ Name string }
				Assignee person
				Reporter person
				Comment  struct {
					Comments []struct {
						ID, Body, Created string
						Author            person
					}
				}
			}
		}
	}
	q := url.Values{"maxResults": {"50"}, "fields": {"summary,status,assignee,reporter,updated,duedate,comment"},
		"jql": {fmt.Sprintf(`(assignee = currentUser() OR reporter = currentUser() OR watcher = currentUser()) AND updated >= "%s" ORDER BY updated DESC`,
			since.Format("2006-01-02 15:04"))}}
	jiraErr := call(ctx, "GET", site+"/rest/api/2/search/jql?"+q.Encode(), hdr, nil, &jira)
	for _, is := range jira.Issues {
		f := is.Fields
		m := Message{Source: "jira", ID: is.Key, Who: f.Reporter.Name, When: f.Updated, Where: is.Key,
			Link: site + "/browse/" + is.Key,
			Text: fmt.Sprintf("%s · status %s · assignee %s", f.Summary, f.Status.Name, f.Assignee.Name)}
		if f.Due != "" {
			m.Text += " · due " + f.Due
		}
		if n := len(f.Comment.Comments); n > 0 {
			c := f.Comment.Comments[n-1]
			m.Text += "\nlast comment, by " + c.Author.Name + ": " + clip(c.Body, 1500)
			if t, err := time.Parse("2006-01-02T15:04:05.000-0700", c.Created); err == nil && !t.Before(since) {
				// a new comment is a new thing to answer, even on an issue the person already closed in the list
				m.ID, m.Who, m.Mine = is.Key+"@c"+c.ID, c.Author.Name, c.Author.ID == creds["account"]
			}
		}
		out = append(out, m)
	}
	if jiraErr == nil {
		step("Jira", fmt.Sprintf("%d issue(s) changed", len(jira.Issues)))
	}

	var wiki struct {
		Results []struct {
			Title, Excerpt, URL string
			Content             struct {
				ID      string
				Version struct {
					When string
					By   person
				}
			}
		}
	}
	q = url.Values{"limit": {"25"}, "expand": {"content.version"},
		"cql": {fmt.Sprintf(`mention = currentUser() AND lastmodified >= "%s" ORDER BY lastmodified DESC`, since.Format("2006-01-02"))}}
	wikiErr := call(ctx, "GET", site+"/wiki/rest/api/search?"+q.Encode(), hdr, nil, &wiki)
	for _, r := range wiki.Results {
		if r.Content.ID == "" {
			continue
		}
		v := r.Content.Version
		out = append(out, Message{Source: "confluence", ID: r.Content.ID, Who: v.By.Name, When: v.When, Where: r.Title,
			Link: site + "/wiki" + r.URL, Mine: v.By.ID == creds["account"],
			Text: "mentions me · " + r.Title + "\n" + clip(hl.Replace(r.Excerpt), 1500)})
	}
	if wikiErr == nil {
		step("Confluence", fmt.Sprintf("%d page(s) or comment(s) mention you", len(wiki.Results)))
	}
	if jiraErr != nil && wikiErr != nil { // a site may have only one of the two products
		return nil, jiraErr
	}
	return out, nil
}

type person struct {
	ID   string `json:"accountId"`
	Name string `json:"displayName"`
}

var hl = strings.NewReplacer("@@@hl@@@", "", "@@@endhl@@@", "")
