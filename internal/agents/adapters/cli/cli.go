package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// Lister is the interface consumed by agent listing operations.
type Lister interface {
	Descriptors() []agents.Descriptor
}

// Detector is the interface consumed by agent detection operations.
type Detector interface {
	DetectInstalledAgents(ctx context.Context, ids []agents.AgentID) ([]agents.Detection, error)
}

// NewAgentCmd builds the "pandorx agent" command family.
func NewAgentCmd(lister Lister, detector Detector) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Inspect the external coding agents installed on this machine",
		Long: "Report which supported external coding agents are installed, where each one\n" +
			"keeps its configuration, and whether pandorx already manages it.\n\n" +
			"This command is read-only. It never writes to an agent configuration file.",
	}
	cmd.AddCommand(newAgentListCmd(lister))
	cmd.AddCommand(newAgentDetectCmd(detector))
	return cmd
}

func newAgentListCmd(lister Lister) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the supported external agents and the configuration locations they own",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			for _, d := range lister.Descriptors() {
				fmt.Fprintf(out, "%s — %s\n", d.ID, d.DisplayName)
				fmt.Fprintf(out, "  binaries: %s\n", strings.Join(d.Binaries, ", "))
				// The root and the variable that moves it: a location
				// list without them names the default place, and a
				// machine that keeps its configuration somewhere else
				// would not find it there.
				if d.Root.Default != "" {
					root := d.Root.Default
					if d.Root.EnvVar != "" {
						root += " (relocated by " + d.Root.EnvVar + ")"
					}
					fmt.Fprintf(out, "  root: %s\n", root)
				}
				for _, loc := range d.Locations {
					access := "read only"
					if loc.Writable {
						access = "writable"
					}
					fmt.Fprintf(out, "    %-46s %-10s %-11s %s\n", loc.Path, loc.Kind, access, loc.Purpose)
				}
				fmt.Fprintln(out)
			}
			return nil
		},
	}
}

func newAgentDetectCmd(detector Detector) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "detect [agent...]",
		Short: "Report the detection result for the selected agents",
		Long: "Report whether each selected agent is installed, which version it reports,\n" +
			"and which of its configuration locations exist on this machine.\n\n" +
			"With no agent id, every supported agent is reported.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ids := make([]agents.AgentID, 0, len(args))
			for _, a := range args {
				ids = append(ids, agents.AgentID(strings.ToLower(strings.TrimSpace(a))))
			}

			detections, err := detector.DetectInstalledAgents(cmd.Context(), ids)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if asJSON {
				payload, err := json.MarshalIndent(detections, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(payload))
				return nil
			}

			for _, d := range detections {
				fmt.Fprintf(out, "%s — %s\n", d.ID, d.DisplayName)
				fmt.Fprintf(out, "  status:     %s\n", d.Status)
				if d.ExecutablePath != "" {
					fmt.Fprintf(out, "  executable: %s\n", sanitizeAgentText(d.ExecutablePath))
				}
				if d.Version != "" {
					fmt.Fprintf(out, "  version:    %s\n", sanitizeAgentText(d.Version))
				}
				if d.VersionError != "" {
					fmt.Fprintf(out, "  version:    unavailable (%s)\n", sanitizeAgentText(d.VersionError))
				}
				switch {
				case d.ManifestError != "":
					fmt.Fprintf(out, "  managed:    unknown (%s)\n", sanitizeAgentText(d.ManifestError))
				case d.Managed == nil:
					fmt.Fprintln(out, "  managed:    unknown")
				case *d.Managed:
					fmt.Fprintf(out, "  managed:    yes — %s\n", d.ManagedNote)
				default:
					fmt.Fprintln(out, "  managed:    no")
				}
				if len(d.Locations) > 0 {
					fmt.Fprintln(out, "  locations:")
					for _, loc := range d.Locations {
						mark := " "
						switch {
						case loc.ProbeError != "":
							mark = "?"
						case loc.Exists:
							mark = "x"
						}
						access := "read only"
						if loc.Writable {
							access = "writable"
						}
						fmt.Fprintf(out, "    [%s] %s  (%s, %s) %s\n", mark, loc.Path, loc.Kind, access, loc.Purpose)
						if loc.ProbeError != "" {
							fmt.Fprintf(out, "        could not be inspected: %s\n", sanitizeAgentText(loc.ProbeError))
						}
					}
				}
				fmt.Fprintln(out)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the report as JSON")
	return cmd
}

// sanitizeAgentText removes control characters from text produced by an
// external agent binary, so an agent cannot alter the terminal, spoof a
// report line or drive a terminal-emulator feature with its own output.
func sanitizeAgentText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f:
			// dropped: control characters, including ANSI escape sequences
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
