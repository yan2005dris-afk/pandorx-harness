package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/memory"
	"github.com/yan2005dris-afk/pandorx/internal/project"
)

type fakeKnowledgeStore struct {
	findings   map[string]knowledge.CommunityFinding
	decisions  map[string]project.Decision
	pactices   map[string]project.PracticeItem
	putErr     error
	reindex    memory.ReindexResult
	reindexErr error
}

func newFakeStore() *fakeKnowledgeStore {
	return &fakeKnowledgeStore{
		findings:  make(map[string]knowledge.CommunityFinding),
		decisions: make(map[string]project.Decision),
		pactices:  make(map[string]project.PracticeItem),
	}
}

func (f *fakeKnowledgeStore) PutFinding(ctx context.Context, finding knowledge.CommunityFinding) (bool, error) {
	if f.putErr != nil {
		return false, f.putErr
	}
	key := memory.NormalizeKnowledgeQuery(finding.Query)
	_, updated := f.findings[key]
	f.findings[key] = finding
	return updated, nil
}

func (f *fakeKnowledgeStore) PutDecision(ctx context.Context, decision project.Decision) (bool, error) {
	if f.putErr != nil {
		return false, f.putErr
	}
	_, updated := f.decisions[decision.ID]
	f.decisions[decision.ID] = decision
	return updated, nil
}

