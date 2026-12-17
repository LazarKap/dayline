package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/store"
)

func TestScreen(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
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
	must(st.Add([]store.Item{
		{Source: "s", Kind: "ask", Title: "sync tonight", Ref: "a", Focus: true, Body: "the detail"},
		{Source: "s", Kind: "ask", Title: "read RFC before the sync", Ref: "b", Focus: true},
		{Source: "s", Kind: "ask", Title: "old chore", Ref: "c", Day: "2026-01-01"},
		{Source: "s", Kind: "ask", Title: "owed to Sam", Ref: "p", Promised: true, Due: "2026-01-09"},
		{Source: "s", Kind: "ask", Title: "due now", Ref: "q", Promised: true, Due: "2026-01-02"},
		{Source: "s", Kind: "moved", Goal: "1 hosting", Title: "first", Ref: "m1"},
		{Source: "s", Kind: "moved", Goal: "1 hosting", Title: "second", Ref: "m2"},
		{Source: "s", Kind: "fyi", Title: "a note", Ref: "f"}}, d))
	must(st.Add([]store.Item{{Source: "s", Kind: "ask", Title: "sync tonight!", Ref: "a", Body: "the detail"}}, "2026-01-03")) // same ref: update, keep day and focus
	m := newModel(st, config.Config{}, d)
	m.w, m.h = 100, 40
	m.settle()
	rows, entries := m.build()
	var text []string
	for _, r := range rows {
		text = append(text, ansi.Strip(r.text))
	}
	screen := strings.Join(text, "\n")
	for _, want := range []string{"TODAY", "sync tonight!", "▸ detail", "1 hosting", "second", "· first", "LATER  1  ▸ show",
		"PROMISED  1  ▸ show", "due now", "due today"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "old chore") || strings.Contains(screen, "owed to Sam") || strings.Contains(screen, "a note") || strings.Contains(screen, "the detail") {
		t.Errorf("folded or closed text is showing:\n%s", screen)
	}
	if len(entries) != 7 { // three cards in Today, one goal card, three folded headings (Done is empty)
		t.Errorf("entries: %d", len(entries))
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

func TestForm(t *testing.T) {
	f := newForm([]string{"launch"}, "2026-01-02", nil) // a Friday
	if _, ok := f.item(); ok || f.err == "" {
		t.Fatal("a form without a title must not create")
	}
	f.in[fTitle].SetValue(" write the notes ")
	f.in[fBody].SetValue("for Friday")
	f.in[fWho].SetValue("Sam")
	f.in[fDue].SetValue("mon")
	base := store.Item{Source: "me", Kind: "ask", Title: "write the notes", Body: "for Friday", Who: "Sam", Due: "2026-01-05"}
	today, promised, goal, fyi := base, base, base, base
	today.Focus, promised.Promised = true, true
	goal.Kind, goal.Goal, goal.Who, goal.Due = "moved", "launch", "", ""
	fyi.Kind, fyi.Who, fyi.Due = "fyi", "", ""
	for where, want := range []store.Item{today, promised, base, goal, fyi} {
		f.where = where
		if places[where].name == "Goal" {
			if _, ok := f.item(); ok {
				t.Fatal("Goal without a goal name must not create")
			}
			f.in[fGoal].SetValue("launch")
		}
		if got, ok := f.item(); !ok || got != want {
			t.Fatalf("%s: got %+v ok=%v", places[where].name, got, ok)
		}
	}
	f.where = 1
	f.in[fDue].SetValue("next year")
	if _, ok := f.item(); ok || f.field != fDue {
		t.Fatal("a due date that cannot be read must not save")
	}
	for in, want := range map[string]string{"": "", "2026-02-01": "2026-02-01", "today": "2026-01-02", "tomorrow": "2026-01-03",
		"+10": "2026-01-12", "fri": "2026-01-09", "Sunday": "2026-01-04"} {
		if got, err := parseDue(in, "2026-01-02"); err != nil || got != want {
			t.Errorf("parseDue(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// editing: the form opens on the item's own place and keeps what it does not show
	e := newForm(nil, "2026-01-02", &store.Item{ID: 7, Kind: "ask", Title: "review", Goal: "launch", Who: "Jo", Promised: true})
	e.in[fDue].SetValue("+1")
	got, ok := e.item()
	if want := (store.Item{ID: 7, Source: "me", Kind: "ask", Title: "review", Goal: "launch", Who: "Jo", Due: "2026-01-03", Promised: true}); !ok ||
		places[e.where].name != "Promised" || got != want {
		t.Fatalf("edit: %s %+v ok=%v", places[e.where].name, got, ok)
	}
}
