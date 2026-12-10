package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// deprecatedAlias marks cmd as a hidden alias kept for one release: it still
// runs, it is gone from the help, and it tells a person at a terminal what
// replaces it. cobra's Deprecated writes to OutOrStderr, which is stdout once a
// caller sets its own output, and that would corrupt JSON read by agents.
func deprecatedAlias(cmd *cobra.Command, replacement string) {
	cmd.Hidden = true
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations["deprecated-alias-of"] = replacement
	previous := cmd.PreRunE
	cmd.PreRunE = func(c *cobra.Command, args []string) error {
		noticeDeprecated(c.CommandPath(), replacement)
		if previous != nil {
			return previous(c, args)
		}
		return nil
	}
}

// noticeDeprecated writes the replacement hint only when stderr is a terminal.
func noticeDeprecated(old, replacement string) {
	if info, err := os.Stderr.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return
	}
	_, _ = fmt.Fprintf(os.Stderr, "aviso: `%s` está obsoleto; usa `%s` (se retirará en la próxima versión)\n", old, replacement)
}
