package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/LazarKap/dayline/internal/source"
)

// connect signs in to one source and stores what collect needs; disconnect forgets it.
func connect(cmd string, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: dayline %s %s", cmd, source.Names())
	}
	src, ok := source.Find(args[0])
	if !ok {
		return fmt.Errorf("no source %q: %s", args[0], source.Names())
	}
	if cmd == "disconnect" {
		if err := source.Remove(src.Name); err != nil {
			return err
		}
		fmt.Println(src.Name + ": disconnected. What dayline stored is gone; the token itself is revoked where you made it.")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	in := bufio.NewReader(os.Stdin)
	ask := func(label string, secret bool) (string, error) {
		fmt.Print(label + ": ")
		if fd := os.Stdin.Fd(); secret && term.IsTerminal(fd) { // typed or pasted: keep it off the screen
			b, err := term.ReadPassword(fd)
			fmt.Println()
			return strings.TrimSpace(string(b)), err
		}
		line, err := in.ReadString('\n')
		if line = strings.TrimSpace(line); line == "" && err != nil {
			return "", errors.New("no answer")
		}
		return line, nil
	}
	return src.Connect(ctx, ask, os.Stdout)
}

// sources prints what is connected. Only names: account, site, how it signs in. Never a token.
func sources() {
	for _, s := range source.All {
		c, ok := source.Load(s.Name)
		if !ok {
			fmt.Printf("%-10s not connected\n", s.Name)
			continue
		}
		var detail []string
		for _, k := range []string{"site", "team", "user", "auth"} {
			if c[k] != "" {
				detail = append(detail, c[k])
			}
		}
		fmt.Printf("%-10s connected  %s\n", s.Name, strings.Join(detail, " · "))
	}
}
