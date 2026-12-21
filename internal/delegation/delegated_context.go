package delegation

import (
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"os"
)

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
	if role := os.Getenv(runner.DelegatedRoleEnv); role != "" {
		return fmt.Errorf("pandorx %s: delegated role %q cannot run this command; send any request for additional work to the parent orchestrator", command, role)
	}
	return nil
}
