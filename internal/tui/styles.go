// Package tui is the terminal interface: the day's list and the first-run setup.
package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	tones = map[string]lipgloss.Color{"today": "#ef4444", "goals": "#3b82f6", "promised": "#ec4899", "later": "#f59e0b",
		"fyi": "#6b7280", "corr": "#8b5cf6", "ok": "#10b981", "done": "#10b981"}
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
