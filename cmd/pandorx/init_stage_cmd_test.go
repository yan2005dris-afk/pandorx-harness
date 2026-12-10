package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// writeTestFiles creates a workspace with a go.mod referencing bbolt and a
// main.go entrypoint, so the inspector can derive proposals.
func writeTestFiles(t *testing.T, ws string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(ws, ".pandorx"), 0o700); err != nil {
		t.Fatalf("mkdir .pandorx: %v", err)
	}
	goMod := `module test

go 1.21

require go.etcd.io/bbolt v1.3.0
`
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\n\nfunc main() {\n}\n"), 0o600); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
}

// persistAllStages writes a decision for every stage into the project DB,
// simulating a fully resolved wizard.
func persistAllStages(t *testing.T, ws string) {
	t.Helper()
	dbPath, err := storage.ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("resolve db path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatalf("mkdir project db dir: %v", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	for _, stage := range project.Stages {
		key, err := project.StageKey(stage)
		if err != nil {
			t.Fatalf("stage key: %v", err)
		}
		if err := repo.PutDecision(context.Background(), &project.Decision{
			ID:       key,
			Category: project.CategoryDecision,
			Stage:    stage,
			Option:   "A",
			Title:    "test decision",
			Content:  "test content",
			Source:   project.ProvenanceUser,
		}); err != nil {
			t.Fatalf("put decision: %v", err)
		}
	}
}

// runNextHelper runs runNext and parses the JSON output.
func runNextHelper(t *testing.T, ws string) (nextOutput, error) {
	t.Helper()
	var out bytes.Buffer
	if err := runNext(context.Background(), ws, &out); err != nil {
		return nextOutput{}, err
	}
	var got nextOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		return nextOutput{}, fmt.Errorf("parse output: %w\noutput: %s", err, out.String())
	}
	return got, nil
}

// TestInitStageNextEmptyWorkspaceReturnsFirstStageWithProposal covers S1:
// an empty workspace should return the first unresolved stage with any
// proposal the inspector can derive.
func TestInitStageNextEmptyWorkspaceReturnsFirstStageWithProposal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	got, err := runNextHelper(t, ws)
	if err != nil {
		t.Fatalf("runNext: %v", err)
	}
	if got.Completed {
		t.Fatal("expected not completed, got completed")
	}
	if got.TotalStages != len(project.Stages) {
		t.Fatalf("total_stages = %d, want %d", got.TotalStages, len(project.Stages))
	}
	if got.ResolvedStages != 0 {
		t.Fatalf("resolved_stages = %d, want 0", got.ResolvedStages)
	}
	if got.Stage != string(project.StageSystemNature) {
		t.Fatalf("stage = %q, want system_nature", got.Stage)
	}
	if got.Question == nil {
		t.Fatal("expected a question, got nil")
	}
	if got.Question.Title == "" {
		t.Error("question title is empty")
	}
	if len(got.Question.Options) == 0 {
		t.Error("question has no options")
	}
}

// TestInitStageNextFullyResolvedReportsCompleted covers S1: when every stage
// has been resolved, next reports completed with no stage.
func TestInitStageNextFullyResolvedReportsCompleted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	persistAllStages(t, ws)

	got, err := runNextHelper(t, ws)
	if err != nil {
		t.Fatalf("runNext: %v", err)
	}
	if !got.Completed {
		t.Fatal("expected completed, got not completed")
	}
	if got.Stage != "" {
		t.Fatalf("stage = %q, want empty", got.Stage)
	}
	if got.Question != nil {
		t.Fatal("expected no question, got one")
	}
	if got.ResolvedStages != len(project.Stages) {
		t.Fatalf("resolved_stages = %d, want %d", got.ResolvedStages, len(project.Stages))
	}
}

