package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func titles(list []Item) string {
	var t []string
	for _, it := range list {
		t = append(t, it.Title)
	}
	return strings.Join(t, "|")
}

func TestStoreAndScreen(t *testing.T) {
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

	m := newModel(st, Config{}, d)
	m.w, m.h = 100, 40
	m.settle()
	rows, entries := m.build()
	var text []string
	for _, r := range rows {
		text = append(text, ansi.Strip(r.text))
	}
	screen := strings.Join(text, "\n")
	for _, want := range []string{"TODAY", "sync tonight!", "▸ detail", "1 hosting", "second", "· first", "LATER  1  ▸ show"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "old chore") || strings.Contains(screen, "a note") || strings.Contains(screen, "the detail") {
		t.Errorf("folded or closed text is showing:\n%s", screen)
	}
	if len(entries) != 5 { // two focus cards, one goal card, two folded headings
		t.Errorf("entries: %d", len(entries))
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
	if _, err := st.Correct(999, "x", d, nil); err == nil {
		t.Fatal("a correction on a missing item must fail")
	}
}

func TestWrap(t *testing.T) {
	got := strings.Join(wrap("one two three https://example.com/a-very-long-link-that-does-not-fit", 12), "|")
	for _, l := range strings.Split(got, "|") {
		if len(l) > 12 {
			t.Fatalf("line too long: %q in %q", l, got)
		}
	}
	if !strings.HasPrefix(got, "one two|three|") {
		t.Fatalf("wrap: %q", got)
	}
}
