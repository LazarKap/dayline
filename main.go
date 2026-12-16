// dayline: a daily focus list in the terminal. An agent fills it, you tick and correct it.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `dayline — a daily focus list in the terminal

  dayline [YYYY-MM-DD]          open the list (first run: a short setup)
  dayline setup                 run the setup again (API key, model)

For agents and scripts (JSON on stdin/stdout):
  dayline add                   stdin: [{source, kind, title, body?, who?, url?, ref?, goal?, day?, focus?}]
                                kind: ask | moved | fyi. Same (source, ref) updates, never duplicates.
  dayline day [YYYY-MM-DD]      the day as JSON: today, goals, later, fyi, corrections
  dayline done|drop|reopen|focus|unfocus ID...
  dayline correct ID TEXT       same as pressing c on an item
  dayline corrections [pending|unsynced]
  dayline apply ID              stdin: {"reply", "actions": [...], "facts": [...]}; applies a pending correction
  dayline synced ID...          mark corrections whose facts you saved in your own notes

Environment: DAYLINE_DB, OPENROUTER_API_KEY, DAYLINE_MODEL, XDG_CONFIG_HOME, XDG_DATA_HOME.`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dayline:", err)
		os.Exit(1)
	}
}

func ids(args []string) ([]int64, error) {
	var out []int64
	for _, a := range args {
		n, err := strconv.ParseInt(a, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("not an id: %q", a)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New("give at least one id")
	}
	return out, nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

var isDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "setup":
		_, _, err := runWizard()
		return err
	}
	cfg, found := loadConfig()
	if cmd == "" || isDay.MatchString(cmd) {
		if !found {
			if _, ok, err := runWizard(); err != nil || !ok {
				return err
			}
			cfg, _ = loadConfig()
		}
		st, err := Open(dbPath())
		if err != nil {
			return err
		}
		day := cmd
		if day == "" {
			day = today()
		}
		_, err = tea.NewProgram(newModel(st, cfg, day), tea.WithAltScreen()).Run()
		return err
	}
	st, err := Open(dbPath())
	if err != nil {
		return err
	}
	switch cmd {
	case "add":
		var list []Item
		if err := json.NewDecoder(os.Stdin).Decode(&list); err != nil {
			return fmt.Errorf("stdin is not a JSON array of items: %v", err)
		}
		if err := st.Add(list, today()); err != nil {
			return err
		}
		fmt.Printf("%d item(s) stored\n", len(list))
	case "day":
		day := today()
		if len(args) > 0 {
			day = args[0]
		}
		v, err := st.Day(day)
		if err != nil {
			return err
		}
		return printJSON(v)
	case "done", "drop", "reopen", "focus", "unfocus":
		list, err := ids(args)
		if err != nil {
			return err
		}
		var actions []Action
		for _, id := range list {
			actions = append(actions, Action{Op: cmd, ID: id})
		}
		done, err := st.Act(actions, today())
		if err != nil {
			return err
		}
		fmt.Println(strings.Join(done, "\n"))
	case "correct":
		if len(args) < 2 {
			return errors.New("usage: dayline correct ID TEXT")
		}
		list, err := ids(args[:1])
		if err != nil {
			return err
		}
		c, err := st.Correct(list[0], strings.Join(args[1:], " "), today(), openRouter(cfg))
		if err != nil {
			return err
		}
		return printJSON(c)
	case "corrections":
		filter := ""
		if len(args) > 0 {
			filter = args[0]
		}
		list, err := st.Corrections(filter, "")
		if err != nil {
			return err
		}
		return printJSON(list)
	case "apply":
		list, err := ids(args)
		if err != nil {
			return err
		}
		var r Reply
		if err := json.NewDecoder(os.Stdin).Decode(&r); err != nil {
			return fmt.Errorf("stdin is not {reply, actions, facts}: %v", err)
		}
		if err := st.Resolve(list[0], r, today()); err != nil {
			return err
		}
		fmt.Println("applied")
	case "synced":
		list, err := ids(args)
		if err != nil {
			return err
		}
		return st.Synced(list)
	default:
		return fmt.Errorf("unknown command %q (dayline help)", cmd)
	}
	return nil
}
