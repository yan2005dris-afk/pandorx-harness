// Command pandorx is the multi-provider agent orchestrator CLI.
//
// The command tree and every subcommand live in
// github.com/yan2005dris-afk/pandorx/internal/cli; this package is only the
// composition root that builds the binary.
package main

import (
	"fmt"
	"os"

	"github.com/yan2005dris-afk/pandorx/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
