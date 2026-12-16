package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/LazarKap/dayline/internal/store"
)

// places are where a new item can sit; the tone colours the choice.
var places = []struct{ name, tone, hint string }{
	{"Today", "today", "in focus today"},
	{"Later", "later", "an open ask, folded away"},
	{"Goal", "goals", "something that moved on a goal"},
	{"FYI", "fyi", "worth knowing, nothing owed"},
}

const (
	fTitle = iota
	fBody
	fWhere
	fGoal
)

// form is the "new item" dialog: title, description, where it sits, and a goal name when it sits under Goals.
type form struct {
	title, body, goal textinput.Model
	where, field      int
	err               string
}

func newForm(goals []string) *form {
	in := func(placeholder string) textinput.Model {
		t := textinput.New()
		t.Prompt, t.Placeholder, t.CharLimit, t.Width = "", placeholder, 500, 54
		return t
	}
	f := &form{title: in("What needs doing"), body: in("Optional: detail, a link, who asked"), goal: in("Goal name")}
	if len(goals) > 0 {
		f.goal.Placeholder = "e.g. " + strings.Join(goals, ", ")
	}
	f.focus()
	return f
}

func (f *form) last() int {
	if places[f.where].name == "Goal" {
		return fGoal
	}
	return fWhere
}

func (f *form) focus() {
	f.title.Blur()
	f.body.Blur()
	f.goal.Blur()
	switch f.field {
	case fTitle:
		f.title.Focus()
	case fBody:
		f.body.Focus()
	case fGoal:
		f.goal.Focus()
	}
}

// item is what the form would create; ok is false, with f.err set, when something is missing.
func (f *form) item() (it store.Item, ok bool) {
	it = store.Item{Source: "me", Kind: "ask", Title: strings.TrimSpace(f.title.Value()), Body: strings.TrimSpace(f.body.Value())}
	if it.Title == "" {
		f.err, f.field = "A title is needed.", fTitle
		f.focus()
		return it, false
	}
	switch places[f.where].name {
	case "Today":
		it.Focus = true
	case "Goal":
		it.Kind, it.Goal = "moved", strings.TrimSpace(f.goal.Value())
		if it.Goal == "" {
			f.err, f.field = "Name the goal it sits under.", fGoal
			f.focus()
			return it, false
		}
	case "FYI":
		it.Kind = "fyi"
	}
	return it, true
}

// update handles one key; done is true when the dialog should close, and it is non-nil when there is something to create.
func (f *form) update(msg tea.KeyMsg) (it *store.Item, done bool) {
	f.err = ""
	move := func(by int) {
		n := f.last() + 1
		f.field = (f.field + by + n) % n
		f.focus()
	}
	switch k := msg.String(); {
	case k == "esc" || k == "ctrl+c":
		return nil, true
	case k == "ctrl+s" || (k == "enter" && f.field == f.last()):
		if made, ok := f.item(); ok {
			return &made, true
		}
	case k == "enter" || k == "tab" || k == "down":
		move(1)
	case k == "shift+tab" || k == "up":
		move(-1)
	case f.field == fWhere && (k == "left" || k == "h"):
		f.where = (f.where + len(places) - 1) % len(places)
	case f.field == fWhere && (k == "right" || k == "l" || k == " "):
		f.where = (f.where + 1) % len(places)
	case f.field == fTitle:
		f.title, _ = f.title.Update(msg)
	case f.field == fBody:
		f.body, _ = f.body.Update(msg)
	case f.field == fGoal:
		f.goal, _ = f.goal.Update(msg)
	}
	return nil, false
}

func (f *form) view() string {
	label := func(field int, s string) string {
		if f.field == field {
			return fg("later").Bold(true).Render("› " + s)
		}
		return dim.Render("  " + s)
	}
	var choice []string
	for i, p := range places {
		if i == f.where {
			choice = append(choice, badge(p.tone, p.name))
		} else {
			choice = append(choice, dim.Render(" "+p.name+" "))
		}
	}
	b := []string{bold.Render("New item"), "",
		label(fTitle, "Title"), "  " + f.title.View(), "",
		label(fBody, "Description"), "  " + f.body.View(), "",
		label(fWhere, "Where it sits"), "  " + strings.Join(choice, " ") + "  " + dim.Render(places[f.where].hint)}
	if f.last() == fGoal {
		b = append(b, "", label(fGoal, "Goal"), "  "+f.goal.View())
	}
	b = append(b, "", fg("today").Render(f.err),
		hints("tab", "next", "←/→", "where", "enter", "next, then create", "esc", "cancel"))
	return box("later", b)
}

// confirm asks before an item leaves the list.
type confirm struct {
	id    int64
	title string
}

func (c *confirm) view() string {
	b := []string{fg("today").Bold(true).Render("Drop this item?"), ""}
	for _, l := range wrap(c.title, 56) {
		b = append(b, bold.Render(l))
	}
	return box("today", append(b, "", dim.Render("It leaves the list without being done. u brings it back."), "",
		hints("y", "drop it", "n", "keep it")))
}

func box(tone string, lines []string) string {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(tones[tone]).Padding(1, 3).Width(72).
		Render(strings.Join(lines, "\n"))
}
