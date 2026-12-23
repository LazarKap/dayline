// Package cli is the command line: the list for people, JSON commands for agents.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/LazarKap/dayline/internal/ai"
	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/store"
	"github.com/LazarKap/dayline/internal/tui"
)

const usage = `dayline — a daily focus list in the terminal

  dayline [YYYY-MM-DD]          open the list (first run: a short setup)
  dayline setup                 run the setup again (API key, model)

For agents and scripts (JSON on stdin/stdout):
  dayline add [JSON]            stdin, or one argument: [{source, kind, title, body?, who?, url?, ref?, goal?, day?, focus?, promised?, due?}]
                                kind: ask | moved | fyi. Same (source, ref) updates, never duplicates.
                                promised: owed to someone. due: YYYY-MM-DD, moves it into Today on that day.
                                A new ask or fyi waits in the inbox until it is triaged.
  dayline inbox                 the untriaged items, as text
  dayline triage ID focus|later|promised|fyi|drop|done
                                same as the keys on the Inbox screen
  dayline export [--out PATH]   the live list as markdown: today, due, promised, in progress, carry forward, done

Collecting:
  dayline connect github|atlassian|slack|granola
                                sign in to a source; the token goes to the Keychain (macOS) or a file only you can read
  dayline disconnect SOURCE     forget it
  dayline sources               what is connected
  dayline collect               read the connected sources, sort what they found with one model call, fill the inbox
  dayline collect --agent [FILE]
                                run Claude Code headless with the prompt in the config folder's collect.md (or FILE),
                                allowed only the folder and tools listed in collect.allow; see deploy/.
                                With no source connected, plain "dayline collect" does this.

  dayline day [YYYY-MM-DD]      the day as JSON: today, goals, promised, later, fyi, done, corrections
  dayline done|drop|reopen|focus|unfocus ID...
  dayline correct ID TEXT       same as pressing c on an item
  dayline corrections [pending|unsynced]
  dayline apply ID              stdin: {"reply", "actions": [...], "facts": [...]}; applies a pending correction
  dayline synced ID...          mark corrections whose facts you saved in your own notes

Environment: DAYLINE_DB, OPENROUTER_API_KEY, DAYLINE_MODEL, DAYLINE_AI_URL, DAYLINE_SECRETS=file, GITHUB_TOKEN,
XDG_CONFIG_HOME, XDG_DATA_HOME.`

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

// Run executes one command line; no arguments opens the list.
func Run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "setup":
		_, _, err := tui.RunWizard()
		return err
	case "collect":
		return collect(args)
	case "connect", "disconnect":
		return connect(cmd, args)
	case "sources":
		sources()
		return nil
	}
	cfg, found := config.Load()
	if cmd == "" || isDay.MatchString(cmd) {
		if !found {
			if _, ok, err := tui.RunWizard(); err != nil || !ok {
				return err
			}
			cfg, _ = config.Load()
		}
		st, err := store.Open(config.DBPath())
		if err != nil {
			return err
		}
		day := cmd
		if day == "" {
			day = store.Today()
		}
		return tui.Run(st, cfg, day)
	}
	st, err := store.Open(config.DBPath())
	if err != nil {
		return err
	}
	switch cmd {
	case "add":
		var list []store.Item
		var in io.Reader = os.Stdin
		if len(args) > 0 { // the array as one argument, for callers that cannot pipe
			in = strings.NewReader(args[0])
		}
		if err := json.NewDecoder(in).Decode(&list); err != nil {
			return fmt.Errorf("stdin is not a JSON array of items: %v", err)
		}
		if err := st.Collect(list, store.Today()); err != nil {
			return err
		}
		fmt.Printf("%d item(s) stored\n", len(list))
	case "day":
		day := store.Today()
		if len(args) > 0 {
			day = args[0]
		}
		v, err := st.Day(day)
		if err != nil {
			return err
		}
		return printJSON(v)
	case "inbox":
		v, err := st.Day(store.Today())
		if err != nil {
			return err
		}
		for _, it := range v.Inbox {
			if it.Who != "" {
				it.Title = it.Who + ": " + it.Title
			}
			if it.Due != "" {
				it.Source += ", due " + it.Due
			}
			fmt.Printf("#%d  %s  %s  (%s)\n", it.ID, it.Kind, it.Title, it.Source)
		}
		if len(v.Inbox) == 0 {
			fmt.Println("inbox is empty")
		}
	case "triage":
		if len(args) != 2 {
			return errors.New("usage: dayline triage ID focus|later|promised|fyi|drop|done")
		}
		list, err := ids(args[:1])
		if err != nil {
			return err
		}
		if err := st.Triage(list[0], args[1], store.Today()); err != nil {
			return err
		}
		fmt.Printf("#%d: %s\n", list[0], args[1])
	case "export":
		v, err := st.Day(store.Today())
		if err != nil {
			return err
		}
		if len(args) == 2 && args[0] == "--out" {
			return os.WriteFile(args[1], []byte(export(v)), 0o644)
		} else if len(args) > 0 {
			return errors.New("usage: dayline export [--out PATH]")
		}
		fmt.Print(export(v))
	case "done", "drop", "reopen", "focus", "unfocus":
		list, err := ids(args)
		if err != nil {
			return err
		}
		var actions []store.Action
		for _, id := range list {
			actions = append(actions, store.Action{Op: cmd, ID: id})
		}
		done, err := st.Act(actions, store.Today())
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
		c, err := st.Correct(list[0], strings.Join(args[1:], " "), store.Today(), ai.OpenRouter(cfg))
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
		var r store.Reply
		if err := json.NewDecoder(os.Stdin).Decode(&r); err != nil {
			return fmt.Errorf("stdin is not {reply, actions, facts}: %v", err)
		}
		if err := st.Resolve(list[0], r, store.Today()); err != nil {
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
