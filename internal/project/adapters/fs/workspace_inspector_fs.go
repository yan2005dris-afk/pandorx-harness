package fs

import (
	"context"
	"fmt"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
)

// The bounds of the workspace walk. The inspection must stay fast on a large
// repository and must never follow a dependency directory into a second
// copy of the world.
const (
	defaultMaxDepth = 4
	defaultMaxFiles = 2000
)

// skippedDirs are never walked into: they hold dependencies or build output,
// not project sources.
var skippedDirs = map[string]bool{
	".git":         true,
	".pandorx":     true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"out":          true,
	"target":       true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	".next":        true,
	".idea":        true,
	".vscode":      true,
}

// WorkspaceInspectorFS reads a workspace and reports the facts found in it.
//
// It is a reader and nothing more: it does not decide what the project is,
// and it never proposes an answer. The facts it reports carry the file they
// came from, so the conclusion drawn from them can be checked.
type WorkspaceInspectorFS struct {
	maxDepth int
	maxFiles int
}

// NewWorkspaceInspectorFS wires the inspector with the default bounds.
func NewWorkspaceInspectorFS() *WorkspaceInspectorFS {
	return &WorkspaceInspectorFS{maxDepth: defaultMaxDepth, maxFiles: defaultMaxFiles}
}

// Read inspects dir and returns the facts found in it.
func (w *WorkspaceInspectorFS) Read(ctx context.Context, dir string) (*project.Inspection, error) {
	if dir == "" {
		return nil, fmt.Errorf("workspace inspector: directory is required")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("workspace inspector: stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace inspector: %s is not a directory", dir)
	}

	collector := newCollector(dir, w.maxDepth, w.maxFiles)
	if err := collector.collect(ctx); err != nil {
		return nil, err
	}
	collector.finalize()

	inspection := &project.Inspection{
		Schema:       project.SchemaInspection,
		Root:         dir,
		Greenfield:   !collector.foundManifest,
		Signals:      collector.signals(),
		Dependencies: collector.rawDeps,
		ReadAt:       time.Now().UTC(),
	}
	if err := inspection.Validate(); err != nil {
		return nil, fmt.Errorf("workspace inspector: %w", err)
	}
	return inspection, nil
}

// collector gathers the facts of a workspace during a single bounded walk.
type collector struct {
	root     string
	maxDepth int
	maxFiles int

	foundManifest bool
	goMod         bool
	packageJSON   bool

	// detected maps a signal name to the evidence that proves it. The
	// first evidence wins: it is the one that is closest to the root of
	// the workspace, which is the easiest one to check.
	detected map[string]string

	// rawDeps collects every dependency name extracted from manifests,
	// regardless of whether it matches a depRule token. These are the
	// unfiltered names that reach the Dependencies field of Inspection.
	rawDeps []string

	unitTests int
	e2eTests  int
	goMain    int
	goFiles   int
	notebooks bool
}

func newCollector(root string, maxDepth, maxFiles int) *collector {
	return &collector{
		root:     root,
		maxDepth: maxDepth,
		maxFiles: maxFiles,
		detected: map[string]string{},
		rawDeps:  []string{},
	}
}

// signal records a fact, keeping the first evidence seen.
func (c *collector) signal(name, evidence string) {
	if name == "" || evidence == "" {
		return
	}
	if _, ok := c.detected[name]; ok {
		return
	}
	c.detected[name] = evidence
}

// signals returns the detected facts ordered by name, so two reads of the
// same workspace produce the same report.
func (c *collector) signals() []project.Signal {
	names := make([]string, 0, len(c.detected))
	for name := range c.detected {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]project.Signal, 0, len(names))
	for _, name := range names {
		out = append(out, project.Signal{Name: name, Evidence: c.detected[name]})
	}
	return out
}

