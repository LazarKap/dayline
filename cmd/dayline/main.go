// dayline: a daily focus list in the terminal. An agent fills it, you tick and correct it.
package main

import (
	"fmt"
	"os"

	"github.com/LazarKap/dayline/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dayline:", err)
		os.Exit(1)
	}
}
