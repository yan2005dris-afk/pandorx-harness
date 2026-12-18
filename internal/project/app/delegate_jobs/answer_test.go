package delegate_jobs_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type recordingAnswerStore struct {
	job      *project.DelegateJob
	getErr   error
	applyErr error
	answer   string
	detail   project.CheckpointAnswerDetail
	applied  int
}

func (s *recordingAnswerStore) Get(context.Context, string) (*project.DelegateJob, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.job, nil
}

func (s *recordingAnswerStore) AnswerInputCheckpoint(_ context.Context, _ *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error {
	s.applied++
	s.answer, s.detail = answer, detail
	return s.applyErr
}

func pausedQuestionJob() *project.DelegateJob {
	return &project.DelegateJob{
		ID: "job-1", State: string(project.DelegateJobNeedsInput), StepID: "step-1",
		Question: "Which storage?", Options: []sdomain.QuestionOption{{Label: "SQLite"}, {Label: "Postgres", Recommended: true}},
	}
}

func TestAnswerCheckpointConvergesEverySurfaceOnOneIdentity(t *testing.T) {
	job := pausedQuestionJob()
	identity, err := project.InputCheckpointIdentityOf(*job)
	if err != nil {
		t.Fatalf("derive identity: %v", err)
	}
	for _, surface := range []project.AnswerSurface{
		project.AnswerSurfaceCLI, project.AnswerSurfaceStdio, project.AnswerSurfaceBroker, project.AnswerSurfaceTool,
	} {
		store := &recordingAnswerStore{job: job}
		err := delegate_jobs.AnswerCheckpoint(t.Context(), store, delegate_jobs.AnswerInput{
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
		if store.detail.Surface != surface || store.detail.AnsweredBy != "tester" || store.detail.AnswerDigest == "" {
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
		job  *project.DelegateJob
		in   delegate_jobs.AnswerInput
		want error
	}{
		{"options require a selection", pausedQuestionJob(), delegate_jobs.AnswerInput{JobID: "job-1", Answer: "SQLite"}, delegate_jobs.ErrInvalidCheckpointAnswer},
		{"empty answer", &project.DelegateJob{ID: "job-1", State: "needs_input", Question: "Explain?"}, delegate_jobs.AnswerInput{JobID: "job-1"}, delegate_jobs.ErrInvalidCheckpointAnswer},
		{"answered job", &project.DelegateJob{ID: "job-1", State: "queued", Question: "Explain?"}, delegate_jobs.AnswerInput{JobID: "job-1", Answer: "x"}, delegate_jobs.ErrCheckpointObsolete},
		{"child batch", &project.DelegateJob{ID: "job-1", State: "needs_input", Question: project.ChildDelegationPrefix + `{}`}, delegate_jobs.AnswerInput{JobID: "job-1", Answer: "x"}, delegate_jobs.ErrCheckpointChildBatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &recordingAnswerStore{job: tc.job}
			err := delegate_jobs.AnswerCheckpoint(context.Background(), store, tc.in, "tester")
			if !errors.Is(err, tc.want) || store.applied != 0 {
				t.Fatalf("error = %v after %d applies, want %v", err, store.applied, tc.want)
			}
		})
	}
}
