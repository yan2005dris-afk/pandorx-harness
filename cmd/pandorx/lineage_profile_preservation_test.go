package main

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

func TestLineageQueriesPreserveMinimalProfile(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantOutput string
	}{
		{
			name:       "show",
			args:       []string{"lineage", "show", "lin-423", "--output", "s_1"},
			wantOutput: "the plan of the work\n",
		},
		{
			name:       "list",
			args:       []string{"lineage", "list"},
			wantOutput: "lin-423\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "pandorx.db")
			ctx := context.Background()
			profile := governance.AgentProfile{
				ID:       "exclusive-implementer",
				Version:  "1.0.0",
				Provider: "claude",
				Model:    "claude-sonnet-4-6",
			}
			sink, err := orchsqlite.Open(dbPath)
			if err != nil {
				t.Fatalf("open database: %v", err)
			}
			if err := sink.RegisterAgentProfile(ctx, profile); err != nil {
				t.Fatalf("register profile: %v", err)
			}
			lineage := orchestration.NewLineage("lin-423", "flow", "task")
			if err := lineage.AppendStep(&orchestration.StepRecord{
				Schema:    orchestration.SchemaStepRecord,
				StepID:    "s_1",
				LineageID: lineage.ID,
				Sequence:  0,
				Kind:      orchestration.StepKindImplementer,
				Provider:  "mock",
				Model:     "test-model",
				Output:    "the plan of the work",
			}); err != nil {
				t.Fatalf("append step: %v", err)
			}
			if err := sink.Save(ctx, lineage); err != nil {
				t.Fatalf("save lineage: %v", err)
			}
			if err := sink.Close(); err != nil {
				t.Fatalf("close seeded database: %v", err)
			}

			args := append(append([]string(nil), tt.args...), "--db", dbPath)
			output, err := executeCapability(t, args...)
			if err != nil {
				t.Fatalf("execute lineage query: %v", err)
			}
			if output != tt.wantOutput {
				t.Errorf("query output = %q, want %q", output, tt.wantOutput)
			}

			reopened, err := orchsqlite.OpenCapabilityCatalog(dbPath)
			if err != nil {
				t.Fatalf("reopen capability catalog: %v", err)
			}
			defer reopened.Close()

			profiles, err := reopened.ListAgentProfiles(ctx)
			if err != nil {
				t.Fatalf("list profiles after reopening: %v", err)
			}
			if len(profiles) != 1 || !reflect.DeepEqual(profiles[0], profile) {
				t.Fatalf("profiles after query and reopening = %+v, want [%+v]", profiles, profile)
			}

			stored, err := reopened.Load(ctx, lineage.ID)
			if err != nil {
				t.Fatalf("load lineage after reopening: %v", err)
			}
			if stored == nil || len(stored.StepsList()) != 1 || stored.StepsList()[0].Output != "the plan of the work" {
				t.Fatalf("lineage after reopening = %+v, want step output preserved", stored)
			}
		})
	}
}
