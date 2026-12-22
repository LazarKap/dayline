package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/LazarKap/dayline/internal/store"
)

var triageKeys = map[string]string{"f": "focus", "l": "later", "p": "promised", "i": "fyi", "d": "done"}

// inboxKey handles a key on the Inbox screen: one key places the selected item.
func (m model) inboxKey(k string) (tea.Model, tea.Cmd) {
	it := m.v.Inbox[m.isel]
	m.err = nil
	switch k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.inbox = false
	case "j", "down":
		m.isel++
	case "k", "up":
		m.isel--
	case "enter", " ":
		m.opened[it.ID] = !m.opened[it.ID]
	case "o":
		if it.URL != "" {
			openURL(it.URL)
		}
	case "x":
		m.confirm = &confirm{it.ID, it.Title}
	case "u":
		if n := len(m.undo); n > 0 {
			m.change("reopen", m.undo[n-1]...)
			m.undo = m.undo[:n-1]
		}
	default:
		if choice := triageKeys[k]; choice != "" {
			if m.err = m.st.Triage(it.ID, choice, store.Today()); m.err == nil && choice == "done" {
				m.undo = append(m.undo, []int64{it.ID})
			}
			m.reload()
		}
	}
	m.settle()
	return m, nil
}

func (m model) inboxView() string {
	lw, body := m.w-2, m.h-4
	var rows []row
	for i, it := range m.v.Inbox {
		bar, title := fg("corr").Render("▌")+" ", bold
		if i == m.isel {
			bar, title = fg("corr").Render("█")+" ", bold.Foreground(lipgloss.Color("#111827")).Background(tones["corr"])
		}
		for _, l := range wrap(it.Title, lw-3) {
			rows = append(rows, row{bar + title.Render(l), i})
		}
		meta := []string{pill.Render(it.Source), fg(map[string]string{"ask": "later", "fyi": "fyi"}[it.Kind]).Render(it.Kind)}
		if it.Who != "" {
			meta = append(meta, soft.Render(it.Who))
		}
		if it.Due != "" {
			meta = append(meta, fg("today").Render("due "+it.Due))
		}
		if it.Body != "" || it.URL != "" {
			meta = append(meta, dim.Render(map[bool]string{true: "▾", false: "▸"}[m.opened[it.ID]]+" detail"))
		}
		rows = append(rows, row{bar + ansi.Truncate(strings.Join(meta, " "), lw-3, "…"), i})
		if m.opened[it.ID] {
			for _, l := range wrap(it.Body, lw-3) {
				rows = append(rows, row{bar + soft.Render(l), i})
			}
			if it.URL != "" {
				rows = append(rows, row{bar + fg("goals").Underline(true).Render(ansi.Truncate(it.URL, lw-3, "…")), i})
			}
		}
		rows = append(rows, row{"", -1})
	}
	top := 0
	for i, r := range rows { // scroll just far enough to show the whole selected item
		if r.entry == m.isel && i >= body {
			top = i - body + 1
		}
	}
	d, _ := time.Parse("2006-01-02", m.v.Day)
	full := ""
	if len(m.v.Today) >= store.MaxFocus {
		full = " " + fg("today").Bold(true).Render(fmt.Sprintf("Today is full (%d)", len(m.v.Today)))
	}
	out := []string{fit(" "+bold.Render("day")+fg("later").Bold(true).Render("line")+"  "+pill.Render(d.Format("Monday 2 January"))+
		" "+badge("corr", fmt.Sprint("INBOX ", len(m.v.Inbox), " new"))+" "+dim.Render("pick where each one goes")+full, m.w), ""}
	for i := 0; i < body; i++ {
		left := ""
		if n := top + i; n < len(rows) {
			left = rows[n].text
		}
		out = append(out, " "+fit(left, lw))
	}
	status := ""
	if m.err != nil {
		status = " " + fg("today").Render(ansi.Truncate(m.err.Error(), m.w-2, "…"))
	}
	foot := hints("f", "focus today", "l", "later", "p", "promised", "i", "fyi", "d", "done", "x", "drop",
		"enter", "detail", "esc", "skip", "q", "quit")
	return strings.Join(append(out, status, " "+ansi.Truncate(foot, m.w-2, "…")), "\n")
}
