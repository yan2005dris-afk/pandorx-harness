package domain

import "testing"

func TestExecutionRunCanonicalRequestHash(t *testing.T) {
	run := ExecutionRun{
		ID:   "run_abc",
		Task: FrozenTask{Slug: "task-a", Representation: TaskRepresentationSQLite, Revision: 3, Status: "progress", PlanHash: "sha256:plan"},
		Authorization: Authorization{
			Basis: AuthorizationBasisApproval, ApprovalID: "ap_1", Scope: "project", Source: "delegation", Reason: "allowed",
		},
		IdempotencyKey: "key-1", State: RunStateAuthorized,
	}
	first, err := run.CanonicalRequestHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	// Lifecycle fields and the idempotency key are not part of the request.
	other := run
	other.IdempotencyKey, other.State, other.Generation = "key-2", RunStateRunning, 4
	if hash, _ := other.CanonicalRequestHash(); hash != first {
		t.Fatalf("lifecycle fields changed the request hash")
	}
	changed := run
	changed.Task.PlanHash = "sha256:other"
	if hash, _ := changed.CanonicalRequestHash(); hash == first {
		t.Fatalf("a different frozen task kept the hash")
	}
}
