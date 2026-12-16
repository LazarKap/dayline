package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/LazarKap/dayline/internal/config"
)

// wizard is the first-run setup: welcome, optional OpenRouter key, model, done.
type wizard struct {
	step     int
	key, mdl textinput.Model
	cfg      config.Config
	saved    bool
	err      error
	w, h     int
}

func newWizard() wizard {
	key := textinput.New()
	key.Placeholder = "sk-or-…   (Enter to skip)"
	key.EchoMode = textinput.EchoPassword
	key.Width = 50
	mdl := textinput.New()
	mdl.SetValue(config.DefaultModel)
	mdl.Width = 50
	return wizard{key: key, mdl: mdl}
}

func (w wizard) Init() tea.Cmd { return nil }

func (w wizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		w.w, w.h = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return w, tea.Quit
		case "enter":
			switch w.step {
			case 0:
				w.step = 1
				return w, w.key.Focus()
			case 1:
				w.cfg.APIKey = strings.TrimSpace(w.key.Value())
				if w.cfg.APIKey != "" {
					w.step = 2
					return w, w.mdl.Focus()
				}
				fallthrough
			case 2:
				if w.cfg.Model = strings.TrimSpace(w.mdl.Value()); w.cfg.Model == "" {
					w.cfg.Model = config.DefaultModel
				}
				w.err = config.Save(w.cfg)
				w.saved, w.step = w.err == nil, 3
			default:
				return w, tea.Quit
			}
			return w, nil
		}
		var cmd tea.Cmd
		if w.step == 1 {
			w.key, cmd = w.key.Update(msg)
		} else if w.step == 2 {
			w.mdl, cmd = w.mdl.Update(msg)
		}
		return w, cmd
	}
	return w, nil
}

func (w wizard) View() string {
	h := func(t, s string) string { return fg(t).Bold(true).Render(s) }
	logo := bold.Render("day") + h("later", "line")
	var b []string
	switch w.step {
	case 0:
		b = []string{logo + soft.Render("  ·  a daily focus list"), "",
			"Work arrives in ten places. dayline keeps one short screen:", "",
			h("today", "▌ Today       ") + "  at most five things you owe today",
			h("goals", "▌ Goals       ") + "  one line per goal, when something moved",
			h("later", "▌ Later       ") + "  everything else, folded away",
			h("corr", "▌ Corrections ") + "  say what is wrong; the list gets fixed", "",
			"Your agent (Claude Code, Cursor, anything that runs a command)",
			"fills it with " + bold.Render("dayline add") + ". You only read, tick and correct.", "",
			dim.Render("Two questions, then you are in.   enter continue · esc quit")}
	case 1:
		b = []string{logo + soft.Render("  ·  setup 1 of 2"), "", h("corr", "OpenRouter API key") + dim.Render("  (optional)"), "",
			"With a key, a correction you type is applied at once by a model",
			"and answered on screen. " + h("later", "Item titles and details are then sent"),
			h("later", "to OpenRouter and the model you pick."), "",
			"Without a key nothing leaves this machine: corrections wait",
			"until your agent applies them.", "", w.key.View(), "",
			dim.Render("Stored in " + tilde(config.Path()) + ", readable only by you."),
			dim.Render("enter continue · esc quit")}
	case 2:
		b = []string{logo + soft.Render("  ·  setup 2 of 2"), "", h("corr", "Model"), "",
			"Any OpenRouter model id. A small fast one is enough.", "", w.mdl.View(), "",
			dim.Render("enter continue · esc quit")}
	default:
		ai := "AI off: corrections wait for your agent."
		if w.cfg.APIKey != "" {
			ai = "AI on: " + w.cfg.Model
		}
		b = []string{logo + "  " + h("ok", "ready"), "", ai, "",
			soft.Render("config  ") + tilde(config.Path()), soft.Render("data    ") + tilde(config.DBPath()), "",
			"Fill it from your agent:",
			dim.Render(`  echo '[{"source":"slack","kind":"ask",`), dim.Render(`    "title":"Reply to Sam","focus":true}]' | dayline add`), "",
			"Change these answers any time with " + bold.Render("dayline setup") + ".", "",
			dim.Render("enter open dayline")}
		if w.err != nil {
			b = []string{h("today", "Could not save the config: "+w.err.Error()), "", dim.Render("enter quit")}
		}
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(tones["later"]).Padding(1, 3).Width(72).
		Render(strings.Join(b, "\n"))
	if w.w == 0 {
		return box
	}
	return lipgloss.Place(w.w, w.h, lipgloss.Center, lipgloss.Center, box)
}

func tilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home) {
		return "~" + path[len(home):]
	}
	return path
}

// RunWizard returns the saved config; ok is false when the person quit before finishing.
func RunWizard() (config.Config, bool, error) {
	out, err := tea.NewProgram(newWizard(), tea.WithAltScreen()).Run()
	if err != nil {
		return config.Config{}, false, err
	}
	w := out.(wizard)
	return w.cfg, w.saved, w.err
}
