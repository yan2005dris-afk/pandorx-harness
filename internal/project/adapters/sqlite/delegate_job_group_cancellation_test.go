package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func enqueueGroupJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, groupID, id string) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, GroupID: groupID, Role: "implementer", Provider: "mock", Model: "m", TicketID: id, Task: "task " + id,
	}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
}

func groupMemberByID(t *testing.T, result delegate_jobs.GroupCancellation, id string) delegate_jobs.GroupCancellationMember {
	t.Helper()
	for _, member := range result.Members {
		if member.JobID == id {
			return member
		}
	}
	t.Fatalf("member %s missing from %+v", id, result.Members)
	return delegate_jobs.GroupCancellationMember{}
}

func assertGroupOutcomes(t *testing.T, result delegate_jobs.GroupCancellation, want map[string]delegate_jobs.GroupCancellationMemberOutcome) {
	t.Helper()
	if len(result.Members) != len(want) {
		t.Fatalf("group %s reported %d members, want %d: %+v", result.GroupID, len(result.Members), len(want), result)
	}
	for id, outcome := range want {
		if got := groupMemberByID(t, result, id); got.Outcome != outcome {
			t.Fatalf("member %s outcome = %s, want %s (result %+v)", id, got.Outcome, outcome, result)
		}
	}
}

func TestGroupCancellationAppliesPerMemberAndIsIdempotent(t *testing.T) {
	_, repo := newCancellationRepo(t)
	ctx := context.Background()
	group := "group-mixed"
	// Claim takes the first queued member, so this order prepares exactly one
	// member per lifecycle state and leaves g-queued untouched.
	for _, id := range []string{"g-running", "g-paused", "g-done", "g-cancelling", "g-queued"} {
		enqueueGroupJob(t, repo, group, id)
	}
	running, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if running.ID != "g-running" {
		t.Fatalf("claimed %s, want g-running", running.ID)
	}
	paused, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(paused), "question", "lineage", "step"); err != nil {
		t.Fatal(err)
	}
	done, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, leaseOf(done), "lineage", "step", "output", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	cancelling, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RequestCancellation(ctx, cancelling.ID, ""); err != nil {
		t.Fatal(err)
	}

	reason := "human_requested: maintenance"
	result, err := repo.RequestGroupCancellation(ctx, group, reason)
	if err != nil {
		t.Fatalf("group cancellation: %v", err)
	}
	if result.GroupID != group || result.Changed != 3 {
		t.Fatalf("group result = %+v, want 3 changed", result)
	}
	assertGroupOutcomes(t, result, map[string]delegate_jobs.GroupCancellationMemberOutcome{
		"g-running":    delegate_jobs.GroupMemberCancelling,
		"g-paused":     delegate_jobs.GroupMemberCancelled,
		"g-done":       delegate_jobs.GroupMemberSkippedTerminal,
		"g-cancelling": delegate_jobs.GroupMemberAlreadyCancelling,
		"g-queued":     delegate_jobs.GroupMemberCancelled,
	})

	stored, err := repo.Get(ctx, "g-queued")
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
		stored.CancelReason != reason || stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("cancelled queued member = %+v, %v", stored, err)
	}
	stored, err = repo.Get(ctx, "g-running")
	if err != nil || stored.State != string(project.DelegateJobCancelling) || stored.CancelReason != reason {
		t.Fatalf("requested running member = %+v, %v", stored, err)
	}
	stored, err = repo.Get(ctx, "g-paused")
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
		stored.CancelReason != reason || stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("cancelled paused member = %+v, %v", stored, err)
	}
	if stored, err := repo.Get(ctx, "g-done"); err != nil || project.DelegateJobState(stored.State) != project.DelegateJobDone || stored.CancelReason != "" {
		t.Fatalf("terminal member = %+v, %v", stored, err)
	}
	// The member already cancelling keeps the motive from its first request.
	if stored, err := repo.Get(ctx, "g-cancelling"); err != nil || stored.CancelReason != "" {
		t.Fatalf("already cancelling member = %+v, %v", stored, err)
	}

	repeated, err := repo.RequestGroupCancellation(ctx, group, "human_requested: later")
	if err != nil {
		t.Fatalf("repeated group cancellation: %v", err)
	}
	if repeated.Changed != 0 {
		t.Fatalf("repeated group cancellation changed %d members: %+v", repeated.Changed, repeated)
	}
	assertGroupOutcomes(t, repeated, map[string]delegate_jobs.GroupCancellationMemberOutcome{
		"g-running":    delegate_jobs.GroupMemberAlreadyCancelling,
		"g-paused":     delegate_jobs.GroupMemberAlreadyCancelled,
		"g-done":       delegate_jobs.GroupMemberSkippedTerminal,
		"g-cancelling": delegate_jobs.GroupMemberAlreadyCancelling,
		"g-queued":     delegate_jobs.GroupMemberAlreadyCancelled,
	})
	for id, want := range map[string]string{"g-queued": reason, "g-running": reason, "g-paused": reason} {
		stored, err := repo.Get(ctx, id)
		if err != nil || stored.CancelReason != want {
			t.Fatalf("repeated cancellation overwrote %s motive: %+v, %v", id, stored, err)
		}
	}
	for id, want := range map[string]int{
		"g-queued": 1, "g-running": 1, "g-cancelling": 1, "g-paused": 1, "g-done": 0,
	} {
		assertCancellationCause(t, repo, id, project.JobEventCauseCancellationRequested, want)
	}

	if _, err := repo.RequestGroupCancellation(ctx, "missing-group", ""); !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
		t.Fatalf("unknown group error = %v, want ErrGroupNotFound", err)
	}
}

