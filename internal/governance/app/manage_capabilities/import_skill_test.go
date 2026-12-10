package manage_capabilities_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type fetchSkill func(context.Context, string, string) ([]byte, error)

func (f fetchSkill) FetchSkill(ctx context.Context, repo, subpath string) ([]byte, error) {
	return f(ctx, repo, subpath)
}

func TestImportSkillGitHubValidationAndRollback(t *testing.T) {
	ctx, home := t.Context(), t.TempDir()
	service, _ := newSeedService(t)
	if err := service.RegisterSkill(ctx, governance.Skill{ID: "example", Version: "1.0.0"}); err != nil {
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
