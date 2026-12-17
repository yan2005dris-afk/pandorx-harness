package main

import (
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// requireParentOrchestrator keeps the local name of the shared use-case
// check. The check lives in run_flow so the CLI adapters that own commands
// (lineage review, run --plan-decision) run exactly the same rule as the
// commands in this package.
//
// It is a coherence guardrail, not a security boundary: the operating-system
// account is the boundary (ADR 0032) and the delegated role is a cooperative
// environment hint. See run_flow.RequireParentOrchestrator.
func requireParentOrchestrator(command string) error {
	return run_flow.RequireParentOrchestrator(command)
}
