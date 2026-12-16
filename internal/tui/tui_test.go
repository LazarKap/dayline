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
	f := newForm([]string{"launch"})
	if _, ok := f.item(); ok || f.err == "" {
		t.Fatal("a form without a title must not create")
	}
	f.title.SetValue(" write the notes ")
	f.body.SetValue("for Friday")
	for where, want := range []store.Item{
		{Source: "me", Kind: "ask", Title: "write the notes", Body: "for Friday", Focus: true},
		{Source: "me", Kind: "ask", Title: "write the notes", Body: "for Friday"},
		{Source: "me", Kind: "moved", Title: "write the notes", Body: "for Friday", Goal: "launch"},
		{Source: "me", Kind: "fyi", Title: "write the notes", Body: "for Friday"},
	} {
		f.where = where
		if places[where].name == "Goal" {
			if _, ok := f.item(); ok {
				t.Fatal("Goal without a goal name must not create")
			}
			f.goal.SetValue("launch")
		}
		if got, ok := f.item(); !ok || got != want {
			t.Fatalf("%s: got %+v ok=%v", places[where].name, got, ok)
		}
	}
}
