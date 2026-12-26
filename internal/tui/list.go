package tui

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/LazarKap/dayline/internal/ai"
	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/store"
)

type (
	tickMsg      time.Time
	spinMsg      struct{}
	correctedMsg struct{ err error }
)

type model struct {
	st      *store.Store
	cfg     config.Config
	day     string
	v       store.View
	err     error
	sel     int
	top     int
	fold    map[string]bool
	opened  map[int64]bool
	undo    [][]int64
	w, h    int
	input   textinput.Model
	mode    string // "", tell
	sending bool
	spin    int      // frames left of the refresh animation
	inbox   bool     // the Inbox screen is showing: new items, one key each
	isel    int      // selection on the Inbox screen
	form    *form    // the "new item" and "edit item" dialog, when open
	confirm *confirm // the "drop?" dialog, when open
}

func newModel(st *store.Store, cfg config.Config, day string) model {
	in := textinput.New()
	in.CharLimit = 500
	m := model{st: st, cfg: cfg, day: day, fold: map[string]bool{"promised": true, "later": true, "fyi": true, "done": true}, opened: map[int64]bool{}, input: in}
	m.reload()
	m.inbox = len(m.v.Inbox) > 0
	return m
}

func tick() tea.Cmd {
	return tea.Tick(15*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func spinTick() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return spinMsg{} })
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

// settle keeps the selection in range and the selected entry on screen.
func (m *model) settle() []entry {
	m.isel = max(0, min(m.isel, len(m.v.Inbox)-1))
	if len(m.v.Inbox) == 0 { // after the last one it is the normal list
		m.inbox = false
	}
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
	var actions []store.Action
	for _, id := range ids {
		actions = append(actions, store.Action{Op: op, ID: id})
	}
	_, m.err = m.st.Act(actions, store.Today())
	m.reload()
}

// save stores what the form holds: a new item, or every editable field of an existing one.
func (m *model) save(it store.Item) {
	if it.ID == 0 {
		m.err = m.st.Add([]store.Item{it}, store.Today())
	} else {
		_, m.err = m.st.Act([]store.Action{
			{Op: "update", ID: it.ID, Fields: map[string]any{"title": it.Title, "body": it.Body, "kind": it.Kind,
				"goal": it.Goal, "who": it.Who, "due": it.Due, "promised": it.Promised}},
			{Op: map[bool]string{true: "focus", false: "unfocus"}[it.Focus], ID: it.ID}}, store.Today())
	}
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
	case spinMsg:
		if m.spin--; m.spin > 0 {
			return m, spinTick()
		}
	case correctedMsg:
		m.sending, m.err = false, msg.err
		m.reload()
	case tea.KeyMsg:
		if m.confirm != nil {
			if k := msg.String(); k == "y" || k == "enter" {
				m.change("drop", m.confirm.id)
				m.undo = append(m.undo, []int64{m.confirm.id})
			}
			m.confirm = nil // any other key keeps the item
			m.settle()
			return m, nil
		}
		if m.form != nil {
			if it, done := m.form.update(msg); done {
				if m.form = nil; it != nil {
					m.save(*it)
				}
				m.settle()
			}
			return m, nil
		}
		if m.mode != "" {
			return m.typing(msg)
		}
		if m.inbox {
			return m.inboxKey(msg.String())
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
			m.fold["promised"], m.fold["later"], m.fold["fyi"] = !open, !open, !open
		case k == "r":
			m.reload()
			m.settle()
			if m.spin == 0 {
				m.spin = 10
				return m, spinTick()
			}
			m.spin = 10
		case k == "i" && len(m.v.Inbox) > 0:
			m.inbox, m.isel = true, 0
		case k == "n" || (k == "e" && it != nil):
			var goals []string
			for _, g := range m.v.Goals {
				goals = append(goals, g.Name)
			}
			if k == "n" {
				it = nil
			}
			m.form = newForm(goals, store.Today(), it)
			return m, nil
		case it != nil && it.State != "open": // a card under Done: it can only be read or put back
			switch k {
			case "u", "d":
				m.change("reopen", it.ID)
			case "enter", " ":
				m.opened[it.ID] = !m.opened[it.ID]
			case "o":
				if it.URL != "" {
					openURL(it.URL)
				}
			}
		case k == "u" && len(m.undo) > 0:
			m.change("reopen", m.undo[len(m.undo)-1]...)
			m.undo = m.undo[:len(m.undo)-1]
		case (k == "enter" || k == " ") && e.fold != "":
			m.fold[e.fold] = !m.fold[e.fold]
		case it == nil:
		case k == "enter" || k == " ":
			m.opened[it.ID] = !m.opened[it.ID]
		case k == "d":
			m.change("done", it.ID)
			m.undo = append(m.undo, []int64{it.ID})
		case k == "x":
			m.confirm = &confirm{it.ID, it.Title}
		case k == "f" && it.Kind == "ask":
			m.change(map[bool]string{true: "unfocus", false: "focus"}[e.tone == "today"], it.ID)
			if e.tone == "today" && it.Due != "" && it.Due <= m.v.Day {
				m.err = errors.New("It is due, so it stays in Today. Press e to change the date.")
			}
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
		if len(entries) == 0 || entries[m.sel].item == nil {
			return m, nil
		}
		it := entries[m.sel].item
		if mode == "tell" {
			m.sending = true
			st, id, ai := m.st, it.ID, ai.OpenRouter(m.cfg)
			return m, func() tea.Msg {
				_, err := st.Correct(id, text, store.Today(), ai)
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
	if m.form != nil {
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, m.form.view())
	}
	if m.confirm != nil {
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, m.confirm.view())
	}
	if m.inbox {
		return m.inboxView()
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
	if n := len(m.v.Inbox); n > 0 {
		ai = badge("corr", fmt.Sprint("i · inbox ", n)) + " " + ai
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
	} else if m.spin > 3 {
		status = " " + fg("corr").Bold(true).Render(string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[m.spin%10])+" refreshing")
	} else if m.spin > 0 {
		status = " " + fg("corr").Bold(true).Render("✓ up to date")
	}
	foot := hints("j/k", "move", "n", "new", "enter", "show/hide", "u", "undo", "r", "refresh", "q", "quit")
	if len(entries) > 0 && entries[m.sel].item != nil && entries[m.sel].item.State != "open" {
		foot = hints("u", "put it back", "enter", "detail", "o", "open", "j/k", "move", "r", "refresh", "q", "quit")
	} else if len(entries) > 0 && entries[m.sel].item != nil {
		e, focus := entries[m.sel], []string{}
		if e.item.Kind == "ask" {
			focus = []string{"f", map[bool]string{true: "not today", false: "focus today"}[e.tone == "today"]}
		}
		foot = hints(append(append([]string{"d", "done"}, focus...), "x", "drop", "c", "tell the AI", "e", "edit",
			"enter", "detail", "o", "open", "n", "new", "u", "undo", "tab", "all", "r", "refresh", "q", "quit")...)
	}
	switch {
	case m.mode != "":
		foot = m.input.View()
	case m.sending:
		foot = fg("corr").Bold(true).Render("Sending your correction…")
	}
	return strings.Join(append(out, status, " "+ansi.Truncate(foot, m.w-2, "…")), "\n")
}

// Run opens the list for one day and returns when the person quits.
func Run(st *store.Store, cfg config.Config, day string) error {
	_, err := tea.NewProgram(newModel(st, cfg, day), tea.WithAltScreen()).Run()
	return err
}
