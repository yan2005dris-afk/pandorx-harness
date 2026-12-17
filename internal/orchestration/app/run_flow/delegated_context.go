package run_flow

import (
	"context"
	"fmt"
	"os"
)

// DelegatedRoleEnv identifies a Pandorx CLI provider running a delegated role.
const DelegatedRoleEnv = "PANDORX_DELEGATED_ROLE"

// RequireParentOrchestrator is the shared check at the edge of a use case
// that creates work, decides a checkpoint or writes an authorization.
//
// It is a coherence guardrail, not a security boundary. The real boundary is
// the operating-system account (ADR 0032): any process of the same account
// can unset PANDORX_DELEGATED_ROLE, so this check stops an agent that plays
// by the rules, not a hostile one. What it buys is that every entry to the
// same use case refuses a delegated role the same way, instead of the guard
// depending on which command happened to remember it.
func RequireParentOrchestrator(command string) error {
	if role := os.Getenv(DelegatedRoleEnv); role != "" {
		return fmt.Errorf("pandorx %s: delegated role %q cannot run this command; send any request for additional work to the parent orchestrator", command, role)
	}
	return nil
}

type delegatedRoleKey struct{}

func withDelegatedRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, delegatedRoleKey{}, role)
}

// DelegatedRoleFrom returns the role assigned by the harness to this invocation.
func DelegatedRoleFrom(ctx context.Context) string {
	role, _ := ctx.Value(delegatedRoleKey{}).(string)
	return role
}
