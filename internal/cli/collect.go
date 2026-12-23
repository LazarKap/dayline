package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/LazarKap/dayline/internal/config"
)

// collect runs Claude Code headless with the person's collection prompt. collect.allow says what the run may use:
// the tools, one per line, and "folder PATH", the only folder it may read. Everything else is refused: nothing can
// ask for more, settings files are not loaded, and of the built-in tools only Bash and the file readers exist.
func collect(args []string) error {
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