// collect walks the workspace once and gathers every fact.
func (c *collector) collect(ctx context.Context) error {
	rootEntries, err := os.ReadDir(c.root)
	if err != nil {
		return fmt.Errorf("workspace inspector: read %s: %w", c.root, err)
	}
	for _, entry := range rootEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			continue
		}
		if err := c.readRootFile(entry.Name()); err != nil {
			return err
		}
	}
	return c.walk(ctx, c.root, 0)
}

// readRootFile inspects a file at the root of the workspace.
func (c *collector) readRootFile(name string) error {
	path := filepath.Join(c.root, name)
	switch {
	case name == "go.mod":
		c.foundManifest = true
		c.goMod = true
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, dep := range parseGoModDeps(string(content)) {
			c.addDependency(name, dep.name, dep.version)
		}
	case name == "package.json":
		c.foundManifest = true
		c.packageJSON = true
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		deps, hasBin, hasMain, _ := parsePackageJSON(content)
		for _, dep := range deps {
			c.addDependency(name, dep, "")
		}
		if hasMain && !hasBin {
			if _, isCLI := c.detected["entrypoint.cli"]; !isCLI {
				c.signal("entrypoint.library", "package.json: declares \"main\" and no \"bin\"")
			}
		}
	case name == "Cargo.toml":
		c.foundManifest = true
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, dep := range parseCargoDeps(string(content)) {
			c.addDependency(name, dep, "")
		}
	case name == "requirements.txt":
		c.foundManifest = true
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, dep := range parseRequirements(string(content)) {
			c.addDependency(name, dep, "")
		}
	case name == "pom.xml", name == "pyproject.toml", name == "build.gradle", name == "build.gradle.kts", name == "Gemfile", name == "composer.json":
		c.foundManifest = true
	case name == "Dockerfile", name == "Containerfile":
		c.signal("deploy.container", name+": container image definition")
	case name == "docker-compose.yml", name == "docker-compose.yaml", name == "compose.yml", name == "compose.yaml":
		c.signal("deploy.compose", name+": container orchestration definition")
	case name == "vercel.json", name == "netlify.toml", name == "serverless.yml", name == "serverless.yaml", name == "wrangler.toml", name == "firebase.json":
		c.signal("deploy.serverless", name+": serverless platform definition")
	case name == "Chart.yaml", name == "kustomization.yaml":
		c.signal("deploy.kubernetes", name+": kubernetes definition")
	case name == ".gitlab-ci.yml":
		c.signal("test.ci", name+": CI pipeline definition")
	case name == "Jenkinsfile":
		c.signal("test.ci", name+": CI pipeline definition")
	case name == "azure-pipelines.yml", name == ".circleci/config.yml":
		c.signal("test.ci", name+": CI pipeline definition")
	}
	return nil
}

// addDependency matches a dependency against the vocabulary and records the
// signals it proves. It also records the raw dependency name for the
// Dependencies field of Inspection, regardless of signal matching.
func (c *collector) addDependency(file, dep, version string) {
	evidence := file + ": " + dep
	if version != "" {
		evidence = file + ": " + dep + " " + version
	}
	for _, rule := range depRules {
		if !depMatches(dep, rule.token) {
			continue
		}
		c.signal(rule.signal, evidence)
	}
	// Always record the raw dependency name, even if it doesn't match
	// a depRule token. This ensures technologies not matching the
	// vocabulary still reach Context7 sync via the Dependencies field.
	c.rawDeps = append(c.rawDeps, strings.TrimSpace(dep))
}

// walk visits the workspace tree, bounded in depth and in file count.
func (c *collector) walk(ctx context.Context, dir string, depth int) error {
	if depth > c.maxDepth {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		// A directory that cannot be read is not a fact about the
		// project, so it is skipped instead of failing the inspection.
		return nil
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.maxFiles <= 0 {
			return nil
		}
		name := entry.Name()
		path := filepath.Join(dir, name)
		rel, err := filepath.Rel(c.root, path)
		if err != nil {
			rel = path
		}
		if entry.IsDir() {
			if skippedDirs[name] {
				continue
			}
			if err := c.readDirSignal(name, rel); err != nil {
				return err
			}
			if err := c.walk(ctx, path, depth+1); err != nil {
				return err
			}
			continue
		}
		c.maxFiles--
		c.readFileSignal(name, rel, path)
	}
	return nil
}

