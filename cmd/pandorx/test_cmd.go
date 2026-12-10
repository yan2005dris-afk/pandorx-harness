package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	embedadapters "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/embed"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/profiles"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/verify"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// TestResult represents the structured output of `pandorx test properties --json`.
type TestResult struct {
	Status     string   `json:"status"`
	Iterations int      `json:"iterations"`
	Seed       int64    `json:"seed"`
	Packages   []string `json:"packages,omitempty"`
	Output     string   `json:"output,omitempty"`
}

func newTestCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Run test suites in pandorx",
	}

	cmd.AddCommand(newTestPropertiesCmd())
	return cmd
}

func newTestPropertiesCmd() *cobra.Command {
	var iterations int
	var seed int64
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "properties [path]",
		Short: "Run property-based testing harness",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			workspaceDir, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get working directory: %w", err)
			}

			profilesList, err := resolveProfilesForWorkspace(workspaceDir)
			if err != nil {
				return fmt.Errorf("failed to resolve profiles: %w", err)
			}

			verifySvc := verify.NewService()
			steps, err := verifySvc.Resolve(context.Background(), profilesList, nil, workspaceDir)
			if err != nil {
				return fmt.Errorf("failed to resolve verification steps: %w", err)
			}

			if len(steps) == 0 {
				return runPropertyTests(cmd, args, iterations, int(seed), jsonOutput)
			}

			// If the resolved steps are "go test" commands, use the property-based
			// test harness (with rapid flags) to preserve the existing behavior for
			// backend-go profiles. Non-Go profiles (e.g., frontend with npm test)
			// run their verify commands directly.
			allGoTest := true
			for _, step := range steps {
				cmdName := strings.Fields(step.Command)
				if len(cmdName) == 0 || cmdName[0] != "go" {
					allGoTest = false
					break
				}
			}
			if allGoTest {
				return runPropertyTests(cmd, args, iterations, int(seed), jsonOutput)
			}

			var allOutput strings.Builder
			var firstErr error

			for _, step := range steps {
				stepCmd, stepArgs := splitCommand(step.Command)
				runDir := workspaceDir
				if step.Dir != "" {
					runDir = filepath.Join(workspaceDir, step.Dir)
				}

				execCmd := exec.CommandContext(cmd.Context(), stepCmd, stepArgs...)
				execCmd.Dir = runDir

				if !jsonOutput {
					execCmd.Stdout = cmd.OutOrStdout()
					execCmd.Stderr = cmd.ErrOrStderr()
					fmt.Fprintf(cmd.ErrOrStderr(), "Running %s in %s...\n", step.Name, step.Dir)
					if err := execCmd.Run(); err != nil {
						if firstErr == nil {
							firstErr = fmt.Errorf("verification step %q failed: %w", step.Name, err)
						}
						continue
					}
				} else {
					out, runErr := execCmd.CombinedOutput()
					allOutput.WriteString(string(out))
					if runErr != nil {
						if firstErr == nil {
							firstErr = fmt.Errorf("verification step %q failed: %w", step.Name, runErr)
						}
					}
				}
			}

			if jsonOutput {
				res := TestResult{
					Status: "PASS",
					Output: strings.TrimSpace(allOutput.String()),
				}
				if firstErr != nil {
					res.Status = "FAIL"
				}
				if res.Output == "" {
					res.Output = "All verification steps passed"
				}
				j, jErr := json.MarshalIndent(res, "", "  ")
				if jErr != nil {
					return fmt.Errorf("failed to marshal test result: %w", jErr)
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(j))
			}

			if firstErr != nil {
				return firstErr
			}
			return nil
		},
	}

	cmd.Flags().IntVar(&iterations, "iterations", 100, "Number of runs per property (default 100)")
	cmd.Flags().Int64Var(&seed, "seed", 0, "Explicit seed for deterministic reproduction of shrinking results")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Output test results and shrunk counterexamples as structured JSON")

	return cmd
}

// resolveRapidPackages inspects the target pattern via `go list` and returns only
// packages whose tests import `pgregory.net/rapid`, preventing `go test` from
// failing with "flag provided but not defined: -rapid.checks" on non-PBT packages.
func resolveRapidPackages(pattern string) ([]string, error) {
	listCmd := exec.Command(
		"go", "list",
		"-f", "{{.ImportPath}}|{{join .TestImports \",\"}}|{{join .XTestImports \",\"}}",
		pattern,
	)
	out, err := listCmd.Output()
	if err != nil {
		return nil, err
	}

	var pkgs []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 3)
		if len(parts) < 3 {
			continue
		}
		importPath := strings.TrimSpace(parts[0])
		imports := parts[1] + "," + parts[2]
		if strings.Contains(imports, "pgregory.net/rapid") {
			pkgs = append(pkgs, importPath)
		}
	}
	return pkgs, nil
}