// TestInitStageAnswerRecordsDecisionCorrectly covers S2: answering a stage
// persists the decision and reports remaining stage count.
func TestInitStageAnswerRecordsDecisionCorrectly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	var out bytes.Buffer
	if err := runAnswer(context.Background(), ws, "system_nature", "D", "", "", nil, &out); err != nil {
		t.Fatalf("runAnswer: %v", err)
	}

	var got answerOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("parse output: %s\noutput: %s", err, out.String())
	}
	if got.Status != "recorded" {
		t.Fatalf("status = %q, want recorded", got.Status)
	}
	if got.Stage != "system_nature" {
		t.Fatalf("stage = %q, want system_nature", got.Stage)
	}
	if got.RemainingStages != len(project.Stages)-1 {
		t.Fatalf("remaining_stages = %d, want %d", got.RemainingStages, len(project.Stages)-1)
	}
	if got.Completed {
		t.Fatal("expected not completed, got completed")
	}

	// Verify the decision was persisted.
	dbPath, err := storage.ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("resolve db path: %v", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	key, err := project.StageKey(project.StageSystemNature)
	if err != nil {
		t.Fatalf("stage key: %v", err)
	}
	decision, err := repo.GetDecision(context.Background(), key)
	if err != nil {
		t.Fatalf("get decision: %v", err)
	}
	if decision == nil {
		t.Fatal("expected decision to be persisted")
	}
	if decision.Option != "D" {
		t.Fatalf("decision option = %q, want D", decision.Option)
	}
	if decision.Source != project.ProvenanceUser {
		t.Fatalf("decision source = %q, want user", decision.Source)
	}
}

// TestInitStageAnswerRejectsInvalidOption covers S2: answering with an
// unknown stage or option returns an error.
func TestInitStageAnswerRejectsInvalidOption(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	var out bytes.Buffer
	if err := runAnswer(context.Background(), ws, "no_such_stage", "A", "", "", nil, &out); err == nil {
		t.Fatal("expected error for unknown stage, got none")
	}

	out.Reset()
	if err := runAnswer(context.Background(), ws, "system_nature", "Z", "", "", nil, &out); err == nil {
		t.Fatal("expected error for unknown option, got none")
	}
}

// TestInitStageAnswerFinalStageTriggersKDDAndMirror covers S3: answering the
// final stage triggers mirror writes, KDD artifact compilation, and doc sync.
func TestInitStageAnswerFinalStageTriggersKDDAndMirror(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	dbPath, err := storage.ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("resolve db path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatalf("mkdir db dir: %v", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewProjectRepositorySQLite(db)

	// Persist the first 7 stages; the last (observability) remains.
	stages := []project.Stage{
		project.StageSystemNature,
		project.StageScopeMVP,
		project.StageConcurrencyLoad,
		project.StageDataArchitecture,
		project.StageAuthSecurity,
		project.StageTestingStrategy,
		project.StageInfrastructureDeployment,
	}
	for i, stage := range stages[:7] {
		key, err := project.StageKey(stage)
		if err != nil {
			t.Fatalf("stage key: %v", err)
		}
		if err := repo.PutDecision(context.Background(), &project.Decision{
			ID:       key,
			Category: project.CategoryDecision,
			Stage:    stage,
			Option:   "A",
			Title:    fmt.Sprintf("decision %d", i),
			Content:  "test content",
			Source:   project.ProvenanceUser,
		}); err != nil {
			t.Fatalf("put decision: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	var out bytes.Buffer
	if err := runAnswer(context.Background(), ws, "observability", "A", "", "", nil, &out); err != nil {
		t.Fatalf("runAnswer: %v", err)
	}

	var got answerOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("parse output: %s\noutput: %s", err, out.String())
	}
	if !got.Completed {
		t.Fatal("expected completed, got not completed")
	}
	if got.RemainingStages != 0 {
		t.Fatalf("remaining_stages = %d, want 0", got.RemainingStages)
	}
	if len(got.Artifacts) == 0 {
		t.Fatal("expected artifacts, got none")
	}

	// Verify MEMORIES.md exists.
	memoriesPath := filepath.Join(ws, ".pandorx", "MEMORIES.md")
	memories, err := os.ReadFile(memoriesPath)
	if err != nil {
		t.Fatalf("read memories: %v", err)
	}
	if !strings.Contains(string(memories), "Project memory") {
		t.Errorf("memories missing header: %s", memories)
	}

	// Verify AGENTS.md exists with managed block.
	agentsPath := filepath.Join(ws, "AGENTS.md")
	agents, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatalf("read agents.md: %v", err)
	}
	if !strings.Contains(string(agents), "pandorx:profile:start") {
		t.Errorf("agents.md missing managed block: %s", agents)
	}

	// Verify ADRs exist.
	adrsDir := filepath.Join(ws, "pdd", "context", "architecture", "decisions")
	adrs, err := os.ReadDir(adrsDir)
	if err != nil {
		t.Fatalf("read adrs dir: %v", err)
	}
	if len(adrs) == 0 {
		t.Fatal("expected ADR files, got none")
	}

	// Verify project-context.md exists.
	pcPath := filepath.Join(ws, "pdd", "context", "project-context.md")
	if _, err := os.Stat(pcPath); err != nil {
		t.Fatalf("project-context.md not found: %v", err)
	}
}

// helper to run runList and parse output
func runListHelper(t *testing.T, ws string) (listOutput, error) {
	t.Helper()
	var out bytes.Buffer
	if err := runList(context.Background(), ws, &out); err != nil {
		return listOutput{}, err
	}
	var got listOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		return listOutput{}, fmt.Errorf("parse output: %w\noutput: %s", err, out.String())
	}
	return got, nil
}

// TestInitStageList_S1_ListsAllEightStagesWithOptionsAndLetters verifies S1:
// list returns all 8 stages with id, title, text, and options with exact letter.
func TestInitStageList_S1_ListsAllEightStagesWithOptionsAndLetters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	got, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("runListHelper: %v", err)
	}

	if got.TotalStages != 8 {
		t.Fatalf("expected 8 total stages, got %d", got.TotalStages)
	}
	if len(got.Stages) != 8 {
		t.Fatalf("expected 8 stages in list, got %d", len(got.Stages))
	}

	// Verify each stage has id, title, text, options with letter and label.
	for _, st := range got.Stages {
		if st.Stage == "" {
			t.Errorf("empty stage identifier")
		}
		if st.Title == "" {
			t.Errorf("stage %q has empty title", st.Stage)
		}
		if st.Text == "" {
			t.Errorf("stage %q has empty text", st.Stage)
		}
		if len(st.Options) == 0 {
			t.Errorf("stage %q has no options", st.Stage)
		}
		for _, opt := range st.Options {
			if opt.Letter == "" {
				t.Errorf("stage %q option has empty letter", st.Stage)
			}
			if opt.Label == "" {
				t.Errorf("stage %q option %q has empty label", st.Stage, opt.Letter)
			}
		}
	}
}

