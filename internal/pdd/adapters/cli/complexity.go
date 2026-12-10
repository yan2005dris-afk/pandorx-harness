package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/verifier/astcomplexity"
)

func newComplexityCmd() *cobra.Command {
	var (
		maxCyclomatic int
		maxCognitive  int
		maxLOC        int
		maxNesting    int
		jsonOutput    bool
	)

	defTh := astcomplexity.DefaultThresholds()

	cmd := &cobra.Command{
		Use:   "complexity [paths...]",
		Short: "Perform deterministic AST complexity analysis on Go files",
		Long: `Analyze Go source files for McCabe cyclomatic complexity, cognitive complexity,
lines of code (LOC), and maximum block nesting without external LLM calls.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			targets := args
			if len(targets) == 0 {
				targets = []string{"."}
			}

			th := astcomplexity.Thresholds{
				CyclomaticWarn:  defTh.CyclomaticWarn,
				CyclomaticBlock: maxCyclomatic,
				CognitiveWarn:   defTh.CognitiveWarn,
				CognitiveBlock:  maxCognitive,
				LOCWarn:         defTh.LOCWarn,
				LOCBlock:        maxLOC,
				NestingWarn:     defTh.NestingWarn,
				NestingBlock:    maxNesting,
			}

			var goFiles []string
			for _, target := range targets {
				info, err := os.Stat(target)
				if err != nil {
					return fmt.Errorf("stat %s: %w", target, err)
				}

				if !info.IsDir() {
					if strings.HasSuffix(target, ".go") && !strings.HasSuffix(target, "_test.go") {
						goFiles = append(goFiles, target)
					}
					continue
				}

				err = filepath.Walk(target, func(path string, fi os.FileInfo, err error) error {
					if err != nil {
						return err
					}
					if fi.IsDir() {
						if fi.Name() == "vendor" || fi.Name() == ".git" || fi.Name() == "node_modules" {
							return filepath.SkipDir
						}
						return nil
					}
					if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
						goFiles = append(goFiles, path)
					}
					return nil
				})
				if err != nil {
					return fmt.Errorf("walk directory %s: %w", target, err)
				}
			}

			var allFindings []orchestration.Finding
			blockingCount := 0

			for _, file := range goFiles {
				metrics, err := astcomplexity.AnalyzeFile(file)
				if err != nil {
					continue
				}

				for _, m := range metrics {
					findings := astcomplexity.Evaluate(m, th)
					for _, f := range findings {
						allFindings = append(allFindings, f)
						if f.Severity == orchestration.SeverityMajor || f.Severity == orchestration.SeverityCritical {
							blockingCount++
						}
					}
				}
			}

			if jsonOutput {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(allFindings)
			}

			if len(allFindings) == 0 {
				fmt.Printf("Complexity gate: clean (%d files analyzed, 0 violations)\n", len(goFiles))
				return nil
			}

			fmt.Printf("Complexity gate: %d violations found across %d files (%d blocking):\n\n",
				len(allFindings), len(goFiles), blockingCount)

			for _, f := range allFindings {
				icon := "[WARN]"
				if f.Severity == orchestration.SeverityMajor || f.Severity == orchestration.SeverityCritical {
					icon = "[FAIL]"
				}
				fmt.Printf("  %s %s - %s\n", icon, f.Location, f.Claim)
			}

			if blockingCount > 0 {
				return fmt.Errorf("%d blocking complexity violation(s) found", blockingCount)
			}

			return nil
		},
	}

	cmd.Flags().IntVar(&maxCyclomatic, "max-cyclomatic", defTh.CyclomaticBlock, "maximum cyclomatic complexity before blocking")
	cmd.Flags().IntVar(&maxCognitive, "max-cognitive", defTh.CognitiveBlock, "maximum cognitive complexity before blocking")
	cmd.Flags().IntVar(&maxLOC, "max-loc", defTh.LOCBlock, "maximum LOC per function before blocking")
	cmd.Flags().IntVar(&maxNesting, "max-nesting", defTh.NestingBlock, "maximum block nesting depth before blocking")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output findings in JSON format")

	return cmd
}
