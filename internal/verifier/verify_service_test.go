package verifier

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

func TestService_Resolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		profiles    []orchestration.Profile
		workspaceFn func(dir string) // optional: creates files in workspace dir
		wantErr     bool
		wantSteps   []VerifyStep
	}{
		{
			name: "backend-go: commands from profile directly",
			profiles: []orchestration.Profile{
				{
					Name: "backend-go",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "go test ./... -count=1"},
					},
				},
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "go test ./... -count=1", Args: []string{"go", "test", "./...", "-count=1"}},
			},
		},
		{
			name: "backend-go: multiple verify commands",
			profiles: []orchestration.Profile{
				{
					Name: "backend-go",
					Verify: []orchestration.VerifyCommand{
						{Name: "vet", Command: "go vet ./..."},
						{Name: "test", Command: "go test ./... -count=1"},
					},
				},
			},
			wantSteps: []VerifyStep{
				{Name: "vet", Command: "go vet ./...", Args: []string{"go", "vet", "./..."}},
				{Name: "test", Command: "go test ./... -count=1", Args: []string{"go", "test", "./...", "-count=1"}},
			},
		},
		{
			name: "frontend with package.json scripts: auto-detected commands",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"lint":      "eslint src/",
						"typecheck": "tsc --noEmit",
						"test":      "vitest run",
						"build":     "vite build",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
				os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte{}, 0644)
			},
			wantSteps: []VerifyStep{
				{Name: "lint", Command: "npm run lint", Args: []string{"npm", "run", "lint"}},
				{Name: "typecheck", Command: "npm run typecheck", Args: []string{"npm", "run", "typecheck"}},
				{Name: "test", Command: "npm run test", Args: []string{"npm", "run", "test"}},
				{Name: "build", Command: "npm run build", Args: []string{"npm", "run", "build"}},
			},
		},
		{
			name: "frontend with pnpm lockfile: uses pnpm",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"test": "vitest run",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
				os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), []byte{}, 0644)
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "pnpm run test", Args: []string{"pnpm", "run", "test"}},
			},
		},
		{
			name: "frontend with yarn lockfile: uses yarn",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"test": "jest",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
				os.WriteFile(filepath.Join(dir, "yarn.lock"), []byte{}, 0644)
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "yarn run test", Args: []string{"yarn", "run", "test"}},
			},
		},
		{
			name: "frontend with bun lockfile: uses bun",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"test": "bun test",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
				os.WriteFile(filepath.Join(dir, "bun.lockb"), []byte{}, 0644)
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "bun run test", Args: []string{"bun", "run", "test"}},
			},
		},
		{
			name: "frontend without package.json: falls back to profile commands",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "npm test", Args: []string{"npm", "test"}},
			},
		},
		{
			name: "frontend with package.json but no matching scripts: falls back to profile commands",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"dev":     "vite",
						"preview": "vite preview",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "npm test", Args: []string{"npm", "test"}},
			},
		},
		{
			name: "frontend with only some whitelisted scripts: only those are included",
			profiles: []orchestration.Profile{
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			workspaceFn: func(dir string) {
				pkg := map[string]interface{}{
					"scripts": map[string]string{
						"dev":  "vite",
						"test": "vitest run",
						"lint": "eslint src/",
					},
				}
				writeJSON(t, filepath.Join(dir, "package.json"), pkg)
			},
			wantSteps: []VerifyStep{
				{Name: "lint", Command: "npm run lint", Args: []string{"npm", "run", "lint"}},
				{Name: "test", Command: "npm run test", Args: []string{"npm", "run", "test"}},
			},
		},
		{
			name: "multiple profiles (monorepo): Dir stays empty when not explicitly set",
			profiles: []orchestration.Profile{
				{
					Name: "backend-go",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "go test ./... -count=1"},
					},
				},
				{
					Name: "frontend",
					Verify: []orchestration.VerifyCommand{
						{Name: "test", Command: "npm test"},
					},
				},
			},
			wantSteps: []VerifyStep{
				{Name: "test", Command: "go test ./... -count=1", Args: []string{"go", "test", "./...", "-count=1"}, Dir: ""},
				{Name: "test", Command: "npm test", Args: []string{"npm", "test"}, Dir: ""},
			},
		},
		{
			name: "unknown profile with verify commands: uses declared commands",
			profiles: []orchestration.Profile{
				{
					Name: "custom-profile",
					Verify: []orchestration.VerifyCommand{
						{Name: "check", Command: "cargo check"},
					},
				},
			},
			wantSteps: []VerifyStep{
				{Name: "check", Command: "cargo check", Args: []string{"cargo", "check"}},
			},
		},
		{
			name: "unknown profile without verify commands: error",
			profiles: []orchestration.Profile{
				{
					Name: "unknown-profile",
				},
			},
			wantErr: true,
		},
		{
			name:     "no profiles: error",
			profiles: []orchestration.Profile{},
			wantErr:  true,
		},
		{
			name: "backend-go with no verify commands: empty result",
			profiles: []orchestration.Profile{
				{
					Name: "backend-go",
				},
			},
			wantSteps: []VerifyStep{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.workspaceFn != nil {
				tt.workspaceFn(dir)
			}
			svc := NewVerifyService()
			got, err := svc.Resolve(context.Background(), tt.profiles, nil, dir)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.wantSteps) {
				t.Fatalf("got %d steps, want %d: %+v", len(got), len(tt.wantSteps), got)
			}
			for i, want := range tt.wantSteps {
				got := got[i]
				if got.Name != want.Name {
					t.Errorf("step %d: name = %q, want %q", i, got.Name, want.Name)
				}
				if got.Command != want.Command {
					t.Errorf("step %d: command = %q, want %q", i, got.Command, want.Command)
				}
				if len(got.Args) != len(want.Args) {
					t.Errorf("step %d: args = %v, want %v", i, got.Args, want.Args)
				} else {
					for j := range got.Args {
						if got.Args[j] != want.Args[j] {
							t.Errorf("step %d arg %d: = %q, want %q", i, j, got.Args[j], want.Args[j])
						}
					}
				}
				if got.Dir != want.Dir {
					t.Errorf("step %d: dir = %q, want %q", i, got.Dir, want.Dir)
				}
			}
		})
	}
}