func (f *fakeKnowledgeStore) SearchFree(ctx context.Context, query string, limit int) ([]knowledge.SearchResult, error) {
	var results []knowledge.SearchResult
	for _, finding := range f.findings {
		normQuery := memory.NormalizeKnowledgeQuery(finding.Query)
		if strings.Contains(strings.ToLower(query), strings.ToLower(normQuery)) || strings.Contains(strings.ToLower(normQuery), strings.ToLower(query)) {
			results = append(results, knowledge.SearchResult{
				ID:        "gotcha:" + normQuery,
				Title:     finding.Title,
				Content:   finding.Solution,
				SourceURL: finding.SourceURL,
				Source:    "gotcha",
				Score:     float64(finding.Score),
			})
		}
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func (f *fakeKnowledgeStore) ReindexKnowledge(ctx context.Context) (memory.ReindexResult, error) {
	return f.reindex, f.reindexErr
}

func (f *fakeKnowledgeStore) SyncPractice(ctx context.Context, p project.PracticeItem) (stored bool, updated bool, err error) {
	if f.putErr != nil {
		return false, false, f.putErr
	}
	existing, exists := f.pactices[p.ID]
	if exists {
		if existing.Hash == p.Hash {
			// Same content, no-op
			return false, false, nil
		}
		updated = true
	}
	f.pactices[p.ID] = p
	if !updated {
		stored = true
	}
	return stored, updated, nil
}

type fakeTopicsRepo struct {
	topics    []knowledge.Topic
	subtopics map[string][]knowledge.Subtopic
}

func (f *fakeTopicsRepo) ListTopics(ctx context.Context) ([]knowledge.Topic, error) {
	return f.topics, nil
}

func (f *fakeTopicsRepo) GetTopicWithSubtopics(ctx context.Context, slugOrID string) (*knowledge.TopicWithSubtopics, error) {
	for _, t := range f.topics {
		if t.Slug == slugOrID || t.ID == slugOrID {
			return &knowledge.TopicWithSubtopics{
				Topic:     t,
				Subtopics: f.subtopics[t.ID],
			}, nil
		}
	}
	return nil, nil
}

func (f *fakeTopicsRepo) InsertTopic(ctx context.Context, topic knowledge.Topic) error {
	f.topics = append(f.topics, topic)
	return nil
}

func (f *fakeTopicsRepo) InsertSubtopic(ctx context.Context, subtopic knowledge.Subtopic) error {
	f.subtopics[subtopic.TopicID] = append(f.subtopics[subtopic.TopicID], subtopic)
	return nil
}

func TestTopicsService(t *testing.T) {
	store := newFakeStore()
	topicsRepo := &fakeTopicsRepo{
		topics: []knowledge.Topic{
			{ID: "topic-1", Name: "Go", Slug: "go"},
		},
		subtopics: map[string][]knowledge.Subtopic{
			"topic-1": {
				{ID: "sub-1", TopicID: "topic-1", Name: "Generics", Slug: "generics"},
			},
		},
	}

	svc := knowledge.NewKnowledgeService(store).WithTopicsRepository(topicsRepo)

	ctx := context.Background()
	topics, err := svc.ListTopics(ctx)
	if err != nil {
		t.Fatalf("ListTopics: %v", err)
	}
	if len(topics) != 1 || topics[0].Slug != "go" {
		t.Fatalf("expected 1 topic 'go', got %+v", topics)
	}

	detail, err := svc.GetTopicWithSubtopics(ctx, "go")
	if err != nil {
		t.Fatalf("GetTopicWithSubtopics: %v", err)
	}
	if detail == nil || len(detail.Subtopics) != 1 || detail.Subtopics[0].Slug != "generics" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
}

func TestRememberKnowledge(t *testing.T) {
	tests := []struct {
		name        string
		input       knowledge.RememberKnowledgeInput
		wantErr     bool
		errContains string
		wantUpdated bool
	}{
		{
			name: "valid knowledge finding stored successfully",
			input: knowledge.RememberKnowledgeInput{
				Query:     "how to cancel context in go",
				Title:     "Context cancellation",
				Content:   "Call cancel() returned by WithCancel",
				SourceURL: "https://pkg.go.dev/context",
				Tags:      []string{"go", "context"},
			},
			wantErr: false,
		},
		{
			name: "missing query returns error",
			input: knowledge.RememberKnowledgeInput{
				Title:     "Title",
				Content:   "Content",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "query is required",
		},
		{
			name: "missing title returns error",
			input: knowledge.RememberKnowledgeInput{
				Query:     "Query",
				Content:   "Content",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "title is required",
		},
		{
			name: "missing content returns error",
			input: knowledge.RememberKnowledgeInput{
				Query:     "Query",
				Title:     "Title",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "content is required",
		},
		{
			name: "missing source url returns error",
			input: knowledge.RememberKnowledgeInput{
				Query:   "Query",
				Title:   "Title",
				Content: "Content",
			},
			wantErr:     true,
			errContains: "source_url is required",
		},
		{
			name: "content exceeds maximum allowed size",
			input: knowledge.RememberKnowledgeInput{
				Query:     "Query",
				Title:     "Title",
				Content:   strings.Repeat("a", memory.MaxContentSize+1),
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "content exceeds maximum allowed size",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			svc := knowledge.NewKnowledgeService(store)

			res, err := svc.RememberKnowledge(context.Background(), tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error containing %q, got %q", tc.errContains, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !res.Stored {
				t.Errorf("expected Stored=true")
			}
			if res.Category != "knowledge" {
				t.Errorf("expected Category=knowledge, got %q", res.Category)
			}
		})
	}
}

func TestRememberKnowledgeIdempotency(t *testing.T) {
	store := newFakeStore()
	svc := knowledge.NewKnowledgeService(store)

	input := knowledge.RememberKnowledgeInput{
		Query:     "goroutine leak fix",
		Title:     "Fix leaks",
		Content:   "Always read channel or provide buffer",
		SourceURL: "https://go.dev/blog/pipelines",
	}

	res1, err := svc.RememberKnowledge(context.Background(), input)
	if err != nil {
		t.Fatalf("first save failed: %v", err)
	}
	if res1.Updated {
		t.Errorf("expected Updated=false on first save")
	}
	if res1.Version != "v1" {
		t.Errorf("expected Version=v1 on first save, got %q", res1.Version)
	}

	res2, err := svc.RememberKnowledge(context.Background(), input)
	if err != nil {
		t.Fatalf("second save failed: %v", err)
	}
	if !res2.Updated {
		t.Errorf("expected Updated=true on second save with same query")
	}
}

func TestRememberKnowledgeVersioning(t *testing.T) {
	tests := []struct {
		name           string
		firstContent   string
		secondContent  string
		wantVersion1   string
		wantRefinement string
	}{
		{
			name:           "content expanded produces refinement",
			firstContent:   "short",
			secondContent:  "short content with more detail added",
			wantVersion1:   "v1",
			wantRefinement: "content expanded from 5 to 36 bytes",
		},
		{
			name:           "content reduced produces refinement",
			firstContent:   "long content with more detail",
			secondContent:  "short",
			wantVersion1:   "v1",
			wantRefinement: "content reduced from 29 to 5 bytes",
		},
		{
			name:           "identical content produces empty refinement",
			firstContent:   "same",
			secondContent:  "same",
			wantVersion1:   "v1",
			wantRefinement: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			svc := knowledge.NewKnowledgeService(store)

			input := knowledge.RememberKnowledgeInput{
				Query:     "versioning test",
				Title:     "Version test",
				Content:   tc.firstContent,
				SourceURL: "https://example.com/v1",
			}

			res1, err := svc.RememberKnowledge(context.Background(), input)
			if err != nil {
				t.Fatalf("first save failed: %v", err)
			}
			if res1.Version != tc.wantVersion1 {
				t.Errorf("expected Version=%s, got %q", tc.wantVersion1, res1.Version)
			}

			// Second save with different content
			input.Content = tc.secondContent
			input.SourceURL = "https://example.com/v2"
			res2, err := svc.RememberKnowledge(context.Background(), input)
			if err != nil {
				t.Fatalf("second save failed: %v", err)
			}
			if res2.Refinement != tc.wantRefinement {
				t.Errorf("expected Refinement=%q, got %q", tc.wantRefinement, res2.Refinement)
			}
		})
	}
}

func TestRememberKnowledgeExplicitVersion(t *testing.T) {
	store := newFakeStore()
	svc := knowledge.NewKnowledgeService(store)

	input := knowledge.RememberKnowledgeInput{
		Query:     "explicit version test",
		Title:     "Explicit version",
		Content:   "first content",
		SourceURL: "https://example.com",
		Version:   "v1",
	}

	res, err := svc.RememberKnowledge(context.Background(), input)
	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if res.Version != "v1" {
		t.Errorf("expected Version=v1, got %q", res.Version)
	}
}

func TestComputeRefinement(t *testing.T) {
	tests := []struct {
		name     string
		old      string
		new      string
		expected string
	}{
		{
			name:     "identical content returns empty",
			old:      "same",
			new:      "same",
			expected: "",
		},
		{
			name:     "expanded content",
			old:      "a",
			new:      "abc",
			expected: "content expanded from 1 to 3 bytes",
		},
		{
			name:     "reduced content",
			old:      "abc",
			new:      "a",
			expected: "content reduced from 3 to 1 bytes",
		},
		{
			name:     "same length different text",
			old:      "abc",
			new:      "xyz",
			expected: "content updated (same length, different text)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := knowledge.ComputeRefinement(tc.old, tc.new)
			if got != tc.expected {
				t.Errorf("ComputeRefinement(%q, %q) = %q, want %q", tc.old, tc.new, got, tc.expected)
			}
		})
	}
}

func TestRememberProject(t *testing.T) {
	tests := []struct {
		name        string
		input       memory.RememberProjectInput
		wantErr     bool
		errContains string
	}{
		{
			name: "valid decision stored",
			input: memory.RememberProjectInput{
				Category:  "decision",
				Title:     "Use SQLite for local knowledge",
				Content:   "Pure-Go SQLite driver is used",
				SourceURL: "https://example.com/sqlite-decision",
				Tags:      []string{"sqlite", "storage"},
			},
			wantErr: false,
		},
		{
			name: "valid consideration stored",
			input: memory.RememberProjectInput{
				Category:  "consideration",
				Title:     "Avoid CGO dependencies",
				Content:   "Ensures cross-compilation simplicity",
				SourceURL: "pdd/active/x/apply.md",
			},
			wantErr: false,
		},
		{
			name: "coerced decision categories (architecture, design, adr, fix)",
			input: memory.RememberProjectInput{
				Category:  "architecture",
				Title:     "Microservices vs Monolith",
				Content:   "Modular monolith chosen",
				SourceURL: "docs/decisions/0001.md",
			},
			wantErr: false,
		},
		{
			name: "coerced gotcha category (risk)",
			input: memory.RememberProjectInput{
				Category:  "risk",
				Title:     "SQLite lock contention",
				Content:   "WAL mode mitigates read locks",
				SourceURL: "docs/decisions/0002.md",
			},
			wantErr: false,
		},
		{
			name: "missing source url returns error",
			input: memory.RememberProjectInput{
				Category: "decision",
				Title:    "Title",
				Content:  "Content",
			},
			wantErr:     true,
			errContains: "source_url is required",
		},
		{
			name: "invalid category returns error",
			input: memory.RememberProjectInput{
				Category:  "unknown_category",
				Title:     "Title",
				Content:   "Content",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "requires approval to save as other",
		},
		{
			name: "missing title returns error",
			input: memory.RememberProjectInput{
				Category:  "decision",
				Content:   "Content",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "title is required",
		},
		{
			name: "missing content returns error",
			input: memory.RememberProjectInput{
				Category:  "decision",
				Title:     "Title",
				SourceURL: "https://example.com",
			},
			wantErr:     true,
			errContains: "content is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			svc := knowledge.NewKnowledgeService(store)

			res, err := svc.RememberProject(context.Background(), tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error containing %q, got %q", tc.errContains, err.Error())
				}
				if len(store.decisions) != 0 {
					t.Fatalf("expected no write on error, got %d decisions", len(store.decisions))
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !res.Stored {
				t.Errorf("expected Stored=true")
			}
			if res.Category != "project" {
				t.Errorf("expected Category=project, got %q", res.Category)
			}
		})
	}
}

func TestRememberProjectCategoryAliases(t *testing.T) {
	cases := []struct {
		alias string
		want  project.Category
	}{
		{alias: "decision", want: project.CategoryDecision},
		{alias: "architecture", want: project.CategoryDecision},
		{alias: "architectural", want: project.CategoryDecision},
		{alias: "design", want: project.CategoryDecision},
		{alias: "adr", want: project.CategoryDecision},
		{alias: "fix", want: project.CategoryDecision},
		{alias: "bug_fix", want: project.CategoryDecision},
		{alias: "pattern", want: project.CategoryConvention},
		{alias: "convention", want: project.CategoryConvention},
		{alias: "proposal", want: project.CategoryProposal},
		{alias: "idea", want: project.CategoryProposal},
		{alias: "consideration", want: project.CategoryProposal},
		{alias: "note", want: project.CategoryProposal},
		{alias: "gotcha", want: project.CategoryGotcha},
		{alias: "risk", want: project.CategoryGotcha},
		{alias: "warning", want: project.CategoryGotcha},
		{alias: "caveat", want: project.CategoryGotcha},
		{alias: "constraint", want: project.CategoryConstraint},
		{alias: "invariant", want: project.CategoryConstraint},
		{alias: "history", want: project.CategoryHistory},
		{alias: "log", want: project.CategoryHistory},
		{alias: "episode", want: project.CategoryHistory},
	}
	for _, tc := range cases {
		t.Run(tc.alias, func(t *testing.T) {
			store := newFakeStore()
			svc := knowledge.NewKnowledgeService(store)
			_, err := svc.RememberProject(context.Background(), memory.RememberProjectInput{
				Category: tc.alias, Title: "Memory " + tc.alias, Content: "Meaning", SourceURL: "docs/source.md",
			})
			if err != nil {
				t.Fatalf("RememberProject(%q): %v", tc.alias, err)
			}
			for _, decision := range store.decisions {
				if decision.Category != tc.want {
					t.Fatalf("category = %q, want %q", decision.Category, tc.want)
				}
			}
		})
	}
}

func TestRememberProjectDerivesProvenance(t *testing.T) {
	store := newFakeStore()
	svc := knowledge.NewKnowledgeService(store)

	_, err := svc.RememberProject(context.Background(), memory.RememberProjectInput{
		Category:  "decision",
		Title:     "Agent wrote this",
		Content:   "The agent decided it.",
		SourceURL: "pdd/active/x/apply.md",
	})
	if err != nil {
		t.Fatalf("remember project: %v", err)
	}
	if len(store.decisions) != 1 {
		t.Fatalf("expected 1 decision, got %d", len(store.decisions))
	}
	for _, decision := range store.decisions {
		if decision.Source == project.ProvenanceUser {
			t.Fatalf("persisted decision must not claim ProvenanceUser, got %q", decision.Source)
		}
		if decision.Source != project.ProvenanceDerived {
			t.Fatalf("persisted decision source = %q, want %q", decision.Source, project.ProvenanceDerived)
		}
		if decision.State != project.MemoryStateApproved {
			t.Fatalf("persisted state = %q, want %q", decision.State, project.MemoryStateApproved)
		}
		if decision.Provenance != project.MemoryProvenanceAgent {
			t.Fatalf("persisted memory provenance = %q, want %q", decision.Provenance, project.MemoryProvenanceAgent)
		}
		if len(decision.Evidence) != 1 || decision.Evidence[0] != "pdd/active/x/apply.md" {
			t.Fatalf("persisted decision evidence = %v, want [pdd/active/x/apply.md]", decision.Evidence)
		}
		if err := decision.Validate(); err != nil {
			t.Fatalf("persisted decision does not validate: %v", err)
		}
	}
}

func TestRememberProjectLifecycleByProvenance(t *testing.T) {
	tests := []struct {
		name         string
		provenance   project.MemoryProvenance
		sourceURL    string
		wantState    project.MemoryState
		wantSource   project.Provenance
		wantEvidence bool
	}{
		{
			name:       "human statement without source is approved",
			provenance: project.MemoryProvenanceHumanConfirmed,
			wantState:  project.MemoryStateApproved,
			wantSource: project.ProvenanceUser,
		},
		{
			name:         "human confirmed source keeps evidence",
			provenance:   project.MemoryProvenanceHumanConfirmed,
			sourceURL:    "docs/decision.md",
			wantState:    project.MemoryStateApproved,
			wantSource:   project.ProvenanceConfirmed,
			wantEvidence: true,
		},
		{
			name:         "repository evidence is approved with its provenance",
			provenance:   project.MemoryProvenanceRepositoryEvidence,
			sourceURL:    "docs/decision.md",
			wantState:    project.MemoryStateApproved,
			wantSource:   project.ProvenanceDerived,
			wantEvidence: true,
		},
		{
			name:         "agent declaration is approved with its provenance",
			provenance:   project.MemoryProvenanceAgent,
			sourceURL:    "docs/decision.md",
			wantState:    project.MemoryStateApproved,
			wantSource:   project.ProvenanceDerived,
			wantEvidence: true,
		},
		{
			name:         "omitted provenance defaults to agent",
			sourceURL:    "docs/decision.md",
			wantState:    project.MemoryStateApproved,
			wantSource:   project.ProvenanceDerived,
			wantEvidence: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			got, err := knowledge.NewKnowledgeService(store).RememberProject(context.Background(), memory.RememberProjectInput{
				Category: "decision", Title: "Captured decision", Content: "Structured declaration",
				SourceURL: tc.sourceURL, Provenance: tc.provenance,
			})
			if err != nil {
				t.Fatalf("RememberProject: %v", err)
			}
			decision := store.decisions[got.ID]
			if decision.State != tc.wantState {
				t.Errorf("stored state = %q, want %q", decision.State, tc.wantState)
			}
			if decision.Provenance != tc.provenance && tc.provenance != "" {
				t.Errorf("stored provenance = %q, want %q", decision.Provenance, tc.provenance)
			}
			if tc.provenance == "" && decision.Provenance != project.MemoryProvenanceAgent {
				t.Errorf("omitted provenance = %q, want agent", decision.Provenance)
			}
			if decision.Source != tc.wantSource {
				t.Errorf("decision source = %q, want %q", decision.Source, tc.wantSource)
			}
			if (len(decision.Evidence) > 0) != tc.wantEvidence {
				t.Errorf("evidence = %v, want evidence present=%t", decision.Evidence, tc.wantEvidence)
			}
			if got.State != tc.wantState || got.Provenance != decision.Provenance {
				t.Errorf("result lifecycle = (%q, %q), stored = (%q, %q)", got.State, got.Provenance, decision.State, decision.Provenance)
			}
		})
	}
}

func TestRememberProjectRejectsUntrustedLifecycleInputs(t *testing.T) {
	tests := []struct {
		name    string
		input   memory.RememberProjectInput
		wantErr string
	}{
		{
			name:    "non-human provenance requires source",
			input:   memory.RememberProjectInput{Category: "decision", Title: "No source", Content: "Agent statement", Provenance: project.MemoryProvenanceAgent},
			wantErr: "source_url is required",
		},
		{
			name:    "unknown provenance rejected",
			input:   memory.RememberProjectInput{Category: "decision", Title: "Bad provenance", Content: "Statement", SourceURL: "docs/source.md", Provenance: "human"},
			wantErr: "provenance must be human_confirmed, repository_evidence, or agent",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			_, err := knowledge.NewKnowledgeService(store).RememberProject(context.Background(), tc.input)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("RememberProject error = %v, want containing %q", err, tc.wantErr)
			}
			if len(store.decisions) != 0 {
				t.Fatalf("stored %d decisions after invalid input", len(store.decisions))
			}
		})
	}
}

func TestRememberProjectDoesNotAcceptCallerSuppliedState(t *testing.T) {
	var input memory.RememberProjectInput
	if err := json.Unmarshal([]byte(`{"category":"decision","title":"Agent claim","content":"State is assigned by the service","source_url":"docs/source.md","provenance":"agent","state":"rejected"}`), &input); err != nil {
		t.Fatalf("decode remember input: %v", err)
	}
	store := newFakeStore()
	if _, err := knowledge.NewKnowledgeService(store).RememberProject(context.Background(), input); err != nil {
		t.Fatalf("RememberProject: %v", err)
	}
	for _, decision := range store.decisions {
		if decision.State != project.MemoryStateApproved {
			t.Fatalf("caller-supplied state changed agent capture to %q", decision.State)
		}
	}
}

func TestRememberProjectWithoutSourceWritesNothing(t *testing.T) {
	store := newFakeStore()
	svc := knowledge.NewKnowledgeService(store)

	_, err := svc.RememberProject(context.Background(), memory.RememberProjectInput{
		Category: "decision",
		Title:    "Agent wrote this",
		Content:  "The agent decided it.",
	})
	if err == nil {
		t.Fatal("expected an error without source_url, got nil")
	}
	if len(store.decisions) != 0 {
		t.Fatalf("expected no write without source_url, got %d", len(store.decisions))
	}
}

func TestReindex(t *testing.T) {
	tests := []struct {
		name        string
		storeResult memory.ReindexResult
		storeErr    error
		want        memory.ReindexResult
		wantErr     bool
	}{
		{
			name:        "counts are returned as they come from the store",
			storeResult: memory.ReindexResult{Indexed: 3, Skipped: 1, Total: 4},
			want:        memory.ReindexResult{Indexed: 3, Skipped: 1, Total: 4},
		},
		{
			name:        "a failing store returns its counts and its error",
			storeResult: memory.ReindexResult{Indexed: 1, Skipped: 2, Total: 3},
			storeErr:    errors.New("embedding API unavailable"),
			want:        memory.ReindexResult{Indexed: 1, Skipped: 2, Total: 3},
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			store.reindex = tc.storeResult
			store.reindexErr = tc.storeErr
			svc := knowledge.NewKnowledgeService(store)

			got, err := svc.Reindex(context.Background())
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				if !strings.Contains(err.Error(), "embedding API unavailable") {
					t.Fatalf("expected the error to carry the store failure, got %q", err.Error())
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Reindex = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRememberKnowledgePracticeKind(t *testing.T) {
	tests := []struct {
		name        string
		input       knowledge.RememberKnowledgeInput
		wantErr     bool
		errContains string
		wantStored  bool
		wantUpdated bool
	}{
		{
			name: "valid practice stored successfully",
			input: knowledge.RememberKnowledgeInput{
				Query:     "error handling in go",
				Title:     "Always check errors",
				Content:   "Check every error return value.",
				SourceURL: "https://go.dev/blog/go1.7",
				Kind:      "practice",
			},
			wantErr:    false,
			wantStored: true,
		},
		{
			name: "practice with empty kind defaults to gotcha",
			input: knowledge.RememberKnowledgeInput{
				Query:     "goroutine leak",
				Title:     "Fix goroutine leaks",
				Content:   "Always read channel or provide buffer",
				SourceURL: "https://go.dev/blog/pipelines",
			},
			wantErr:    false,
			wantStored: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			svc := knowledge.NewKnowledgeService(store)

			res, err := svc.RememberKnowledge(context.Background(), tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error containing %q, got %q", tc.errContains, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.input.Kind == "practice" {
				if res.Category != "practice" {
					t.Errorf("expected Category=practice, got %q", res.Category)
				}
				if !res.Stored {
					t.Errorf("expected Stored=true")
				}
				// Check the practice was stored
				if len(store.pactices) != 1 {
					t.Errorf("expected 1 practice stored, got %d", len(store.pactices))
				}
				for id, p := range store.pactices {
					if !strings.HasPrefix(id, "practice:custom:") {
						t.Errorf("practice ID should start with 'practice:custom:', got %q", id)
					}
					if p.State != "unverified" {
						t.Errorf("practice state = %q, want 'unverified'", p.State)
					}
					if p.Schema != project.SchemaPractice {
						t.Errorf("practice schema = %q, want %q", p.Schema, project.SchemaPractice)
					}
				}
			}
		})
	}
}

func TestRememberKnowledgePracticeIdempotency(t *testing.T) {
	store := newFakeStore()
	svc := knowledge.NewKnowledgeService(store)

	input := knowledge.RememberKnowledgeInput{
		Query:     "error handling",
		Title:     "Check errors",
		Content:   "Always check error return values.",
		SourceURL: "https://go.dev/blog/go1.7",
		Kind:      "practice",
	}

	res1, err := svc.RememberKnowledge(context.Background(), input)
	if err != nil {
		t.Fatalf("first save failed: %v", err)
	}
	if !res1.Stored {
		t.Errorf("expected Stored=true on first save")
	}
	if res1.Updated {
		t.Errorf("expected Updated=false on first save")
	}

	// Second save with same content should be a no-op
	res2, err := svc.RememberKnowledge(context.Background(), input)
	if err != nil {
		t.Fatalf("second save failed: %v", err)
	}
	if res2.Stored {
		t.Errorf("expected Stored=false on idempotent save")
	}
	if res2.Updated {
		t.Errorf("expected Updated=false on idempotent save")
	}
}
