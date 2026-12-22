package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func titles(list []Item) string {
	var t []string
	for _, it := range list {
		t = append(t, it.Title)
	}
	return strings.Join(t, "|")
}

func TestStore(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := "2026-01-02"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.Add([]Item{
		{Source: "s", Kind: "ask", Title: "sync tonight", Ref: "a", Focus: true, Body: "the detail"},
		{Source: "s", Kind: "ask", Title: "read RFC before the sync", Ref: "b", Focus: true},
		{Source: "s", Kind: "ask", Title: "old chore", Ref: "c", Day: "2026-01-01"},
		{Source: "s", Kind: "moved", Goal: "1 hosting", Title: "first", Ref: "m1"},
		{Source: "s", Kind: "moved", Goal: "1 hosting", Title: "second", Ref: "m2"},
		{Source: "s", Kind: "fyi", Title: "a note", Ref: "f"}}, d))
	must(st.Add([]Item{{Source: "s", Kind: "ask", Title: "sync tonight!", Ref: "a", Body: "the detail"}}, "2026-01-03")) // same ref: update, keep day and focus
	v, err := st.Day(d)
	must(err)
	if titles(v.Today) != "sync tonight!|read RFC before the sync" || titles(v.Later) != "old chore" ||
		len(v.Goals) != 1 || titles(v.Goals[0].Items) != "first|second" || titles(v.FYI) != "a note" {
		t.Fatalf("day view: %+v", v)
	}

	fake := func(any) (Reply, error) {
		return Reply{Reply: "Understood.", Facts: []string{"The sync was in the morning."}, Actions: []Action{
			{Op: "done", ID: 1}, {Op: "update", ID: 2, Fields: map[string]any{"title": "read RFC", "state": "x"}},
			{Op: "create", Fields: map[string]any{"kind": "ask", "title": "find out the outcome"}}}}, nil
	}
	c, err := st.Correct(1, "it was this morning", d, fake)
	must(err)
	v, _ = st.Day(d)
	if c.Status != "applied" || c.By != "ai" || len(c.Actions) != 3 || titles(v.Today) != "read RFC" ||
		titles(v.Later) != "old chore|find out the outcome" || v.Closed != 1 {
		t.Fatalf("applied correction: %+v\n%+v", c, v)
	}
	bad, err := st.Correct(2, "x", d, func(any) (Reply, error) { // one bad id: nothing is applied
		return Reply{Actions: []Action{{Op: "drop", ID: 2}, {Op: "done", ID: 999}}}, nil
	})
	must(err)
	v, _ = st.Day(d)
	if bad.Status != "failed" || titles(v.Today) != "read RFC" {
		t.Fatalf("failed correction: %+v", bad)
	}
	if f, _ := st.Correct(2, "x", d, func(any) (Reply, error) { return Reply{}, errors.New("down") }); f.Status != "failed" {
		t.Fatalf("ai error: %+v", f)
	}
	p, err := st.Correct(2, "later", d, nil) // no AI: waits for an agent
	must(err)
	pending, _ := st.Corrections("pending", "")
	if p.Status != "pending" || len(pending) != 1 {
		t.Fatalf("pending: %+v %d", p, len(pending))
	}
	must(st.Resolve(p.ID, Reply{Reply: "ok", Actions: []Action{{Op: "unfocus", ID: 2}}}, d))
	unsynced, _ := st.Corrections("unsynced", "")
	v, _ = st.Day(d)
	if len(unsynced) != 2 || len(v.Today) != 0 || v.Corrections[0].By != "agent" {
		t.Fatalf("agent apply: %d unsynced, today %d", len(unsynced), len(v.Today))
	}
	next, _ := st.Day("2026-01-03") // the next day: open items carry over, only the focus expires
	if len(next.Today) != 0 || len(next.Goals) != 1 || len(next.Goals[0].Items) != 2 || titles(next.FYI) != "a note" {
		t.Fatalf("carry-over: %+v", next)
	}
	if _, err := st.Correct(999, "x", d, nil); err == nil {
		t.Fatal("a correction on a missing item must fail")
	}
}

