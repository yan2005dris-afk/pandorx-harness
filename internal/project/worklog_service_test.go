package project

import (
	"context"
	"strings"
	"testing"
)

// stubRepository is an in memory work log.
type stubRepository struct {
	entries []WorkLogEntry
	state   *ProjectState
	seq     uint64
}

func (r *stubRepository) AppendWorkEntry(_ context.Context, entry *WorkLogEntry) (*WorkLogEntry, error) {
	r.seq++
	stored := *entry
	stored.Seq = r.seq
	r.entries = append(r.entries, stored)
	return &stored, nil
}

func (r *stubRepository) LatestWorkEntries(_ context.Context, kind WorkKind, limit int) ([]WorkLogEntry, error) {
	out := []WorkLogEntry{}
	for i := len(r.entries) - 1; i >= 0; i-- {
		entry := r.entries[i]
		if kind != "" && entry.Kind != kind {
			continue
		}
		out = append(out, entry)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (r *stubRepository) LatestOpenEntry(_ context.Context, kind WorkKind) (*WorkLogEntry, error) {
	for i := len(r.entries) - 1; i >= 0; i-- {
		entry := r.entries[i]
		if kind != "" && entry.Kind != kind {
			continue
		}
		if entry.IsOpen() {
			return &entry, nil
		}
	}
	return nil, nil
}

func (r *stubRepository) PutState(_ context.Context, state *ProjectState) error {
	r.state = state
	return nil
}

func (r *stubRepository) GetState(_ context.Context) (*ProjectState, error) {
	return r.state, nil
}

func entry(title string, status WorkStatus) *WorkLogEntry {
	return &WorkLogEntry{
		ID:     "wl_" + title,
		Kind:   WorkKindTask,
		Title:  title,
		Status: status,
	}
}

func TestRecordAppendsAndMovesTheState(t *testing.T) {
	repository := &stubRepository{}
	service := NewWorkLogService(repository)

	stored, err := service.Record(context.Background(), entry("login", WorkStatusInProgress))
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if stored.Seq != 1 {
		t.Fatalf("seq = %d", stored.Seq)
	}
	if repository.state == nil {
		t.Fatal("the state was not created")
	}
	if repository.state.LastWorkSeq != 1 {
		t.Fatalf("last_work_seq = %d", repository.state.LastWorkSeq)
	}
}

func TestRecordKeepsTheExistingState(t *testing.T) {
	repository := &stubRepository{state: &ProjectState{Phase: "implementation"}}
	service := NewWorkLogService(repository)

	if _, err := service.Record(context.Background(), entry("login", WorkStatusDone)); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if repository.state.Phase != "implementation" {
		t.Fatalf("the phase was lost: %q", repository.state.Phase)
	}
}

func TestResumeFindsTheOpenWork(t *testing.T) {
	repository := &stubRepository{}
	service := NewWorkLogService(repository)

	if _, err := service.Record(context.Background(), entry("done work", WorkStatusDone)); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if _, err := service.Record(context.Background(), entry("open work", WorkStatusInProgress)); err != nil {
		t.Fatalf("Record: %v", err)
	}

	resume, err := service.Resume(context.Background(), "", 5)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resume.Open == nil {
		t.Fatal("expected the open work to be found")
	}
	if resume.Open.Title != "open work" {
		t.Fatalf("open = %q", resume.Open.Title)
	}
	if len(resume.Recent) != 2 {
		t.Fatalf("recent = %d entries", len(resume.Recent))
	}
	if resume.Recent[0].Title != "open work" {
		t.Fatalf("the newest entry is not first: %q", resume.Recent[0].Title)
	}
}

func TestResumeContextPutsTheOpenWorkFirst(t *testing.T) {
	repository := &stubRepository{}
	service := NewWorkLogService(repository)

	if _, err := service.Record(context.Background(), &WorkLogEntry{
		ID: "wl_1", Kind: WorkKindTask, Title: "Implement the access token",
		Body: "only the access token was implemented", Status: WorkStatusInProgress,
		Files: []string{"internal/auth/session.go"}, Tags: []string{"auth", "jwt"},
	}); err != nil {
		t.Fatalf("Record: %v", err)
	}

	resume, err := service.Resume(context.Background(), "", 5)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	context := resume.Context()
	if !strings.Contains(context, "Implement the access token") {
		t.Fatalf("the context does not name the work:\n%s", context)
	}
	if !strings.Contains(context, "only the access token was implemented") {
		t.Fatalf("the context does not carry the detail:\n%s", context)
	}
	if !strings.Contains(context, "internal/auth/session.go") {
		t.Fatalf("the context does not carry the files:\n%s", context)
	}
	if !strings.Contains(context, "auth, jwt") {
		t.Fatalf("the context does not carry the tags:\n%s", context)
	}
}

func TestResumeContextIsEmptyWithoutWork(t *testing.T) {
	service := NewWorkLogService(&stubRepository{})
	resume, err := service.Resume(context.Background(), "", 5)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if resume.Context() != "" {
		t.Fatalf("expected an empty context, got:\n%s", resume.Context())
	}
}

func TestServiceRequiresARepository(t *testing.T) {
	service := NewWorkLogService(nil)
	if _, err := service.Record(context.Background(), entry("x", WorkStatusDone)); err == nil {
		t.Fatal("expected a missing repository to be rejected")
	}
	if _, err := service.Resume(context.Background(), "", 5); err == nil {
		t.Fatal("expected a missing repository to be rejected")
	}
}
