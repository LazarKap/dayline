package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/LazarKap/dayline/internal/store"
)

type entry struct {
	item *store.Item // nil for a section heading
	tone string      // section the card is in
	fold string      // heading of a folded section
}

const maxAlso = 3

type row struct {
	text  string
	entry int // -1: not part of a selectable entry
}

// build lays out the left column: section headings and cards, top to bottom.
func (m model) build() ([]row, []entry) {
	var rows []row
	var entries []entry
	lw := m.leftWidth()
	add := func(e int, s string) { rows = append(rows, row{s, e}) }

	card := func(it store.Item, tone string, also []store.Item) {
		n, item := len(entries), it
		entries = append(entries, entry{item: &item, tone: tone})
		selected, bar := n == m.sel, fg(tone).Render("▌")+" "
		titleStyle := bold
		if selected {
			bar = fg(tone).Render("█") + " "
			titleStyle = bold.Foreground(lipgloss.Color("#111827")).Background(tones[tone])
		}
		put := func(st lipgloss.Style, text string) {
			for _, l := range wrap(text, lw-3) {
				add(n, bar+st.Render(l))
			}
		}
		if tone == "goals" {
			put(fg("goals").Bold(true), it.Goal)
		}
		put(titleStyle, it.Title)
		meta := []string{pill.Render(it.Source)}
		if it.State != "open" {
			when, _ := time.Parse("2006-01-02 15:04:05", it.ClosedAt)
			label := it.State
			if !when.IsZero() {
				label += " " + when.Format("Mon 2 Jan 15:04")
			}
			meta = append(meta, fg("done").Render(label))
		}
		if it.Who != "" {
			meta = append(meta, soft.Render(it.Who))
		}
		if it.Goal != "" && tone != "goals" {
			meta = append(meta, fg("goals").Render("goal "+it.Goal))
		}
		a, _ := time.Parse("2006-01-02", it.Day)
		b, _ := time.Parse("2006-01-02", m.v.Day)
		if age := int(b.Sub(a).Hours() / 24); age > 0 {
			meta = append(meta, fg("later").Render(fmt.Sprintf("%dd old", age)))
		}
		if due, err := time.Parse("2006-01-02", it.Due); err == nil {
			switch left := int(due.Sub(b).Hours() / 24); {
			case left < 0:
				meta = append(meta, fg("today").Bold(true).Render(fmt.Sprintf("overdue %dd", -left)))
			case left == 0:
				meta = append(meta, fg("today").Bold(true).Render("due today"))
			default:
				meta = append(meta, fg("promised").Render("due "+due.Format("Mon 2 Jan")))
			}
		}
		if it.Body != "" || it.URL != "" {
			mark := "▸"
			if m.opened[it.ID] {
				mark = "▾"
			}
			meta = append(meta, dim.Render(mark+" detail"))
		}
		add(n, bar+ansi.Truncate(strings.Join(meta, " "), lw-3, "…"))
		if extra := len(also) - maxAlso; extra > 0 { // a goal card lists its newest earlier movements only
			also = also[extra:]
			put(dim, fmt.Sprintf("· %d earlier, still open", extra))
		}
		for _, o := range also {
			put(dim, "· "+o.Title)
		}
		if m.opened[it.ID] {
			if it.Body != "" {
				put(soft, it.Body)
			}
			if it.URL != "" {
				add(n, bar+fg("goals").Underline(true).Render(ansi.Truncate(it.URL, lw-3, "…")))
			}
		}
		add(-1, "")
	}

	heading := func(key, title string, count int) bool {
		n, hint := -1, ""
		if folded, can := m.fold[key]; can && count > 0 {
			n = len(entries)
			entries = append(entries, entry{fold: key})
			hint = "  ▾ hide"
			if folded {
				hint = "  ▸ show"
			}
		}
		st := fg(key).Bold(true)
		if n >= 0 && n == m.sel {
			st = st.Reverse(true)
		}
		add(n, st.Render(" "+title+" ")+" "+dim.Render(fmt.Sprint(count)+hint))
		return !m.fold[key]
	}

	heading("today", "TODAY", len(m.v.Today))
	if len(m.v.Today) == 0 {
		add(-1, dim.Render(" Nothing in focus. Press f on an item in Later, or n to add one."))
		add(-1, "")
	}
	for _, it := range m.v.Today {
		card(it, "today", nil)
	}
	heading("goals", "GOALS", len(m.v.Goals))
	if len(m.v.Goals) == 0 {
		add(-1, "")
	}
	for _, g := range m.v.Goals {
		last := g.Items[len(g.Items)-1]
		last.Goal = g.Name
		card(last, "goals", g.Items[:len(g.Items)-1])
	}
	for _, sec := range []struct {
		key, title string
		items      []store.Item
	}{{"promised", "PROMISED", m.v.Promised}, {"later", "LATER", m.v.Later}, {"fyi", "FYI", m.v.FYI},
		{"done", "DONE", m.v.Done}} {
		if heading(sec.key, sec.title, len(sec.items)) {
			for _, it := range sec.items {
				card(it, sec.key, nil)
			}
		} else {
			add(-1, "")
		}
	}
	if len(entries) == 0 {
		for _, l := range []string{"Your list is empty.", "",
			"Press n to add something yourself, or let your agent fill it:",
			`  echo '[{"source":"slack","kind":"ask","title":"Reply to Sam","focus":true}]' | dayline add`,
			"", "dayline help shows every command."} {
			add(-1, " "+soft.Render(l))
		}
	}
	return rows, entries
}

// side is the Corrections column.
func (m model) side(width int) []string {
	out := []string{fg("corr").Bold(true).Render(" CORRECTIONS ")}
	if len(m.v.Corrections) == 0 {
		for _, l := range wrap("Press c on any item and say what is wrong, in your own words.", width-1) {
			out = append(out, " "+dim.Render(l))
		}
	}
	bar := fg("corr").Render("▌") + " "
	put := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, width-3) {
			out = append(out, bar+st.Render(l))
		}
	}
	for _, c := range m.v.Corrections {
		put(dim, "on: "+c.ItemTitle)
		put(lipgloss.NewStyle(), "You: "+c.Text)
		reply := c.Reply
		if reply == "" && c.Status == "pending" {
			reply = "Waiting for an agent to apply this."
		}
		if reply != "" {
			put(fg("corr"), reply)
		}
		label := c.Status
		if c.By != "" {
			label += " by " + c.By
		}
		out = append(out, bar+badge(statusT[c.Status], label))
		for _, a := range c.Actions {
			put(dim, "· "+a)
		}
		for _, f := range c.Facts {
			put(dim, "· noted: "+f)
		}
		out = append(out, "")
	}
	return out
}
