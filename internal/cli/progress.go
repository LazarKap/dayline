package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A step is one thing the collection run did, read from Claude Code's stream-json output.
type step struct {
	Source, Detail string // "Slack", "search: release date"
	Failed         bool   // a refused or failed tool call
	Final          bool   // the last line: Detail is the run's own summary
	Cost           float64
}

var camel = regexp.MustCompile(`([a-z])([A-Z])`)

var sourceColor = map[string]lipgloss.Color{"Slack": "#8b5cf6", "Confluence": "#3b82f6", "Jira": "#3b82f6",
	"Granola": "#ec4899", "GitHub": "#22d3ee", "Gmail": "#ef4444", "Google Calendar": "#14b8a6", "notes": "#f59e0b",
	"dayline": "#10b981"}

// parseStep turns one stream-json line into the steps worth showing; other lines give none.
func parseStep(line []byte) (out []step) {
	var ev struct {
		Type    string
		Result  string
		Cost    float64 `json:"total_cost_usd"`
		IsError bool    `json:"is_error"`
		Message struct{ Content json.RawMessage }
	}
	if json.Unmarshal(line, &ev) != nil {
		return nil
	}
	if ev.Type == "result" {
		return []step{{Detail: strings.TrimSpace(ev.Result), Final: true, Failed: ev.IsError, Cost: ev.Cost}}
	}
	var parts []struct {
		Type    string
		Name    string
		Input   map[string]any
		IsError bool `json:"is_error"`
		Content json.RawMessage
	}
	if json.Unmarshal(ev.Message.Content, &parts) != nil { // a plain string: nothing to show
		return nil
	}
	for _, p := range parts {
		switch {
		case p.Type == "tool_use":
			out = append(out, toolStep(p.Name, p.Input))
		case p.Type == "tool_result" && p.IsError:
			var text string
			if json.Unmarshal(p.Content, &text) != nil {
				text = string(p.Content)
			}
			text, _, _ = strings.Cut(oneLine(text), ". ")
			out = append(out, step{Source: "refused", Detail: text, Failed: true})
		}
	}
	return out
}

func toolStep(name string, in map[string]any) step {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := in[k]; ok && fmt.Sprint(v) != "" {
				return oneLine(strings.Trim(fmt.Sprint(v), "[]"))
			}
		}
		return ""
	}
	if name == "Bash" {
		cmd := str("command")
		if strings.HasPrefix(cmd, "dayline add") {
			return step{Source: "dayline", Detail: fmt.Sprintf("add %d item(s)", strings.Count(cmd, `"kind"`))}
		}
		if !strings.HasPrefix(cmd, "dayline ") {
			return step{Source: "shell", Detail: cmd}
		}
		return step{Source: "dayline", Detail: strings.TrimPrefix(cmd, "dayline ")}
	}
	if !strings.HasPrefix(name, "mcp__") {
		f := str("file_path", "pattern", "path")
		if strings.HasPrefix(f, "/") { // the last two parts say enough
			f = filepath.Join(filepath.Base(filepath.Dir(f)), filepath.Base(f))
		}
		return step{Source: "notes", Detail: strings.ToLower(name) + " " + f}
	}
	// mcp__<server>__<tool>: the server names the source
	src := strings.TrimPrefix(name[5:strings.LastIndex(name, "__")], "claude_ai_")
	src = strings.ReplaceAll(src, "_", " ")
	switch l := strings.ToLower(src); {
	case strings.Contains(name, "Jira"):
		src = "Jira"
	case strings.Contains(l, "atlassian"):
		src = "Confluence"
	case l == "github":
		src = "GitHub"
	}
	verb := name[strings.LastIndex(name, "__")+2:]
	verb = camel.ReplaceAllString(verb, "$1 $2") // getConfluencePage -> get Confluence Page
	verb = strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(verb), "slack_"), "_", " ")
	d := str("query", "keywords", "cql", "jql", "channel_id", "pageId", "meeting_ids", "meeting_id", "title")
	if d != "" {
		verb += ": " + d
	}
	return step{Source: src, Detail: verb}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// progress prints a run as it happens. On a terminal: coloured steps and a spinner with the time so far.
// Anywhere else (the 07:00 job's log file): one plain timestamped line per step.
type progress struct {
	w     *os.File
	tty   bool
	mu    sync.Mutex
	start time.Time
	n     int
	now   string
	stop  chan struct{}
}

func newProgress(w *os.File, now string) *progress {
	fi, _ := w.Stat()
	p := &progress{w: w, tty: fi != nil && fi.Mode()&os.ModeCharDevice != 0, start: time.Now(), now: now, stop: make(chan struct{})}
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#6b7280"))
	if p.tty {
		fmt.Fprintln(w, lipgloss.NewStyle().Bold(true).Render("dayline collect")+dim.Render("  read-only: nothing is posted or sent"))
		go func() {
			frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
			for i := 0; ; i++ {
				select {
				case <-p.stop:
					return
				case <-time.After(120 * time.Millisecond):
					p.mu.Lock()
					line := fmt.Sprintf("%c %s · %d step(s) · %s", frames[i%len(frames)],
						time.Since(p.start).Round(time.Second), p.n, p.now)
					fmt.Fprint(w, "\r\033[K"+dim.Render(ansi.Truncate(line, 100, "…")))
					p.mu.Unlock()
				}
			}
		}()
	}
	return p
}

func (p *progress) step(s step) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	p.now = s.Source + " " + s.Detail
	switch {
	case !p.tty:
		fmt.Fprintln(p.w, time.Now().Format("15:04:05"), s.Source, s.Detail)
	case s.Failed:
		fmt.Fprintln(p.w, "\r\033[K"+lipgloss.NewStyle().Foreground(lipgloss.Color("#ef4444")).Render("✗ "+ansi.Truncate(s.Detail, 100, "…")))
	default:
		c, ok := sourceColor[s.Source]
		if !ok {
			c = "#9ca3af"
		}
		dot := lipgloss.NewStyle().Bold(true).Foreground(c).Render(fmt.Sprintf("● %-10s", ansi.Truncate(s.Source, 10, "")))
		fmt.Fprintln(p.w, "\r\033[K"+dot+" "+ansi.Truncate(s.Detail, 86, "…"))
	}
}

func (p *progress) close() {
	close(p.stop)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tty {
		fmt.Fprint(p.w, "\r\033[K")
	}
}

// showProgress prints the agent run from its stream-json output and returns its last line.
func showProgress(r io.Reader, w *os.File) (final step) {
	p := newProgress(w, "starting, connecting to Slack, Confluence and Granola")
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20) // tool results can be large
	for sc.Scan() {
		for _, s := range parseStep(sc.Bytes()) {
			if s.Final {
				final = s
				continue
			}
			p.step(s)
		}
	}
	p.close()
	return final
}
