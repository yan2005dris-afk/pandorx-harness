package jobs_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/state"
)

type recordingAnswerStore struct {
	job      *jobs.DelegateJob
	getErr   error
	applyErr error
	answer   string
	detail   jobs.CheckpointAnswerDetail
	applied  int
}

func (s *recordingAnswerStore) Get(context.Context, string) (*jobs.DelegateJob, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.job, nil
}

func (s *recordingAnswerStore) AnswerInputCheckpoint(_ context.Context, _ *jobs.DelegateJob, answer string, detail jobs.CheckpointAnswerDetail) error {
	s.applied++
	s.answer, s.detail = answer, detail
	return s.applyErr
}

func pausedQuestionJob() *jobs.DelegateJob {
	return &jobs.DelegateJob{
		ID: "job-1", State: string(jobs.DelegateJobNeedsInput), StepID: "step-1",
		Question: "Which storage?", Options: []state.QuestionOption{{Label: "SQLite"}, {Label: "Postgres", Recommended: true}},
	}
}

func TestAnswerCheckpointConvergesEverySurfaceOnOneIdentity(t *testing.T) {
	job := pausedQuestionJob()
	identity, err := jobs.InputCheckpointIdentityOf(*job)
	if err != nil {
		t.Fatalf("derive identity: %v", err)
	}
	for _, surface := range []jobs.AnswerSurface{
		jobs.AnswerSurfaceCLI, jobs.AnswerSurfaceStdio, jobs.AnswerSurfaceBroker, jobs.AnswerSurfaceTool,
	} {
		store := &recordingAnswerStore{job: job}
		err := jobs.AnswerCheckpoint(t.Context(), store, jobs.AnswerInput{
			JobID: job.ID, Selections: []string{"Postgres"}, Surface: surface,
		}, "tester")
		if err != nil {
			t.Fatalf("surface %s: answer: %v", surface, err)
		}
		if store.answer != `["Postgres"]` {
			t.Fatalf("surface %s: answer = %q, want the canonical selection", surface, store.answer)
		}
		if store.detail.CheckpointID != identity.CheckpointID() {
			t.Fatalf("surface %s: detail checkpoint = %q, want %q", surface, store.detail.CheckpointID, identity.CheckpointID())
		}
		if store.detail.Surface != surface || store.detail.AnsweredBy != "tester" || store.detail.AnswerDigest == "" || store.detail.CommandID == "" {
			t.Fatalf("surface %s: detail attribution = %+v", surface, store.detail)
		}
		if strings.Contains(store.detail.JSON(), "Postgres") {
			t.Fatalf("surface %s: detail copied the answer text: %s", surface, store.detail.JSON())
		}
	}
}

func TestAnswerCheckpointValidatesTheTypedQuestion(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  *jobs.DelegateJob
		in   jobs.AnswerInput
		want error
	}{
		{"options require a selection", pausedQuestionJob(), jobs.AnswerInput{JobID: "job-1", Answer: "SQLite"}, jobs.ErrInvalidCheckpointAnswer},
		{"empty answer", &jobs.DelegateJob{ID: "job-1", State: "needs_input", Question: "Explain?"}, jobs.AnswerInput{JobID: "job-1"}, jobs.ErrInvalidCheckpointAnswer},
		{"answered job", &jobs.DelegateJob{ID: "job-1", State: "queued", Question: "Explain?"}, jobs.AnswerInput{JobID: "job-1", Answer: "x"}, jobs.ErrCheckpointObsolete},
		{"child batch", &jobs.DelegateJob{ID: "job-1", State: "needs_input", Question: jobs.ChildDelegationPrefix + `{}`}, jobs.AnswerInput{JobID: "job-1", Answer: "x"}, jobs.ErrCheckpointChildBatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &recordingAnswerStore{job: tc.job}
			err := jobs.AnswerCheckpoint(context.Background(), store, tc.in, "tester")
			if !errors.Is(err, tc.want) || store.applied != 0 {
				t.Fatalf("error = %v after %d applies, want %v", err, store.applied, tc.want)
			}
		})
	}
}

func TestAnswerCheckpointDerivesAStableCommandID(t *testing.T) {
	job := pausedQuestionJob()
	apply := func(in jobs.AnswerInput) *recordingAnswerStore {
		t.Helper()
		store := &recordingAnswerStore{job: job}
		if err := jobs.AnswerCheckpoint(t.Context(), store, in, "tester"); err != nil {
			t.Fatalf("answer checkpoint: %v", err)
		}
		return store
	}
	first := apply(jobs.AnswerInput{JobID: job.ID, Selections: []string{"Postgres"}, Surface: jobs.AnswerSurfaceCLI})
	second := apply(jobs.AnswerInput{JobID: job.ID, Selections: []string{"Postgres"}, Surface: jobs.AnswerSurfaceStdio})
	if first.detail.CommandID == "" || first.detail.CommandID != second.detail.CommandID {
		t.Fatalf("derived commands = %q and %q, want one stable non-empty key", first.detail.CommandID, second.detail.CommandID)
	}
	other := apply(jobs.AnswerInput{JobID: job.ID, Selections: []string{"SQLite"}, Surface: jobs.AnswerSurfaceCLI})
	if other.detail.CommandID == first.detail.CommandID {
		t.Fatalf("different answers share command %q", other.detail.CommandID)
	}
	explicit := apply(jobs.AnswerInput{JobID: job.ID, Selections: []string{"Postgres"}, Surface: jobs.AnswerSurfaceCLI, CommandID: "client-key"})
	if explicit.detail.CommandID != "client-key" {
		t.Fatalf("explicit command = %q, want client-key", explicit.detail.CommandID)
	}
}

func TestAnswerCheckpointReachesTheStoreForAnAppliedCommand(t *testing.T) {
	job := pausedQuestionJob()
	job.State = string(jobs.DelegateJobQueued)
	job.AnswerCommandID = "applied"
	store := &recordingAnswerStore{job: job, applyErr: jobs.ErrAlreadyAnswered}
	err := jobs.AnswerCheckpoint(t.Context(), store, jobs.AnswerInput{
		JobID: job.ID, Selections: []string{"Postgres"}, Surface: jobs.AnswerSurfaceCLI, CommandID: "applied",
	}, "tester")
	if !errors.Is(err, jobs.ErrAlreadyAnswered) || store.applied != 1 {
		t.Fatalf("retry = %v after %d applies, want the store replay", err, store.applied)
	}
}
