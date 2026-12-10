package main

import (
	"fmt"
	"os"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func requireParentOrchestrator(command string) error {
	if role := os.Getenv(run_flow.DelegatedRoleEnv); role != "" {
		return fmt.Errorf("pandorx %s: delegated role %q cannot run this command; send any request for additional work to the parent orchestrator", command, role)
	}
	return nil
}
