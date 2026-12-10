package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type stubSeedProvider struct {
	failOn map[string]error
}

func (p *stubSeedProvider) ResolveAndFetch(_ context.Context, techName string) (*project.TechDoc, error) {
	if err, ok := p.failOn[techName]; ok {
		return nil, err
	}
	return &project.TechDoc{
		LibraryID:  "/context7/" + techName,
		Technology: techName,
		Content:    "# " + techName + " docs",
		CachedAt:   time.Now().UTC(),
	}, nil
}

func TestKnowledgeSeedCmd(t *testing.T) {
	origBuilder := buildKnowledgeSeeder
	t.Cleanup(func() { buildKnowledgeSeeder = origBuilder })

	dbPath := filepath.Join(t.TempDir(), "knowledge.db")
	provider := &stubSeedProvider{
		failOn: map[string]error{
			"docker": errors.New("context7 resolve: status 429 for \"docker\""),
		},
	}

	buildKnowledgeSeeder = func(path string) (*knowledge.Seeder, func() error, error) {
		db, err := platsqlite.Open(path, platsqlite.ScopeKnowledge)
		if err != nil {
			return nil, nil, err
		}
		if err := projectsqlite.SeedKnowledge(context.Background(), db.DB); err != nil {
			_ = db.Close()
			return nil, nil, err
		}
		return knowledge.NewSeeder(projectsqlite.NewDocStoreSQLite(db), provider), db.Close, nil
	}

	t.Run("human output with partial failure", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := newKnowledgeSeedCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--db", dbPath, "--topics", "go,docker"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute() error: %v", err)
		}
		if !strings.Contains(out.String(), "Seed complete: 1 seeded, 0 skipped, 1 failed") {
			t.Errorf("unexpected stdout: %q", out.String())
		}
		if !strings.Contains(errOut.String(), "warning: docker:") {
			t.Errorf("unexpected stderr: %q", errOut.String())
		}
	})

	t.Run("json output skips existing without force", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := newKnowledgeSeedCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--db", dbPath, "--topics", "go,python", "--json"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute() error: %v", err)
		}
		var res knowledge.SeedResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal json: %v (raw: %q)", err, out.String())
		}
		if len(res.Seeded) != 1 || res.Seeded[0] != "python" {
			t.Errorf("Seeded = %v, want [python]", res.Seeded)
		}
		if len(res.Skipped) != 1 || res.Skipped[0] != "go" {
			t.Errorf("Skipped = %v, want [go]", res.Skipped)
		}
	})

	t.Run("force re-fetches existing topics", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := newKnowledgeSeedCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs([]string{"--db", dbPath, "--topics", "go", "--force", "--json"})

		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute() error: %v", err)
		}
		var res knowledge.SeedResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal json: %v", err)
		}
		if len(res.Seeded) != 1 || res.Seeded[0] != "go" {
			t.Errorf("Seeded = %v, want [go]", res.Seeded)
		}
		if len(res.Skipped) != 0 {
			t.Errorf("Skipped = %v, want empty", res.Skipped)
		}
	})
}