// readDirSignal records the facts a directory name proves.
func (c *collector) readDirSignal(name, rel string) error {
	switch name {
	case "k8s", "kubernetes", "helm":
		c.signal("deploy.kubernetes", rel+"/: kubernetes manifest directory")
	case "migrations", "migrate":
		c.signal("maturity.production", rel+"/: database migrations directory")
	case "notebooks":
		c.signal("entrypoint.data", rel+"/: notebooks directory")
	case "e2e", "cypress", "playwright":
		c.e2eTests++
		c.signal("test.e2e", rel+"/: end to end test directory")
	}
	return nil
}

// readFileSignal records the facts a file proves.
func (c *collector) readFileSignal(name, rel, path string) {
	lower := strings.ToLower(name)

	switch {
	case strings.HasSuffix(lower, "_test.go"),
		strings.HasSuffix(lower, ".test.js"), strings.HasSuffix(lower, ".test.ts"), strings.HasSuffix(lower, ".test.tsx"),
		strings.HasSuffix(lower, ".spec.js"), strings.HasSuffix(lower, ".spec.ts"), strings.HasSuffix(lower, ".spec.tsx"),
		strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py"),
		strings.HasSuffix(lower, "_test.py"):
		c.unitTests++
	case strings.HasSuffix(lower, ".ipynb"):
		c.notebooks = true
	case strings.HasPrefix(lower, "playwright.config."), strings.HasPrefix(lower, "cypress.config."):
		c.e2eTests++
	}

	if strings.Contains(filepath.ToSlash(rel), ".github/workflows/") {
		c.signal("test.ci", rel+": CI pipeline definition")
	}

	if strings.HasSuffix(lower, ".go") {
		c.goFiles++
		// The import scan reads production code only. A test file that
		// imports a logging library says nothing about how the system
		// behaves in production, which is what the stages ask about.
		if !strings.HasSuffix(lower, "_test.go") {
			content, err := os.ReadFile(path)
			if err == nil {
				c.readGoFile(string(content), rel)
			}
		}
	}
}

// readGoFile records the facts a Go source file proves.
func (c *collector) readGoFile(content, rel string) {
	if strings.Contains(content, "package main") {
		c.goMain++
	}
	for _, path := range goImports(content) {
		switch {
		case path == "log/slog" || path == "log":
			c.signal("observability.logging", rel+": imports "+path)
		case strings.HasPrefix(path, "go.opentelemetry.io/otel"):
			c.signal("observability.otel", rel+": imports "+path)
		case strings.Contains(path, "sentry-go"):
			c.signal("observability.tracking", rel+": imports "+path)
		case path == "net/http":
			c.signal("entrypoint.backend", rel+": imports net/http")
		case strings.Contains(path, "websocket"):
			c.signal("concurrency.realtime", rel+": imports "+path)
		}
	}
}

// finalize records the facts that depend on the whole walk.
func (c *collector) finalize() {
	if c.unitTests > 0 {
		c.signal("test.unit", fmt.Sprintf("%d unit test file(s) found in the workspace", c.unitTests))
	} else if c.foundManifest {
		c.signal("test.none", "no unit test file found in the workspace")
	}
	if c.e2eTests > 0 {
		c.signal("test.e2e", fmt.Sprintf("%d end to end test location(s) found in the workspace", c.e2eTests))
	}
	if c.goMod && c.goMain == 0 {
		c.signal("entrypoint.library", "go.mod: no Go file declares package main")
	}
	if c.notebooks {
		c.signal("entrypoint.data", "notebook files found in the workspace")
	}
}

// The workspace inspector is the reader the inspect use case depends on.
var _ inspect.WorkspaceReader = (*WorkspaceInspectorFS)(nil)