func Test_detectPackageManager(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		lockfile string
		want     string
	}{
		{"pnpm", "pnpm-lock.yaml", "pnpm"},
		{"npm", "package-lock.json", "npm"},
		{"yarn", "yarn.lock", "yarn"},
		{"bun .lockb", "bun.lockb", "bun"},
		{"bun .lock", "bun.lock", "bun"},
		{"none", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.lockfile != "" {
				os.WriteFile(filepath.Join(dir, tt.lockfile), []byte{}, 0644)
			}
			got := detectPackageManager(dir)
			if got != tt.want {
				t.Errorf("detectPackageManager() = %q, want %q", got, tt.want)
			}
		})
	}
}

func Test_readPackageJSONScripts(t *testing.T) {
	t.Parallel()

	t.Run("reads scripts from package.json", func(t *testing.T) {
		dir := t.TempDir()
		pkg := map[string]interface{}{
			"scripts": map[string]string{
				"test": "vitest run",
				"lint": "eslint src/",
			},
		}
		writeJSON(t, filepath.Join(dir, "package.json"), pkg)
		got := readPackageJSONScripts(dir)
		if len(got) != 2 {
			t.Fatalf("got %d scripts, want 2", len(got))
		}
		if got["test"] != "vitest run" {
			t.Errorf("test = %q, want %q", got["test"], "vitest run")
		}
		if got["lint"] != "eslint src/" {
			t.Errorf("lint = %q, want %q", got["lint"], "eslint src/")
		}
	})

	t.Run("returns nil when no package.json", func(t *testing.T) {
		dir := t.TempDir()
		got := readPackageJSONScripts(dir)
		if got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})

	t.Run("returns nil when invalid JSON", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "package.json"), []byte("{invalid"), 0644)
		got := readPackageJSONScripts(dir)
		if got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})
}

func writeJSON(t *testing.T, path string, v interface{}) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
}
