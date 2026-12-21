package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// tree writes a workspace fixture and returns its root.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return root
}

func TestInspectEmptyDirectoryIsGreenfield(t *testing.T) {
	root := t.TempDir()
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !inspection.Greenfield {
		t.Fatal("expected an empty directory to be greenfield")
	}
	if len(inspection.Signals) != 0 {
		t.Fatalf("expected no signals, got %v", inspection.Names())
	}
}

func TestInspectMissingDirectoryFails(t *testing.T) {
	if _, err := NewWorkspaceInspectorFS().Read(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected a missing directory to fail")
	}
}

func TestInspectGoProject(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod": `module example.com/app

go 1.27

require (
	go.etcd.io/bbolt v1.5.0
	github.com/golang-jwt/jwt/v5 v5.2.1
	github.com/spf13/cobra v1.10.1
)
`,
		"cmd/app/main.go":               "package main\n\nfunc main() {}\n",
		"internal/auth/session.go":      "package auth\n\nimport \"log/slog\"\n",
		"internal/auth/session_test.go": "package auth\n",
		"Dockerfile":                    "FROM scratch\n",
		".github/workflows/ci.yml":      "on: push\n",
		"k8s/deployment.yaml":           "kind: Deployment\n",
	})

	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if inspection.Greenfield {
		t.Fatal("expected a project with a manifest not to be greenfield")
	}

	want := []string{
		"auth.session",
		"deploy.container",
		"deploy.kubernetes",
		"entrypoint.cli",
		"observability.logging",
		"persistence.embedded",
		"test.ci",
		"test.unit",
	}
	for _, name := range want {
		if !inspection.Has(name) {
			t.Errorf("expected signal %q, got %v", name, inspection.Names())
		}
	}
}

func TestInspectGoLibraryHasNoMainPackage(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod":          "module example.com/lib\n\ngo 1.27\n",
		"lib/lib.go":      "package lib\n",
		"lib/lib_test.go": "package lib\n",
	})

	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !inspection.Has("entrypoint.library") {
		t.Fatalf("expected entrypoint.library, got %v", inspection.Names())
	}
	if inspection.Has("entrypoint.cli") {
		t.Fatal("a library without a main package is not a CLI")
	}
}

func TestInspectNodeProject(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json": `{
  "name": "web",
  "main": "dist/index.js",
  "dependencies": {
    "express": "^4.19.2",
    "next-auth": "^4.24.0",
    "react": "^18.3.1",
    "ioredis": "^5.4.1",
    "mongodb": "^6.7.0"
  },
  "devDependencies": {
    "playwright": "^1.45.0"
  }
}
`,
		"src/index.ts":       "export const x = 1\n",
		"src/index.test.ts":  "test\n",
		"docker-compose.yml": "services: {}\n",
	})

	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	for _, name := range []string{
		"auth.session",
		"deploy.compose",
		"entrypoint.frontend",
		"persistence.cache",
		"persistence.document",
		"test.e2e",
		"test.unit",
	} {
		if !inspection.Has(name) {
			t.Errorf("expected signal %q, got %v", name, inspection.Names())
		}
	}
}

func TestInspectDetectsEndToEndFramework(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json":         `{"name":"web","dependencies":{"react":"^18.0.0"}}`,
		"playwright.config.ts": "export default {};\n",
		"src/app.test.tsx":     "test\n",
	})
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !inspection.Has("test.e2e") {
		t.Fatalf("expected test.e2e, got %v", inspection.Names())
	}
}

func TestEverySignalCarriesEvidence(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod":     "module example.com/app\n\nrequire go.etcd.io/bbolt v1.5.0\n",
		"Dockerfile": "FROM scratch\n",
	})
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	for _, signal := range inspection.Signals {
		if signal.Evidence == "" {
			t.Fatalf("signal %q carries no evidence", signal.Name)
		}
	}
}

func TestInspectionIsDeterministic(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod":               "module example.com/app\n\nrequire (\n\tgo.etcd.io/bbolt v1.5.0\n\tgithub.com/spf13/cobra v1.10.1\n)\n",
		"cmd/app/main.go":      "package main\n",
		"internal/x/x_test.go": "package x\n",
		"internal/y/y.go":      "package y\n",
		"internal/z/z.go":      "package z\n",
	})
	inspector := NewWorkspaceInspectorFS()
	first, err := inspector.Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	second, err := inspector.Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(first.Signals) != len(second.Signals) {
		t.Fatalf("signal count changed between reads: %d then %d", len(first.Signals), len(second.Signals))
	}
	for i := range first.Signals {
		if first.Signals[i] != second.Signals[i] {
			t.Fatalf("signal %d changed between reads: %+v then %+v", i, first.Signals[i], second.Signals[i])
		}
	}
}

func TestDepMatches(t *testing.T) {
	cases := []struct {
		name  string
		dep   string
		token string
		want  bool
	}{
		{name: "exact", dep: "react", token: "react", want: true},
		{name: "path suffix", dep: "github.com/spf13/cobra", token: "cobra", want: true},
		{name: "path prefix", dep: "gorm.io/gorm", token: "gorm.io", want: true},
		{name: "path middle", dep: "github.com/redis/go-redis/v9", token: "redis", want: true},
		{name: "scoped npm", dep: "@nestjs/core", token: "@nestjs/core", want: true},
		{name: "next-auth is not next", dep: "next-auth", token: "next", want: false},
		{name: "socket.io is not io", dep: "socket.io", token: "io", want: false},
		{name: "unrelated", dep: "github.com/redis/go-redis", token: "click", want: false},
		{name: "bbolt", dep: "go.etcd.io/bbolt", token: "bbolt", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := depMatches(tc.dep, tc.token); got != tc.want {
				t.Fatalf("depMatches(%q, %q) = %v, want %v", tc.dep, tc.token, got, tc.want)
			}
		})
	}
}

func TestParseGoModDeps(t *testing.T) {
	deps := parseGoModDeps(`module example.com/app

go 1.27

require (
	go.etcd.io/bbolt v1.5.0
	github.com/spf13/cobra v1.10.1
)

require github.com/stretchr/testify v1.9.0
`)
	if len(deps) != 3 {
		t.Fatalf("got %d deps: %+v", len(deps), deps)
	}
	if deps[0].name != "go.etcd.io/bbolt" || deps[0].version != "v1.5.0" {
		t.Fatalf("deps[0] = %+v", deps[0])
	}
	if deps[2].name != "github.com/stretchr/testify" {
		t.Fatalf("deps[2] = %+v", deps[2])
	}
}

func TestParseGoModDepsSkipsIndirectDependencies(t *testing.T) {
	deps := parseGoModDeps(`module example.com/app

require (
	go.etcd.io/bbolt v1.5.0
	github.com/gorilla/websocket v1.5.3 // indirect
)
`)
	if len(deps) != 1 {
		t.Fatalf("got %d deps: %+v", len(deps), deps)
	}
	if deps[0].name != "go.etcd.io/bbolt" {
		t.Fatalf("deps[0] = %+v", deps[0])
	}
}

func TestIndirectDependencyIsNotEvidence(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod": "module example.com/app\n\nrequire (\n\tgithub.com/gorilla/websocket v1.5.3 // indirect\n)\n",
	})
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if inspection.Has("concurrency.realtime") {
		t.Fatal("an indirect dependency is not evidence of what the project does")
	}
}

func TestGoImportsIgnoresStringLiterals(t *testing.T) {
	content := `package app

import (
	"log/slog"
)

const tokenTable = "github.com/gorilla/websocket"
`
	imports := goImports(content)
	if len(imports) != 1 || imports[0] != "log/slog" {
		t.Fatalf("imports = %v", imports)
	}
}

func TestStringLiteralIsNotAnImport(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod":              "module example.com/app\n",
		"internal/x/table.go": "package x\n\nconst dep = \"log/slog\"\n",
	})
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if inspection.Has("observability.logging") {
		t.Fatal("a string literal that looks like an import path is not an import")
	}
}

func TestTestFileImportsAreNotEvidenceOfProduction(t *testing.T) {
	root := tree(t, map[string]string{
		"go.mod":               "module example.com/app\n",
		"internal/x/x_test.go": "package x\n\nimport \"log/slog\"\n",
	})
	inspection, err := NewWorkspaceInspectorFS().Read(context.Background(), root)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if inspection.Has("observability.logging") {
		t.Fatal("a test file that imports a logger says nothing about production")
	}
	if !inspection.Has("test.unit") {
		t.Fatal("the test file still counts as a test")
	}
}

func TestParseRequirements(t *testing.T) {
	deps := parseRequirements("# comment\nfastapi==0.111.0\nuvicorn[standard]>=0.30\n-r other.txt\nsqlalchemy\n")
	if len(deps) != 3 {
		t.Fatalf("got %d deps: %+v", len(deps), deps)
	}
	if deps[0] != "fastapi" || deps[1] != "uvicorn" || deps[2] != "sqlalchemy" {
		t.Fatalf("deps = %+v", deps)
	}
}
