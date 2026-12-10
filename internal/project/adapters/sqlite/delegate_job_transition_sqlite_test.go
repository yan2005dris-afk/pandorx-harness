package sqlite_test

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestResolveSuspendedJobAppliesAllowedTransitions(t *testing.T) {
	for _, from := range []project.DelegateJobState{project.DelegateJobNeedsInput, project.DelegateJobAwaitingReviewApproval} {
		for _, awaitingReview := range []bool{false, true} {
			name := string(from) + "-done"
			if awaitingReview {
				name = string(from) + "-awaiting-review"
			}
			t.Run(name, func(t *testing.T) {
				repo, _ := newTestDelegateRepo(t)
				id := "resolve-" + name
				createSuspendedJobForResolution(t, repo, id, from)

				if err := repo.ResolveSuspendedJob(t.Context(), id, "resolved-lineage", "resolved-step", "resolved output", awaitingReview); err != nil {
					t.Fatalf("resolve suspended job: %v", err)
				}
				got, err := repo.Get(t.Context(), id)
				if err != nil {
					t.Fatalf("get resolved job: %v", err)
				}
				wantState := project.DelegateJobDone
				if awaitingReview {
					wantState = project.DelegateJobAwaitingReviewApproval
				}
				if got.State != string(wantState) || got.LineageID != "resolved-lineage" || got.StepID != "resolved-step" || got.Output != "resolved output" {
					t.Fatalf("resolved job = %+v", got)
				}
				if awaitingReview != got.FinishedAt.IsZero() {
					t.Fatalf("finished_at %v inconsistent with awaiting_review=%t", got.FinishedAt, awaitingReview)
				}
				if got.ClaimedBy != "" || !got.LeaseExpiresAt.IsZero() {
					t.Fatalf("resolved job retained a lease: %+v", got)
				}
			})
		}
	}
}

func TestResolveSuspendedJobRejectsOtherStatesWithoutMutation(t *testing.T) {
	for _, state := range []project.DelegateJobState{
		project.DelegateJobQueued,
		project.DelegateJobRunning,
		project.DelegateJobDone,
		project.DelegateJobFailed,
		project.DelegateJobExpired,
		project.DelegateJobSkipped,
	} {
		t.Run(string(state), func(t *testing.T) {
			db, _ := openTwoConnections(t)
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			id := "resolve-ineligible-" + string(state)
			enqueueJob(t, repo, id)
			if state != project.DelegateJobQueued {
				claimed, err := repo.Claim(t.Context(), "worker", time.Minute)
				if err != nil {
					t.Fatalf("claim: %v", err)
				}
				switch state {
				case project.DelegateJobRunning:
				case project.DelegateJobDone:
					err = repo.Complete(t.Context(), leaseOf(claimed), "lineage", "step", "output", time.Now().UTC())
				case project.DelegateJobFailed:
					err = repo.Fail(t.Context(), leaseOf(claimed), "failure", time.Now().UTC())
				case project.DelegateJobExpired:
					err = repo.ExpireClaimed(t.Context(), leaseOf(claimed), "expired", time.Now().UTC())
				case project.DelegateJobSkipped:
					err = repo.Skip(t.Context(), leaseOf(claimed), "skipped", time.Now().UTC())
				}
				if err != nil {
					t.Fatalf("set up %s state: %v", state, err)
				}
			}

			before, err := repo.Get(t.Context(), id)
			if err != nil {
				t.Fatalf("get before: %v", err)
			}
			err = repo.ResolveSuspendedJob(t.Context(), id, "new-lineage", "new-step", "new output", false)
			if !errors.Is(err, delegate_jobs.ErrNotFound) {
				t.Fatalf("resolve %s job = %v, want ErrNotFound", state, err)
			}
			after, err := repo.Get(t.Context(), id)
			if err != nil {
				t.Fatalf("get after: %v", err)
			}
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("rejected resolution changed job in state %s:\nbefore: %+v\nafter:  %+v", state, before, after)
			}
		})
	}
}

func TestResumeWithAnswerAndResolveSuspendedJobRaceHasOneWinner(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	const id = "resolve-resume-race"
	createSuspendedJobForResolution(t, repoA, id, project.DelegateJobNeedsInput)

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, run := range []func() error{
		func() error { return repoA.ResumeWithAnswer(t.Context(), id, "human answer") },
		func() error {
			return repoB.ResolveSuspendedJob(t.Context(), id, "resolved-lineage", "resolved-step", "resolved output", false)
		},
	} {
		wg.Add(1)
		go func(run func() error) {
			defer wg.Done()
			<-start
			results <- run()
		}(run)
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, delegate_jobs.ErrNotFound) {
			t.Fatalf("unexpected transition error: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("successful transitions = %d, want exactly one", winners)
	}
	got, err := repoA.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("get raced job: %v", err)
	}
	switch got.State {
	case string(project.DelegateJobQueued):
		if got.UserAnswer != "human answer" || got.LineageID != "lineage" || got.Output != "" {
			t.Fatalf("human answer result overwritten: %+v", got)
		}
	case string(project.DelegateJobDone):
		if got.UserAnswer != "" || got.LineageID != "resolved-lineage" || got.Output != "resolved output" {
			t.Fatalf("administrative resolution result overwritten: %+v", got)
		}
	default:
		t.Fatalf("raced job state = %q, want queued or done", got.State)
	}
}

func createSuspendedJobForResolution(t *testing.T, repo delegate_jobs.JobRepository, id string, state project.DelegateJobState) {
	t.Helper()
	if err := repo.Enqueue(t.Context(), &project.DelegateJob{ID: id, Role: "implementer", Task: "resolve suspended job"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := repo.Claim(t.Context(), "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	switch state {
	case project.DelegateJobNeedsInput:
		err = repo.PauseNeedsInput(t.Context(), leaseOf(claimed), "Which option?", "lineage", "step")
	case project.DelegateJobAwaitingReviewApproval:
		err = repo.PauseAwaitingReview(t.Context(), leaseOf(claimed), "lineage", "step", "review output")
	default:
		t.Fatalf("unsupported suspended state %q", state)
	}
	if err != nil {
		t.Fatalf("pause in %s: %v", state, err)
	}
}