// resolveProfilesForWorkspace detects the active profiles for the given
// workspace directory using the embedded catalog and the profiles service.
// It falls back to the default profile (backend-go) when detection fails.
func resolveProfilesForWorkspace(workspaceDir string) ([]orchestration.Profile, error) {
	catalog := embedadapters.NewProfileCatalogEmbed()
	svc := profiles.NewService(catalog)

	inspection := inspectWorkspace(workspaceDir)
	req := profiles.FromInspection(inspection, nil)

	profileList, err := svc.Select(context.Background(), req)
	if err != nil {
		return nil, fmt.Errorf("profile selection: %w", err)
	}
	return profileList, nil
}

// inspectWorkspace returns a minimal Inspection from the workspace directory
// so the profiles service can match detect rules.
func inspectWorkspace(dir string) *project.Inspection {
	insp := &project.Inspection{
		Schema: project.SchemaInspection,
		Root:   dir,
	}
	signals, deps := readWorkspaceSignals(dir)
	insp.Signals = signals
	insp.Dependencies = deps
	return insp
}

// readWorkspaceSignals reads go.mod and package.json to derive inspection
// signals and dependency names for profile matching.
func readWorkspaceSignals(dir string) ([]project.Signal, []string) {
	var signals []project.Signal
	var deps []string

	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		signals = append(signals, project.Signal{
			Name:     "language.go",
			Evidence: "go.mod exists",
		})
		// Read module dependencies from go.mod.
		if content, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			for _, line := range strings.Split(string(content), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") {
					parts := strings.Fields(line)
					if len(parts) >= 1 {
						deps = append(deps, parts[0])
					}
				}
			}
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		signals = append(signals, project.Signal{
			Name:     "language.javascript",
			Evidence: "package.json exists",
		})
	}

	return signals, deps
}

// splitCommand splits a command string into the program and its arguments.
// The first token is the program; the rest are arguments.
func splitCommand(command string) (string, []string) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], fields[1:]
}

// runPropertyTests runs the legacy property-based test harness (go test with
// rapid flags). It is the fallback when no verification steps are resolved.
func runPropertyTests(cmd *cobra.Command, args []string, iterations, seed int, jsonOutput bool) error {
	path := "./..."
	if len(args) > 0 {
		path = args[0]
	}

	if iterations <= 0 {
		iterations = 100
	}
	if seed == 0 {
		seed = int(time.Now().UnixNano())
	}

	pkgs, err := resolveRapidPackages(path)
	if err != nil {
		return fmt.Errorf("failed to resolve packages for %s: %w", path, err)
	}
	if len(pkgs) == 0 {
		pkgs = []string{path}
	}

	testArgs := []string{"test"}
	testArgs = append(testArgs, pkgs...)
	testArgs = append(testArgs,
		fmt.Sprintf("-rapid.checks=%d", iterations),
		fmt.Sprintf("-rapid.seed=%d", seed),
	)

	execCmd := exec.Command("go", testArgs...)

	if !jsonOutput {
		execCmd.Stdout = cmd.OutOrStdout()
		execCmd.Stderr = cmd.ErrOrStderr()
		if err := execCmd.Run(); err != nil {
			return fmt.Errorf("property tests failed (seed=%d): %w", seed, err)
		}
		return nil
	}

	out, runErr := execCmd.CombinedOutput()
	res := TestResult{
		Status:     "PASS",
		Iterations: iterations,
		Seed:       int64(seed),
		Packages:   pkgs,
	}

	if runErr != nil {
		res.Status = "FAIL"
		res.Output = strings.TrimSpace(string(out))
	} else {
		res.Output = strings.TrimSpace(string(out))
		if res.Output == "" {
			res.Output = "All properties passed"
		}
	}

	j, jErr := json.MarshalIndent(res, "", "  ")
	if jErr != nil {
		return fmt.Errorf("failed to marshal test result: %w", jErr)
	}
	fmt.Fprintln(cmd.OutOrStdout(), string(j))

	if runErr != nil {
		return fmt.Errorf("property tests failed (seed=%d)", seed)
	}
	return nil
}
