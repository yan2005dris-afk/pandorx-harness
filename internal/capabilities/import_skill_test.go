package capabilities_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"os"
	"path/filepath"
	"testing"
)

type fetchSkill func(context.Context, string, string) ([]byte, error)

func (f fetchSkill) FetchSkill(ctx context.Context, repo, subpath string) ([]byte, error) {
	return f(ctx, repo, subpath)
}

type fetchSkillPackage func(context.Context, string, string) (capabilities.SkillPackage, error)

func (f fetchSkillPackage) FetchSkill(ctx context.Context, repo, subpath string) ([]byte, error) {
	packageContent, err := f.FetchSkillPackage(ctx, repo, subpath)
	return packageContent.Body, err
}

func (f fetchSkillPackage) FetchSkillPackage(ctx context.Context, repo, subpath string) (capabilities.SkillPackage, error) {
	return f(ctx, repo, subpath)
}

func TestImportSkillGitHubValidationAndRollback(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	service, _ := newSeedService(t)
	if err := service.RegisterSkill(ctx, capabilities.Skill{ID: "example", Version: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	called := 0
	fetcher := fetchSkill(func(_ context.Context, repo, subpath string) ([]byte, error) {
		called++
		if repo != "owner/repo" || subpath != "skills/example" {
			t.Fatalf("unexpected source %s/%s", repo, subpath)
		}
		return []byte("---\nname: example\ndescription: fixture\n---\n"), nil
	})
	if _, err := service.ImportSkill(ctx, "github:owner/repo/../escape", home, fetcher); err == nil || called != 0 {
		t.Fatal("path traversal should fail before downloading")
	}
	if _, err := service.ImportSkill(ctx, "github:owner/repo/skills/example", home, fetcher); err == nil || called != 1 {
		t.Fatal("duplicate catalog ID should fail after downloading")
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "example")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed registration left a directory: %v", err)
	}
}

func TestImportSkillCopiesStandardResourceDirectories(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	service, _ := newSeedService(t)
	source := filepath.Join(t.TempDir(), "sample")
	if err := os.MkdirAll(filepath.Join(source, "scripts", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"SKILL.md":              "---\nname: sample\ndescription: fixture\n---\n",
		"scripts/nested/run.sh": "#!/bin/sh\necho ok\n",
		"references/guide.md":   "reference\n",
		"assets/diagram.txt":    "asset\n",
		"unrelated/ignored.txt": "ignored\n",
	} {
		path := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	imported, err := service.ImportSkill(ctx, source, home, nil)
	if err != nil {
		t.Fatalf("ImportSkill: %v", err)
	}
	for name, want := range map[string]string{
		"scripts/nested/run.sh": "#!/bin/sh\necho ok\n",
		"references/guide.md":   "reference\n",
		"assets/diagram.txt":    "asset\n",
	} {
		got, err := os.ReadFile(filepath.Join(filepath.Dir(imported.Path), filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("resource %s = %q, err=%v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(imported.Path), "unrelated")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unrecognized resource directory was imported: %v", err)
	}
}

func TestImportSkillGitHubPackagePreservesResourcesAndRejectsTraversal(t *testing.T) {
	ctx := t.Context()
	for _, tt := range []struct {
		name      string
		resources map[string]capabilities.SkillResource
		wantError bool
	}{
		{name: "valid", resources: map[string]capabilities.SkillResource{"scripts/nested/run.sh": {Content: []byte("run"), Mode: 0o755}}},
		{name: "traversal", resources: map[string]capabilities.SkillResource{"assets/../../outside": {Content: []byte("bad")}}, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			service, _ := newSeedService(t)
			fetcher := fetchSkillPackage(func(_ context.Context, repo, subpath string) (capabilities.SkillPackage, error) {
				if repo != "owner/repo" || subpath != "skills/remote" {
					t.Fatalf("unexpected fetch target %s/%s", repo, subpath)
				}
				return capabilities.SkillPackage{Body: []byte("---\nname: remote\ndescription: fixture\n---\n"), Resources: tt.resources}, nil
			})
			imported, err := service.ImportSkill(ctx, "github:owner/repo/skills/remote", home, fetcher)
			if tt.wantError {
				if err == nil {
					t.Fatal("ImportSkill accepted a traversal resource")
				}
				if _, statErr := os.Stat(filepath.Join(home, ".agents", "skills", "remote")); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("invalid package left a partial skill: %v", statErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ImportSkill: %v", err)
			}
			resourcePath := filepath.Join(filepath.Dir(imported.Path), "scripts", "nested", "run.sh")
			content, err := os.ReadFile(resourcePath)
			if err != nil || string(content) != "run" {
				t.Fatalf("GitHub resource = %q, err=%v", content, err)
			}
			info, err := os.Stat(resourcePath)
			if err != nil || info.Mode().Perm() != 0o755 {
				t.Fatalf("GitHub resource mode = %v, err=%v; want 0755", info, err)
			}
		})
	}
}

func TestImportSkillRejectsUnsafeAndOversizedResources(t *testing.T) {
	ctx := t.Context()
	tests := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{
			name: "symlink",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(root, "references"), 0o755); err != nil {
					t.Fatal(err)
				}
				outside := filepath.Join(t.TempDir(), "outside.md")
				if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(root, "references", "outside.md")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "oversized file",
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "scripts", "large.bin"), make([]byte, (1<<20)+1), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "oversized package",
			setup: func(t *testing.T, root string) {
				t.Helper()
				for _, name := range []string{"scripts/a.bin", "scripts/b.bin", "references/c.bin", "assets/d.bin"} {
					path := filepath.Join(root, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, make([]byte, 1<<20), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home, root := t.TempDir(), t.TempDir()
			service, _ := newSeedService(t)
			if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: safe\ndescription: fixture\n---\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			tt.setup(t, root)
			if _, err := service.ImportSkill(ctx, root, home, nil); err == nil {
				t.Fatal("ImportSkill accepted an unsafe or oversized resource")
			}
			if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "safe")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed import left a partial skill: %v", err)
			}
		})
	}
}
