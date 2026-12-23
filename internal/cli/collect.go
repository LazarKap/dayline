package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/LazarKap/dayline/internal/ai"
	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/source"
	"github.com/LazarKap/dayline/internal/store"
)

// collect fetches from the connected sources itself; with none connected, or with --agent, it hands the whole
// job to Claude Code as before.
func collect(args []string) error {
	agent := len(args) > 0 && args[0] == "--agent"
	if agent {
		args = args[1:]
	}
	if names := source.Connected(); !agent && len(names) > 0 && len(args) == 0 {
		return collectNative(names)
	}
	return collectAgent(args)
}

// since is the start of the previous working day: Monday's run also reads the weekend and Friday.
func since(now time.Time) time.Time {
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// collectNative: each source fetches raw messages, one model call turns them into items, the inbox gets them.
func collectNative(names []string) error {
	cfg, _ := config.Load()
	model := ai.Chat(cfg)
	if model == nil {
		return errors.New("sorting what the sources find needs an OpenRouter key (dayline setup); `dayline collect --agent` runs Claude Code instead")
	}
	st, err := store.Open(config.DBPath())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	start := time.Now()
	fmt.Println(start.Format("2006-01-02 15:04:05"), "collect: start")
	p := newProgress(os.Stdout, "reading "+strings.Join(names, ", "))
	var msgs []source.Message
	var me []string
	failed := 0
	for _, name := range names {
		src, _ := source.Find(name)
		got, err := src.Fetch(ctx, since(start), func(label, detail string) { p.step(step{Source: label, Detail: detail}) })
		if err != nil { // the other sources still count
			failed++
			p.step(step{Source: name, Detail: name + ": " + err.Error(), Failed: true})
		}
		msgs = append(msgs, got...)
		if c, _ := source.Load(name); c["user"] != "" {
			me = append(me, c["user"])
		}
	}
	added := 0
	if err == nil && failed == len(names) {
		err = errors.New("no source could be read")
	}
	if err == nil && len(msgs) > 0 {
		var goals []string
		if v, e := st.Day(store.Today()); e == nil {
			for _, g := range v.Goals {
				goals = append(goals, g.Name)
			}
		}
		p.step(step{Source: "dayline", Detail: fmt.Sprintf("sort %d message(s) with %s", len(msgs), cfg.Model)})
		var items []store.Item
		if items, err = ai.Classify(model, msgs, me, goals, store.Today()); err == nil {
			err = st.Collect(items, store.Today())
		}
		if added = len(items); err == nil {
			p.step(step{Source: "dayline", Detail: fmt.Sprintf("add %d item(s)", added)})
		}
	}
	p.close()
	fmt.Printf("%s collect: end %s · %s · %d message(s) read, %d item(s) sent\n", time.Now().Format("2006-01-02 15:04:05"),
		map[bool]string{true: "ok, open dayline to place what is new", false: "failed"}[err == nil],
		time.Since(start).Round(time.Second), len(msgs), added)
	return err
}

// collectAgent runs Claude Code headless with the person's collection prompt. collect.allow says what the run may use:
// the tools, one per line, and "folder PATH", the only folder it may read. Everything else is refused: nothing can
// ask for more, settings files are not loaded, and of the built-in tools only Bash and the file readers exist.
func collectAgent(args []string) error {
	dir := filepath.Dir(config.Path())
	promptFile := filepath.Join(dir, "collect.md")
	if len(args) > 0 {
		promptFile = args[0]
	}
	prompt, err := os.ReadFile(promptFile)
	if err != nil {
		return fmt.Errorf("no collection prompt (what to read and send to `dayline add`): %v", err)
	}
	list, err := os.ReadFile(filepath.Join(dir, "collect.allow"))
	if err != nil {
		return fmt.Errorf("no list of what the run may use (see deploy/collect.allow): %v", err)
	}
	var tools []string
	folder := ""
	for _, l := range strings.Split(string(list), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "folder ") {
			home, _ := os.UserHomeDir()
			folder = strings.Replace(strings.TrimSpace(l[7:]), "~", home, 1)
		} else if l != "" && !strings.HasPrefix(l, "#") {
			tools = append(tools, l)
		}
	}
	if folder == "" { // no folder named: it runs in an empty one and reads nothing
		if folder, err = os.MkdirTemp("", "dayline-collect"); err != nil {
			return err
		}
		defer os.Remove(folder)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "-p", string(prompt), "--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--restricted", "--tools", "Bash,Read,Glob,Grep", "--no-chrome", "--allowedTools", strings.Join(tools, ","),
		"--output-format", "stream-json", "--verbose")
	cmd.Dir, cmd.Stderr = folder, os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	start := time.Now()
	fmt.Println(start.Format("2006-01-02 15:04:05"), "collect: start")
	if err = cmd.Start(); err != nil {
		return err
	}
	final := showProgress(out, os.Stdout)
	err = cmd.Wait()
	if final.Detail != "" {
		fmt.Println(final.Detail)
	}
	if err == nil && (final.Failed || !final.Final) {
		err = fmt.Errorf("the run ended without a result")
	}
	fmt.Printf("%s collect: end %s · %s · $%.2f\n", time.Now().Format("2006-01-02 15:04:05"),
		map[bool]string{true: "ok, open dayline to place what is new", false: "failed"}[err == nil],
		time.Since(start).Round(time.Second), final.Cost)
	return err
}
