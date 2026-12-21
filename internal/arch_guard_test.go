// Package internal_test holds repository-wide architecture guards.
//
// The guards read the import graph with `go list` and fail when a package
// breaks one of the layering rules of ADR 0051 (which amends ADR 0027). Only
// production imports are checked: test files are allowed to reach adapters
// and fakes, because that is how the adapters and the composition root are
// exercised.
package internal_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const modulePath = "github.com/yan2005dris-afk/pandorx"

// listedPackage is the subset of `go list -json` the guards need.
type listedPackage struct {
	ImportPath string
	Imports    []string
}

// repositoryRoot finds the module root by walking up from the test working
// directory until go.mod is found, so it remains valid under -trimpath.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// listPackages asks the Go tool for every package of the module with its
// direct imports.
func listPackages(t *testing.T) []listedPackage {
	t.Helper()
	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = repositoryRoot(t)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go list ./...: %v\n%s", err, stderr.String())
	}
	decoder := json.NewDecoder(&stdout)
	var packages []listedPackage
	for decoder.More() {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		packages = append(packages, pkg)
	}
	return packages
}

// internalPath returns the module-relative path of an internal package.
func internalPath(importPath string) (string, bool) {
	if !strings.HasPrefix(importPath, modulePath+"/") {
		return "", false
	}
	return strings.TrimPrefix(importPath, modulePath+"/"), true
}

// hasSegment reports whether path has segment as a whole path element, so
// "cliexec" is not "cli" and "application" is not "app".
func hasSegment(path, segment string) bool {
	for _, part := range strings.Split(path, "/") {
		if part == segment {
			return true
		}
	}
	return false
}

// violation is one forbidden importer -> imported pair.
type violation struct {
	importer string
	imported string
}

func (v violation) String() string { return v.importer + " -> " + v.imported }

// archRule is one layering rule: which packages it applies to, which imports
// it forbids, and the pre-existing violations it tolerates while their work
// unit is pending. A tolerated violation must still be present: the guard
// fails when a baseline entry becomes stale, so the list can only shrink.
type archRule struct {
	name     string
	applies  func(path string) bool
	forbids  func(importer, imported string) bool
	baseline map[string]string
}

// knownAppAdapterLeaks are app -> adapters imports that predate the refactor
// and are out of WU0's scope. They disappear when internal/pdd collapses into
// one package (WU7 of issue #285). Do not add entries here.
var knownAppAdapterLeaks = map[string]string{}

