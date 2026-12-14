package main

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestDelegatedRolesCannotCreateWork(t *testing.T) {
	for _, role := range []string{"implementer", "reviewer", "orchestrator"} {
		t.Run(role, func(t *testing.T) {
			t.Setenv(run_flow.DelegatedRoleEnv, role)
			for _, args := range [][]string{
				{"delegate", "--role", "implementer", "--task", "nested work", "--background"},
				{"worker", "--once"},
				{"job", "stdio"},
			} {
				_, err := executeCapability(t, args...)
				if err == nil || !strings.Contains(err.Error(), "delegated role \""+role+"\" cannot run this command") {
					t.Fatalf("%v: expected delegated role rejection, got %v", args, err)
				}
			}
		})
	}
}