// TestInitStageList_S2_ListLettersAcceptedByAnswer verifies S2:
// every option letter returned by list for each stage is accepted by runAnswer (or QuestionFor validation).
func TestInitStageList_S2_ListLettersAcceptedByAnswer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	got, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("runListHelper: %v", err)
	}

	for _, st := range got.Stages {
		q, ok := project.QuestionFor(project.Stage(st.Stage))
		if !ok {
			t.Fatalf("QuestionFor(%q) failed", st.Stage)
		}
		for _, opt := range st.Options {
			t.Run(fmt.Sprintf("%s_%s", st.Stage, opt.Letter), func(t *testing.T) {
				foundOpt, ok := q.Find(opt.Letter)
				if !ok {
					t.Fatalf("option %q for stage %q rejected by QuestionFor", opt.Letter, st.Stage)
				}
				if foundOpt.Letter != opt.Letter {
					t.Errorf("letter mismatch: %q != %q", foundOpt.Letter, opt.Letter)
				}
			})
		}
	}
}

// TestInitStageList_S3_ReportsResolvedState verifies S3:
// list correctly reflects which stages are resolved.
func TestInitStageList_S3_ReportsResolvedState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	// Initially 0 resolved
	got, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("runListHelper initial: %v", err)
	}
	if got.ResolvedStages != 0 {
		t.Fatalf("expected 0 resolved stages initially, got %d", got.ResolvedStages)
	}
	for _, st := range got.Stages {
		if st.Resolved {
			t.Errorf("stage %q expected resolved=false initially", st.Stage)
		}
	}

	// Persist 2 stages
	dbPath, err := storage.ProjectDBPath(ws)
	if err != nil {
		t.Fatalf("resolve db path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	resolvedMap := map[project.Stage]bool{
		project.StageSystemNature: true,
		project.StageScopeMVP:     true,
	}
	for stg := range resolvedMap {
		k, _ := project.StageKey(stg)
		_ = repo.PutDecision(context.Background(), &project.Decision{
			ID:       k,
			Category: project.CategoryDecision,
			Stage:    stg,
			Option:   "A",
			Title:    "test",
			Content:  "content",
			Source:   project.ProvenanceUser,
		})
	}
	db.Close()

	gotAfter, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("runListHelper after persist: %v", err)
	}
	if gotAfter.ResolvedStages != 2 {
		t.Fatalf("expected 2 resolved stages, got %d", gotAfter.ResolvedStages)
	}
	for _, st := range gotAfter.Stages {
		want := resolvedMap[project.Stage(st.Stage)]
		if st.Resolved != want {
			t.Errorf("stage %q resolved=%v, want %v", st.Stage, st.Resolved, want)
		}
	}
}

