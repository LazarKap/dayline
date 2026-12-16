package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	tones = map[string]lipgloss.Color{"today": "#ef4444", "goals": "#3b82f6", "later": "#f59e0b",
		"fyi": "#6b7280", "corr": "#8b5cf6", "ok": "#10b981"}
	bold    = lipgloss.NewStyle().Bold(true)
	dim     = lipgloss.NewStyle().Foreground(lipgloss.Color("#6b7280"))
	soft    = lipgloss.NewStyle().Foreground(lipgloss.Color("#9ca3af"))
	pill    = lipgloss.NewStyle().Padding(0, 1).Background(lipgloss.Color("#374151")).Foreground(lipgloss.Color("#e5e7eb"))
	statusT = map[string]string{"applied": "ok", "pending": "later", "failed": "today"}
)

func fg(t string) lipgloss.Style { return lipgloss.NewStyle().Foreground(tones[t]) }
func badge(t, s string) string {
	return lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(lipgloss.Color("#111827")).Background(tones[t]).Render(s)
}

// wrap breaks text into lines of at most width cells; words longer than a line are cut.
func wrap(text string, width int) []string {
	if width < 10 {
		width = 10
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			for lipgloss.Width(word) > width {
				if line != "" {
					out, line = append(out, line), ""
				}
				cut := ansi.Truncate(word, width, "")
				out, word = append(out, cut), word[len(cut):]
			}
			if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > width {
				out, line = append(out, line), ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		out = append(out, line)
	}
	return out
}

func fit(s string, width int) string {
	if w := lipgloss.Width(s); w > width {
		return ansi.Truncate(s, width, "…")
	} else {
		return s + strings.Repeat(" ", width-w)
	}
}

func today() string { return time.Now().Format("2006-01-02") }

type entry struct {
	item *Item  // nil for a section heading
	tone string // section the card is in
	fold string // heading of a folded section
}

type row struct {
	text  string
	entry int // -1: not part of a selectable entry
}

type (
	tickMsg      time.Time
	correctedMsg struct{ err error }
)

type model struct {
	st      *Store
	cfg     Config
	day     string
	v       View
	err     error
	sel     int
	top     int
	fold    map[string]bool
	opened  map[int64]bool
	undo    [][]int64
	w, h    int
	input   textinput.Model
	mode    string // "", edit, tell, new
	sending bool
}

func newModel(st *Store, cfg Config, day string) model {
	in := textinput.New()
	in.CharLimit = 500
	m := model{st: st, cfg: cfg, day: day, fold: map[string]bool{"later": true, "fyi": true}, opened: map[int64]bool{}, input: in}
	m.reload()
	return m
}

func tick() tea.Cmd {
	return tea.Tick(15*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m model) Init() tea.Cmd { return tick() }

func (m *model) reload() {
	if v, err := m.st.Day(m.day); err != nil {
		m.err = err
	} else {
		m.v = v
	}
}

func (m model) wide() bool { return m.w >= 110 }
func (m model) leftWidth() int {
	if m.wide() {
		return m.w - 49
	}
	return m.w - 2
}

// build lays out the left column: section headings and cards, top to bottom.
func (m model) build() ([]row, []entry) {
	var rows []row
	var entries []entry
	lw := m.leftWidth()
	add := func(e int, s string) { rows = append(rows, row{s, e}) }

	card := func(it Item, tone string, also []Item) {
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
		if it.Body != "" || it.URL != "" {
			mark := "▸"
			if m.opened[it.ID] {
				mark = "▾"
			}
			meta = append(meta, dim.Render(mark+" detail"))
		}
		add(n, bar+ansi.Truncate(strings.Join(meta, " "), lw-3, "…"))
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
		items      []Item
	}{{"later", "LATER", m.v.Later}, {"fyi", "FYI", m.v.FYI}} {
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

// settle keeps the selection in range and the selected entry on screen.
func (m *model) settle() []entry {
	rows, entries := m.build()
	if m.sel >= len(entries) {
		m.sel = len(entries) - 1
	}
	if m.sel < 0 {
		m.sel = 0
	}
	first, last := -1, 0
	for i, r := range rows {
		if r.entry == m.sel {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	body := m.h - 4
	if m.top > first {
		m.top = first
	}
	if m.top < last-body+1 {
		m.top = last - body + 1
	}
	if m.sel == 0 || m.top < 0 {
		m.top = 0
	}
	if !m.wide() && m.sel == len(entries)-1 { // ponytail: the last entry shows the tail, so stacked corrections are visible
		if t := len(rows) + len(m.side(m.leftWidth())) - body; t > m.top {
			m.top = t
		}
	}
	return entries
}

func (m *model) change(op string, ids ...int64) {
	var actions []Action
	for _, id := range ids {
		actions = append(actions, Action{Op: op, ID: id})
	}
	_, m.err = m.st.Act(actions, today())
	m.reload()
}

func (m *model) ask(mode, prompt, value string) tea.Cmd {
	m.mode = mode
	m.input.Prompt = fg("corr").Bold(true).Render(prompt)
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.input.Width = m.w - lipgloss.Width(prompt) - 4
	return m.input.Focus()
}

func openURL(url string) {
	cmd := map[string]string{"darwin": "open", "windows": "explorer"}[runtime.GOOS]
	if cmd == "" {
		cmd = "xdg-open"
	}
	exec.Command(cmd, url).Start()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		m.reload()
		m.settle()
		return m, tick()
	case correctedMsg:
		m.sending, m.err = false, msg.err
		m.reload()
	case tea.KeyMsg:
		if m.mode != "" {
			return m.typing(msg)
		}
		entries := m.settle()
		var e entry
		if len(entries) > 0 {
			e = entries[m.sel]
		}
		it := e.item
		m.err = nil
		switch k := msg.String(); {
		case k == "q" || k == "ctrl+c":
			return m, tea.Quit
		case k == "j" || k == "down":
			m.sel++
		case k == "k" || k == "up":
			m.sel--
		case k == "g":
			m.sel = 0
		case k == "G":
			m.sel = len(entries) - 1
		case k == "tab":
			open := m.fold["later"]
			m.fold["later"], m.fold["fyi"] = !open, !open
		case k == "r":
			m.reload()
		case k == "n":
			return m, m.ask("new", "new item > ", "")
		case k == "u" && len(m.undo) > 0:
			m.change("reopen", m.undo[len(m.undo)-1]...)
			m.undo = m.undo[:len(m.undo)-1]
		case (k == "enter" || k == " ") && e.fold != "":
			m.fold[e.fold] = !m.fold[e.fold]
		case it == nil:
		case k == "enter" || k == " ":
			m.opened[it.ID] = !m.opened[it.ID]
		case k == "d" || k == "x":
			m.change(map[string]string{"d": "done", "x": "drop"}[k], it.ID)
			m.undo = append(m.undo, []int64{it.ID})
		case k == "f" && it.Kind == "ask":
			m.change(map[bool]string{true: "unfocus", false: "focus"}[e.tone == "today"], it.ID)
		case k == "e":
			return m, m.ask("edit", "title > ", it.Title)
		case k == "c" && !m.sending:
			return m, m.ask("tell", "tell the AI > ", "")
		case k == "o" && it.URL != "":
			openURL(it.URL)
		}
	}
	m.settle()
	return m, nil
}

// typing handles the one-line input at the bottom: Enter sends, Esc cancels.
func (m model) typing(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.mode = ""
		return m, nil
	case "enter":
		mode, text := m.mode, strings.TrimSpace(m.input.Value())
		m.mode = ""
		entries := m.settle()
		if text == "" {
			return m, nil
		}
		if mode == "new" {
			m.err = m.st.Add([]Item{{Source: "me", Kind: "ask", Title: text, Focus: true}}, today())
			m.reload()
			m.settle()
			return m, nil
		}
		if len(entries) == 0 || entries[m.sel].item == nil {
			return m, nil
		}
		it := entries[m.sel].item
		if mode == "edit" && text != it.Title {
			_, m.err = m.st.Act([]Action{{Op: "update", ID: it.ID, Fields: map[string]any{"title": text}}}, today())
			m.reload()
		}
		if mode == "tell" {
			m.sending = true
			st, id, ai := m.st, it.ID, openRouter(m.cfg)
			return m, func() tea.Msg {
				_, err := st.Correct(id, text, today(), ai)
				return correctedMsg{err}
			}
		}
		m.settle()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func hints(pairs ...string) string {
	var out []string
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, bold.Render(pairs[i])+" "+dim.Render(pairs[i+1]))
	}
	return strings.Join(out, dim.Render(" · "))
}

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	rows, entries := m.build()
	lw, body := m.leftWidth(), m.h-4
	side := m.side(46)
	if !m.wide() {
		for _, s := range m.side(lw) {
			rows = append(rows, row{s, -1})
		}
	}
	d, _ := time.Parse("2006-01-02", m.v.Day)
	ai := pill.Render("AI off · corrections wait for an agent")
	if m.cfg.APIKey != "" {
		ai = badge("ok", "AI on · "+m.cfg.Model)
	}
	out := []string{fit(" "+bold.Render("day")+fg("later").Bold(true).Render("line")+"  "+
		pill.Render(d.Format("Monday 2 January"))+" "+ai+" "+dim.Render(fmt.Sprint(m.v.Closed, " closed")), m.w), ""}
	for i := 0; i < body; i++ {
		left, right := "", ""
		if n := m.top + i; n < len(rows) {
			left = rows[n].text
		}
		if m.wide() && i < len(side) {
			right = side[i]
		}
		out = append(out, " "+fit(left, lw)+"  "+right)
	}
	status := ""
	if m.err != nil {
		status = " " + fg("today").Render(ansi.Truncate(m.err.Error(), m.w-2, "…"))
	}
	foot := hints("j/k", "move", "n", "new", "enter", "show/hide", "u", "undo", "q", "quit")
	if len(entries) > 0 && entries[m.sel].item != nil {
		e, focus := entries[m.sel], []string{}
		if e.item.Kind == "ask" {
			focus = []string{"f", map[bool]string{true: "later", false: "focus today"}[e.tone == "today"]}
		}
		foot = hints(append(append([]string{"d", "done"}, focus...), "x", "drop", "c", "tell the AI", "e", "edit",
			"enter", "detail", "o", "open", "n", "new", "u", "undo", "tab", "all", "q", "quit")...)
	}
	switch {
	case m.mode != "":
		foot = m.input.View()
	case m.sending:
		foot = fg("corr").Bold(true).Render("Sending your correction…")
	}
	return strings.Join(append(out, status, " "+ansi.Truncate(foot, m.w-2, "…")), "\n")
}