// archRules encode the layering of ADR 0051 on the tree as it exists during
// the incremental migration. The target-layout rules (surfaces) already hold
// and stay in force as packages are renamed.
var archRules = []archRule{
	{
		// The domain is the pure core: it may only depend on other domain
		// packages or the state leaf, never on app or adapters.
		name:    "domain only imports domain",
		applies: func(path string) bool { return hasSegment(path, "domain") },
		forbids: func(_, imported string) bool {
			// internal/config is the consolidated governance context: it only
			// depends on the state and sqlite leaves, so domains that are not
			// migrated yet may import it. internal/pdd is the collapsed PDD
			// context: orchestration/domain still consumes its value objects
			// until the orchestration packages migrate. internal/jobs is the
			// collapsed jobs context: the project domain's work log still
			// carries its WorkSpec until the memory context migrates.
			return !hasSegment(imported, "domain") && imported != "internal/state" && imported != "internal/config" && imported != "internal/pdd" && imported != "internal/jobs"
		},
	},
	{
		// An application layer talks to the outside through ports: the
		// composition root wires the adapters, never the app itself.
		name:    "app does not import adapters",
		applies: func(path string) bool { return hasSegment(path, "app") },
		forbids: func(_, imported string) bool {
			return hasSegment(imported, "adapters")
		},
		baseline: knownAppAdapterLeaks,
	},
	{
		// Shared packages are leaves: they never point back at a context,
		// which would invert the dependency (shared/platform/pbt did). The
		// state leaf is allowed because it carries no context dependency.
		name:    "shared only imports shared",
		applies: func(path string) bool { return strings.HasPrefix(path, "internal/shared/") },
		forbids: func(_, imported string) bool {
			return !strings.HasPrefix(imported, "internal/shared/") && imported != "internal/state"
		},
	},
	{
		// State is the pure leaf of the tree: it carries cross-context value
		// objects, so it never imports another internal package.
		name:    "state is a leaf package",
		applies: func(path string) bool { return path == "internal/state" },
		forbids: func(_, _ string) bool { return true },
	},
	{
		// SQLite is the shared storage leaf: it holds the connection,
		// migrations and PRAGMAs, so it never imports a business package
		// or a surface. It is infrastructure, not a context.
		name:    "sqlite is a leaf package",
		applies: func(path string) bool { return path == "internal/sqlite" },
		forbids: func(_, _ string) bool { return true },
	},
	{
		// Provider adapters sit at the model boundary: they implement the
		// contracts and never reach into the terminal surfaces, the IPC
		// protocol or the runner that consumes them (ADR 0051, WU11). The
		// runner's lineage core is the exception: it holds the shared value
		// objects (lenses, sessions, findings) the provider contracts speak,
		// and it imports no runner code itself.
		name: "provider does not import cli, tui, ipc or runner",
		applies: func(path string) bool {
			return path == "internal/provider" || strings.HasPrefix(path, "internal/provider/")
		},
		forbids: func(_, imported string) bool {
			if imported == "internal/runner/lineage" {
				return false
			}
			return hasSegment(imported, "cli") || hasSegment(imported, "tui") || hasSegment(imported, "ipc") || hasSegment(imported, "runner")
		},
	},
	{
		// The lineage core of the runner is the pure domain: it carries the
		// value objects shared by provider, jobs, memory, chat, config hooks,
		// capabilities and PDD, so it may only depend on those leaves and
		// never on the runner package that consumes it (ADR 0051, WU12).
		name:    "runner lineage only imports config, capabilities, pdd and state",
		applies: func(path string) bool { return path == "internal/runner/lineage" },
		forbids: func(_, imported string) bool {
			return imported != "internal/config" && imported != "internal/capabilities" && imported != "internal/pdd" && imported != "internal/state"
		},
	},
	{
		// Target layout: business packages do not know the terminal
		// surfaces. Only cmd/ (the composition root) and the cli/tui
		// packages themselves may import them.
		name: "business packages do not import cli or tui",
		applies: func(path string) bool {
			return !strings.HasPrefix(path, "cmd/") && !hasSegment(path, "cli") && !hasSegment(path, "tui")
		},
		forbids: func(_, imported string) bool {
			return hasSegment(imported, "cli") || hasSegment(imported, "tui")
		},
	},
}

func TestArchitectureImportRules(t *testing.T) {
	packages := listPackages(t)
	for _, rule := range archRules {
		t.Run(rule.name, func(t *testing.T) {
			seen := map[string]bool{}
			for _, pkg := range packages {
				importer, ok := internalPath(pkg.ImportPath)
				if !ok || !rule.applies(importer) {
					continue
				}
				for _, raw := range pkg.Imports {
					imported, ok := internalPath(raw)
					if !ok || !rule.forbids(importer, imported) {
						continue
					}
					v := violation{importer: importer, imported: imported}
					key := v.String()
					if reason, known := rule.baseline[key]; known {
						seen[key] = true
						t.Logf("known violation, allowed until %s: %s", reason, key)
						continue
					}
					t.Errorf("forbidden import: %s", key)
				}
			}
			var stale []string
			for key, reason := range rule.baseline {
				if !seen[key] {
					stale = append(stale, key+" ("+reason+")")
				}
			}
			sort.Strings(stale)
			for _, entry := range stale {
				t.Errorf("stale baseline entry, remove it: %s", entry)
			}
		})
	}
}
