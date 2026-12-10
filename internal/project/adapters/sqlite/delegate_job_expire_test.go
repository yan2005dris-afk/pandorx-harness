package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestExpireOnlyQueuedJobs(t *testing.T) {
	db, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	finishedAt := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	previousFinishedAt := finishedAt.Add(-time.Hour)

	states := []string{
		string(project.DelegateJobQueued),
		string(project.DelegateJobRunning),
		string(project.DelegateJobNeedsInput),
		string(project.DelegateJobAwaitingReviewApproval),
		string(project.DelegateJobDone),
		string(project.DelegateJobFailed),
		string(project.DelegateJobExpired),
		string(project.DelegateJobSkipped),
		"unexpected",
	}
	for _, state := range states {
		t.Run(state, func(t *testing.T) {
			id := "expire-state-" + state
			if err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: "test"}); err != nil {
				t.Fatalf("enqueue: %v", err)
			}
			if _, err := db.DB.ExecContext(ctx, `UPDATE delegation_jobs
				SET state = ?, error = ?, finished_at = ?, user_answer = ? WHERE id = ?`,
				state, "existing reason", previousFinishedAt, "preserve this answer", id); err != nil {
				t.Fatalf("set initial state: %v", err)
			}

			before, err := repo.Get(ctx, id)
			if err != nil {
				t.Fatalf("get before: %v", err)
			}
			err = repo.Expire(ctx, id, "administrative expiration", finishedAt)
			if state == string(project.DelegateJobQueued) {
				if err != nil {
					t.Fatalf("expire queued job: %v", err)
				}
				after, err := repo.Get(ctx, id)
				if err != nil {
					t.Fatalf("get expired job: %v", err)
				}
				if after.State != string(project.DelegateJobExpired) || after.Error != "administrative expiration" || !after.FinishedAt.Equal(finishedAt) {
					t.Fatalf("expired job = state %q, reason %q, finished_at %v", after.State, after.Error, after.FinishedAt)
				}
				if after.UserAnswer != before.UserAnswer {
					t.Fatalf("expiration changed user answer from %q to %q", before.UserAnswer, after.UserAnswer)
				}
				return
			}
			if !errors.Is(err, delegate_jobs.ErrNotFound) {
				t.Fatalf("expire state %q = %v, want ErrNotFound", state, err)
			}
			after, err := repo.Get(ctx, id)
			if err != nil {
				t.Fatalf("get unchanged job: %v", err)
			}
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("expire changed job in state %q:\nbefore: %+v\nafter:  %+v", state, before, after)
			}
		})
	}

	if err := repo.Expire(ctx, "missing-job", "not found", finishedAt); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("expire missing job = %v, want ErrNotFound", err)
	}
}

func TestExpireRequeuedJob(t *testing.T) {
	db, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "expire-requeued")

	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), "Which option?", "lineage", "step"); err != nil {
		t.Fatalf("pause for input: %v", err)
	}
	if err := repo.ResumeWithAnswer(ctx, claimed.ID, "SQLite"); err != nil {
		t.Fatalf("resume with answer: %v", err)
	}

	finishedAt := time.Now().UTC()
	if err := repo.Expire(ctx, claimed.ID, "expired after requeue", finishedAt); err != nil {
		t.Fatalf("expire requeued job: %v", err)
	}
	got, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if got.State != string(project.DelegateJobExpired) || got.Error != "expired after requeue" || !got.FinishedAt.Equal(finishedAt) || got.UserAnswer != "SQLite" {
		t.Fatalf("requeued job after expiration = %+v", got)
	}
}

func TestExpireQueuedJobNormalizesZeroFinishedAt(t *testing.T) {
	db, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "expire-zero-finished-at")
	before := time.Now().UTC()

	if err := repo.Expire(ctx, "expire-zero-finished-at", "expired", time.Time{}); err != nil {
		t.Fatalf("expire with zero finished_at: %v", err)
	}
	got, err := repo.Get(ctx, "expire-zero-finished-at")
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if got.State != string(project.DelegateJobExpired) || got.FinishedAt.IsZero() || got.FinishedAt.Before(before) || got.FinishedAt.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("expired job finished_at = %v, want current UTC time", got.FinishedAt)
	}
}

func TestExpireAndClaimRaceOnRequeuedJob(t *testing.T) {
	for i := 0; i < 10; i++ {
		t.Run(fmt.Sprintf("iteration-%d", i), func(t *testing.T) {
			first, second := openTwoConnections(t)
			repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
			repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			id := "expire-claim-race"
			enqueueJob(t, repoA, id)
			initial, err := repoA.Claim(ctx, "initial-worker", time.Minute)
			if err != nil {
				t.Fatalf("initial claim: %v", err)
			}
			if err := repoA.PauseNeedsInput(ctx, leaseOf(initial), "Question?", "lineage", "step"); err != nil {
				t.Fatalf("pause: %v", err)
			}
			if err := repoA.ResumeWithAnswer(ctx, id, "answer"); err != nil {
				t.Fatalf("requeue: %v", err)
			}

			start := make(chan struct{})
			ready := make(chan struct{}, 2)
			type claimResult struct {
				job *project.DelegateJob
				err error
			}
			claimDone := make(chan claimResult, 1)
			expireDone := make(chan error, 1)
			go func() {
				ready <- struct{}{}
				<-start
				job, err := repoA.Claim(ctx, "racing-worker", time.Minute)
				claimDone <- claimResult{job: job, err: err}
			}()
			go func() {
				ready <- struct{}{}
				<-start
				expireDone <- repoB.Expire(ctx, id, "race expiration", time.Now().UTC())
			}()
			<-ready
			<-ready
			close(start)

			claim := <-claimDone
			expireErr := <-expireDone
			got, err := repoA.Get(ctx, id)
			if err != nil {
				t.Fatalf("get after race: %v", err)
			}
			switch {
			case expireErr == nil:
				if !errors.Is(claim.err, delegate_jobs.ErrNoQueuedJob) || claim.job != nil {
					t.Fatalf("expire won but claim returned job=%+v err=%v", claim.job, claim.err)
				}
				if got.State != string(project.DelegateJobExpired) || got.Error != "race expiration" {
					t.Fatalf("job after expiration wins race = state %q reason %q", got.State, got.Error)
				}
			case errors.Is(expireErr, delegate_jobs.ErrNotFound):
				if claim.err != nil || claim.job == nil {
					t.Fatalf("claim won but claim returned job=%+v err=%v", claim.job, claim.err)
				}
				if got.State != string(project.DelegateJobRunning) || got.ClaimedBy != "racing-worker" {
					t.Fatalf("job after claim wins race = state %q owner %q", got.State, got.ClaimedBy)
				}
			default:
				t.Fatalf("unexpected expire result: %v", expireErr)
			}
		})
	}
}