// TestInitStageList_S4_AgentCompletesCycleUsingListAsSource verifies S4:
// an agent reads list, and repeatedly answers using letters from list until completed.
func TestInitStageList_S4_AgentCompletesCycleUsingListAsSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	ws := filepath.Join(home, "workspace")
	writeTestFiles(t, ws)

	// List stages to get the catalog
	list, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("runListHelper: %v", err)
	}

	optionsByStage := make(map[string]string)
	for _, st := range list.Stages {
		// Pick the first option letter for each stage from the list
		if len(st.Options) == 0 {
			t.Fatalf("stage %s has no options", st.Stage)
		}
		optionsByStage[st.Stage] = st.Options[0].Letter
	}

	for {
		next, err := runNextHelper(t, ws)
		if err != nil {
			t.Fatalf("runNextHelper: %v", err)
		}
		if next.Completed {
			break
		}
		chosenLetter, ok := optionsByStage[next.Stage]
		if !ok {
			t.Fatalf("stage %s not in list catalog", next.Stage)
		}
		var out bytes.Buffer
		err = runAnswer(context.Background(), ws, next.Stage, chosenLetter, "", "", nil, &out)
		if err != nil {
			t.Fatalf("runAnswer for stage %s option %s failed: %v", next.Stage, chosenLetter, err)
		}
	}

	finalNext, err := runNextHelper(t, ws)
	if err != nil {
		t.Fatalf("final runNextHelper: %v", err)
	}
	if !finalNext.Completed {
		t.Fatal("expected wizard to be completed")
	}

	finalList, err := runListHelper(t, ws)
	if err != nil {
		t.Fatalf("final runListHelper: %v", err)
	}
	if finalList.ResolvedStages != 8 {
		t.Fatalf("expected 8 resolved stages, got %d", finalList.ResolvedStages)
	}
	for _, st := range finalList.Stages {
		if !st.Resolved {
			t.Errorf("stage %s should be resolved", st.Stage)
		}
	}
}

// TestInitStageAnswerGuardrailFlagPreservesCommasAndIsRepeatable covers S1 and S2:
// the --guardrail flag keeps commas intact within a single flag occurrence and
// remains repeatable across multiple occurrences.
func TestInitStageAnswerGuardrailFlagPreservesCommasAndIsRepeatable(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantGuardrails []string
	}{
		{
			name: "S1: single guardrail with comma is recorded as one intact entry",
			args: []string{
				"--stage", "scope_mvp",
				"--option", "A",
				"--guardrail", "primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
			wantGuardrails: []string{
				"primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
		},
		{
			name: "S2: repeated --guardrail flags record two intact entries",
			args: []string{
				"--stage", "scope_mvp",
				"--option", "A",
				"--guardrail", "primero se mide, y después se decide",
				"--guardrail", "nunca exponer la base de datos, ni siquiera en lecturas",
			},
			wantGuardrails: []string{
				"primero se mide, y después se decide",
				"nunca exponer la base de datos, ni siquiera en lecturas",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("PANDORX_HOME", home)
			ws := filepath.Join(home, "workspace")
			writeTestFiles(t, ws)

			cmd := newInitStageAnswerCmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(append(tt.args, ws))

			if err := cmd.Execute(); err != nil {
				t.Fatalf("cmd.Execute: %v", err)
			}

			dbPath, err := storage.ProjectDBPath(ws)
			if err != nil {
				t.Fatalf("resolve db path: %v", err)
			}
			db, err := platsqlite.Open(dbPath)
			if err != nil {
				t.Fatalf("open db: %v", err)
			}
			defer db.Close()

			repo := projectsqlite.NewProjectRepositorySQLite(db)
			key, err := project.StageKey(project.StageScopeMVP)
			if err != nil {
				t.Fatalf("stage key: %v", err)
			}
			decision, err := repo.GetDecision(context.Background(), key)
			if err != nil {
				t.Fatalf("get decision: %v", err)
			}
			if decision == nil {
				t.Fatal("expected decision to be persisted")
			}

			if len(decision.Guardrails) != len(tt.wantGuardrails) {
				t.Fatalf("len(guardrails) = %d (%q), want %d (%q)",
					len(decision.Guardrails), decision.Guardrails,
					len(tt.wantGuardrails), tt.wantGuardrails)
			}
			for i, want := range tt.wantGuardrails {
				if decision.Guardrails[i] != want {
					t.Errorf("guardrails[%d] = %q, want %q", i, decision.Guardrails[i], want)
				}
			}
		})
	}
}