func TestGroupCancellationReportsUnleasedRunningMember(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueGroupJob(t, repo, "group-unleased", "g-unleased")
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE delegation_jobs SET lease_expires_at = ? WHERE id = ?`,
		time.Now().UTC().Add(-time.Minute), claimed.ID); err != nil {
		t.Fatal(err)
	}
	result, err := repo.RequestGroupCancellation(ctx, "group-unleased", "")
	if err != nil {
		t.Fatalf("group cancellation: %v", err)
	}
	if member := groupMemberByID(t, result, claimed.ID); member.Outcome != delegate_jobs.GroupMemberNotCancelable || member.Changed || result.Changed != 0 {
		t.Fatalf("unleased member = %+v, aggregate changed %d", member, result.Changed)
	}
	if stored, err := repo.Get(ctx, claimed.ID); err != nil || stored.State != string(project.DelegateJobRunning) {
		t.Fatalf("unleased member mutated = %+v, %v", stored, err)
	}
	assertCancellationCause(t, repo, claimed.ID, project.JobEventCauseCancellationRequested, 0)
}

func TestGroupCancellationIsIdempotentAcrossConnections(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	for _, id := range []string{"cross-a", "cross-b"} {
		enqueueGroupJob(t, repoA, "group-cross", id)
	}
	reason := "human_requested: incident 7"
	if result, err := repoA.RequestGroupCancellation(ctx, "group-cross", reason); err != nil || result.Changed != 2 {
		t.Fatalf("first group cancellation = %+v, %v", result, err)
	}
	if result, err := repoB.RequestGroupCancellation(ctx, "group-cross", "human_requested: repeated"); err != nil || result.Changed != 0 {
		t.Fatalf("second group cancellation = %+v, %v", result, err)
	}
	for _, id := range []string{"cross-a", "cross-b"} {
		stored, err := repoB.Get(ctx, id)
		if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.CancelReason != reason {
			t.Fatalf("member %s across connections = %+v, %v", id, stored, err)
		}
		assertCancellationCause(t, repoB, id, project.JobEventCauseCancellationRequested, 1)
	}
}