func TestPromised(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := "2026-01-02"
	if err := st.Add([]Item{
		{Source: "s", Kind: "ask", Title: "undated", Ref: "a", Promised: true},
		{Source: "s", Kind: "ask", Title: "dated", Ref: "b", Promised: true, Due: "2026-01-04"},
		{Source: "s", Kind: "ask", Title: "chore", Ref: "c"}}, d); err != nil {
		t.Fatal(err)
	}
	if st.Add([]Item{{Source: "s", Kind: "ask", Title: "x", Due: "soon"}}, d) == nil {
		t.Fatal("a due date that is not a date must be refused")
	}
	v, _ := st.Day(d)
	if titles(v.Promised) != "dated|undated" || titles(v.Later) != "chore" || len(v.Today) != 0 {
		t.Fatalf("before the due date: %+v", v)
	}
	if v, _ = st.Day("2026-01-05"); titles(v.Today) != "dated" || titles(v.Promised) != "undated" {
		t.Fatalf("on and after the due date it sits in Today: %+v", v)
	}
	if err := st.Add([]Item{{Source: "s", Kind: "ask", Title: "dated", Ref: "b"}}, d); err != nil { // re-sent bare: keeps both
		t.Fatal(err)
	}
	if _, err := st.Act([]Action{{Op: "update", ID: 1, Fields: map[string]any{"due": "2026-01-03", "promised": false, "who": ""}}}, d); err != nil {
		t.Fatal(err)
	}
	if v, _ = st.Day(d); titles(v.Promised) != "dated" || titles(v.Later) != "undated|chore" || v.Later[0].Due != "2026-01-03" {
		t.Fatalf("after the edit: %+v", v)
	}
	st.Act([]Action{{Op: "done", ID: 3}, {Op: "drop", ID: 1}}, d)
	if v, _ = st.Day(d); len(v.Done) != 2 || v.Done[0].ClosedAt == "" || titles(v.Later) != "" {
		t.Fatalf("closed items are listed under Done: %+v", v)
	}
	st.Act([]Action{{Op: "reopen", ID: 1}}, d)
	if v, _ = st.Day(d); titles(v.Done) != "chore" || titles(v.Later) != "undated" || v.Later[0].ClosedAt != "" {
		t.Fatalf("a reopened item is back where it was: %+v", v)
	}
	if _, err := st.Act([]Action{{Op: "update", ID: 1, Fields: map[string]any{"due": "friday"}}}, d); err == nil {
		t.Fatal("an update with a bad due date must fail")
	}
}

func TestInbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	old, err := sql.Open("sqlite", path) // a file from before the inbox: its rows must survive and count as triaged
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`create table items(id integer primary key, day text not null, source text not null,
		kind text not null, goal text, title text not null, body text, who text, url text, ref text,
		state text not null default 'open', created_at text not null default current_timestamp, focus_day text, due text,
		promised integer not null default 0, closed_at text, unique(source, ref));
		insert into items(day, source, kind, title, ref) values('2026-01-01','s','ask','from before','old')`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := "2026-01-02"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	v, err := st.Day(d)
	must(err)
	if titles(v.Later) != "from before" || len(v.Inbox) != 0 {
		t.Fatalf("migrated file: %+v", v)
	}
	must(st.Collect([]Item{
		{Source: "s", Kind: "ask", Title: "from before, reworded", Ref: "old"},
		{Source: "s", Kind: "ask", Title: "new ask", Ref: "a", Who: "Sam"},
		{Source: "s", Kind: "fyi", Title: "new note", Ref: "f"},
		{Source: "s", Kind: "ask", Title: "dated", Ref: "b", Due: d},
		{Source: "s", Kind: "moved", Goal: "g", Title: "movement", Ref: "m"}}, d))
	must(st.Add([]Item{{Source: "me", Kind: "ask", Title: "typed by hand"}}, d))
	v, _ = st.Day(d)
	if titles(v.Inbox) != "dated|new note|new ask" || titles(v.Today) != "dated" { // newest first; a due item is in Today anyway
		t.Fatalf("inbox after collect: %q today %q", titles(v.Inbox), titles(v.Today))
	}
	must(st.Triage(3, "promised", d))                                                     // the fyi turns into a promise
	must(st.Triage(2, "fyi", d))                                                          // the ask turns into an fyi
	must(st.Collect([]Item{{Source: "s", Kind: "fyi", Title: "new note!", Ref: "f"}}, d)) // re-sent: text refreshed, not untriaged
	v, _ = st.Day(d)
	if titles(v.Inbox) != "dated" || titles(v.FYI) != "new ask|new note!" || titles(v.Promised) != "" {
		t.Fatalf("after triage and re-send: inbox %q fyi %q promised %q", titles(v.Inbox), titles(v.FYI), titles(v.Promised))
	}
	must(st.Triage(3, "promised", d))
	must(st.Triage(4, "later", d)) // it is due, so it stays in Today, and leaves the inbox
	if v, _ = st.Day(d); len(v.Inbox) != 0 || titles(v.Promised) != "new note!" || titles(v.Today) != "dated" {
		t.Fatalf("inbox emptied: %+v", v)
	}
	for i := 0; i < MaxFocus; i++ { // Today holds five: dated, plus four of these
		must(st.Collect([]Item{{Source: "s", Kind: "ask", Title: "n", Ref: fmt.Sprint("n", i)}}, d))
		v, _ = st.Day(d)
		err = st.Triage(v.Inbox[0].ID, "focus", d)
		if full := i == MaxFocus-1; (err != nil) != full {
			t.Fatalf("focus %d: %v", i, err)
		}
	}
	if v, _ = st.Day(d); len(v.Today) != MaxFocus || len(v.Inbox) != 1 {
		t.Fatalf("a refused focus leaves the item in the inbox: today %d inbox %d", len(v.Today), len(v.Inbox))
	}
	must(st.Triage(v.Inbox[0].ID, "drop", d))
	if st.Triage(1, "soon", d) == nil || st.Triage(999, "later", d) == nil {
		t.Fatal("an unknown choice or item must fail")
	}
	if v, _ = st.Day(d); len(v.Inbox) != 0 || len(v.Done) != 1 {
		t.Fatalf("dropped: %+v", v)
	}
}
