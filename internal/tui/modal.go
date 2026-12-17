package tui

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/LazarKap/dayline/internal/store"
)

// places are where an item can sit; the tone colours the choice.
var places = []struct{ name, tone, hint string }{
	{"Today", "today", "in focus today"},
	{"Promised", "promised", "owed to someone, not now"},
	{"Later", "later", "an open ask, folded away"},
	{"Goal", "goals", "something that moved on a goal"},
	{"FYI", "fyi", "worth knowing, nothing owed"},
}

const (
	fTitle = iota
	fBody
	fWhere
	fGoal
	fWho
	fDue
	nFields
)

var labels = [nFields]string{"Title", "Description", "Where it sits", "Goal", "Owed to", "Due"}

// form is the "new item" and "edit item" dialog. Which fields it has depends on where the item sits.
type form struct {
	id           int64 // 0: a new item
	in           [nFields]textinput.Model
	where, field int
	promised     bool   // the edited item is a promise, kept when it moves into Today
	goal         string // the edited ask's goal tag, kept as it is
	today, err   string
}

func newForm(goals []string, today string, it *store.Item) *form {
	f := &form{today: today}
	for i, placeholder := range [nFields]string{"What needs doing", "Optional: detail, a link, who asked", "", "Goal name",
		"Optional: who you owe it to", "Optional: 2026-03-14, fri, tomorrow, +3"} {
		f.in[i] = textinput.New()
		f.in[i].Prompt, f.in[i].Placeholder, f.in[i].CharLimit, f.in[i].Width = "", placeholder, 500, 54
	}
	if len(goals) > 0 {
		f.in[fGoal].Placeholder = "e.g. " + strings.Join(goals, ", ")
	}
	if it != nil {
		f.id, f.promised = it.ID, it.Promised
		for i, v := range [nFields]string{it.Title, it.Body, "", "", it.Who, it.Due} {
			f.in[i].SetValue(v)
		}
		place := map[bool]string{true: "Promised", false: "Later"}[it.Promised]
		switch {
		case it.Kind == "moved":
			place = "Goal"
			f.in[fGoal].SetValue(it.Goal)
		case it.Kind == "fyi":
			place = "FYI"
		case it.FocusDay == today:
			place = "Today"
		}
		if it.Kind == "ask" {
			f.goal = it.Goal
		}
		for i, p := range places {
			if p.name == place {
				f.where = i
			}
		}
	}
	f.focus()
	return f
}

// fields are the ones this place has, in order.
func (f *form) fields() []int {
	switch places[f.where].name {
	case "Goal":
		return []int{fTitle, fBody, fWhere, fGoal}
	case "FYI":
		return []int{fTitle, fBody, fWhere}
	}
	return []int{fTitle, fBody, fWhere, fWho, fDue}
}

func (f *form) focus() {
	for i := range f.in {
		f.in[i].Blur()
	}
	if f.field != fWhere {
		f.in[f.field].Focus()
		f.in[f.field].CursorEnd()
	}
}

// parseDue reads a date the way a person types it: 2026-03-14, today, tomorrow, +3, or a weekday (the next one).
func parseDue(s, today string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	t, _ := time.Parse("2006-01-02", today)
	if _, err := time.Parse("2006-01-02", s); s == "" || err == nil {
		return s, nil
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(s, "+")); err == nil && strings.HasPrefix(s, "+") {
		return t.AddDate(0, 0, n).Format("2006-01-02"), nil
	}
	for i := 0; i <= 7; i++ {
		d := t.AddDate(0, 0, i)
		day := strings.ToLower(d.Weekday().String())
		if (i == 0 && s == "today") || (i == 1 && s == "tomorrow") || (i > 0 && len(s) >= 3 && strings.HasPrefix(day, s)) {
			return d.Format("2006-01-02"), nil
		}
	}
	return "", errors.New("A date like 2026-03-14, fri, tomorrow or +3. Empty for none.")
}

// item is what the form holds; ok is false, with f.err set, when something is missing or wrong.
func (f *form) item() (it store.Item, ok bool) {
	val := func(i int) string { return strings.TrimSpace(f.in[i].Value()) }
	fail := func(field int, msg string) (store.Item, bool) {
		f.err, f.field = msg, field
		f.focus()
		return it, false
	}
	it = store.Item{ID: f.id, Source: "me", Kind: "ask", Title: val(fTitle), Body: val(fBody)}
	if it.Title == "" {
		return fail(fTitle, "A title is needed.")
	}
	switch place := places[f.where].name; place {
	case "Goal":
		if it.Kind, it.Goal = "moved", val(fGoal); it.Goal == "" {
			return fail(fGoal, "Name the goal it sits under.")
		}
	case "FYI":
		it.Kind = "fyi"
	default:
		due, err := parseDue(val(fDue), f.today)
		if err != nil {
			return fail(fDue, err.Error())
		}
		it.Goal, it.Who, it.Due, it.Focus = f.goal, val(fWho), due, place == "Today"
		it.Promised = place == "Promised" || (place == "Today" && f.promised)
	}
	return it, true
}

// update handles one key; done is true when the dialog should close, and it is non-nil when there is something to save.
func (f *form) update(msg tea.KeyMsg) (it *store.Item, done bool) {
	f.err = ""
	fields := f.fields()
	move := func(by int) {
		at := 0
		for i, id := range fields {
			if id == f.field {
				at = i
			}
		}
		f.field = fields[(at+by+len(fields))%len(fields)]
		f.focus()
	}
	switch k := msg.String(); {
	case k == "esc" || k == "ctrl+c":
		return nil, true
	case k == "ctrl+s" || (k == "enter" && f.field == fields[len(fields)-1]):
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
	case f.field != fWhere:
		f.in[f.field], _ = f.in[f.field].Update(msg)
	}
	return nil, false
}

func (f *form) view() string {
	var choice []string
	for i, p := range places {
		if i == f.where {
			choice = append(choice, badge(p.tone, p.name))
		} else {
			choice = append(choice, dim.Render(" "+p.name+" "))
		}
	}
	b := []string{bold.Render(map[bool]string{true: "New item", false: "Edit item"}[f.id == 0])}
	for _, id := range f.fields() {
		label := dim.Render("  " + labels[id])
		if f.field == id {
			label = fg("later").Bold(true).Render("› " + labels[id])
		}
		value := "  " + f.in[id].View()
		if id == fWhere {
			value = "  " + strings.Join(choice, " ")
			b = append(b, "", label, value, "  "+dim.Render(places[f.where].hint))
			continue
		}
		b = append(b, "", label, value)
	}
	b = append(b, "", fg("today").Render(f.err),
		hints("tab", "next", "←/→", "where", "enter", "next, then save", "ctrl+s", "save now", "esc", "cancel"))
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
