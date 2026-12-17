package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestUseCaseEntriesRejectDelegatedRolesTheSameWay covers A40.2: every entry
// to a guarded use case runs the same check, so a delegated role is refused
// with the same message whether it takes the protected entry (review
// approve, job children) or the one that used to be unprotected (review
// rerun, run --plan-decision, the policy writes, job pr-published).
func TestUseCaseEntriesRejectDelegatedRolesTheSameWay(t *testing.T) {
	entries := map[string][]string{
		"review approve":         {"review", "approve", "lin-1"},
		"review reject":          {"review", "reject", "lin-1"},
		"review request-changes": {"review", "request-changes", "lin-1", "--feedback", "fix it"},
		"review rerun":           {"review", "rerun", "lin-1", "--db", filepath.Join(t.TempDir(), "lineage.db")},
		"lineage review (alias)": {"lineage", "review", "lin-1", "--db", filepath.Join(t.TempDir(), "lineage.db")},
		"run --plan-decision":    {"run", "--plan-decision", "approve"},
		"delegation allow":       {"delegation", "allow"},
		"delegation deny":        {"delegation", "deny"},
		"native-overflow allow":  {"delegation", "native-overflow", "allow", "--reason", "saturated"},
		"native-overflow revoke": {"delegation", "native-overflow", "revoke", "--reason", "free"},
		"job children":           {"job", "children", "job-1"},
		"job pr-published":       {"job", "pr-published", "--group", "g-1", "--repo", "owner/repo", "--number", "1", "--sha", "abc"},
	}
	for name, args := range entries {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Chdir(t.TempDir())

			t.Setenv(run_flow.DelegatedRoleEnv, "implementer")
			_, err := executeCapability(t, args...)
			if err == nil || !strings.Contains(err.Error(), `delegated role "implementer" cannot run this command`) {
				t.Fatalf("%v: expected the shared delegated-role rejection, got %v", args, err)
			}

			// The same entry without a delegated role is not refused by the
			// guard: it proceeds to its own validation.
			t.Setenv(run_flow.DelegatedRoleEnv, "")
			_, err = executeCapability(t, args...)
			if err != nil && strings.Contains(err.Error(), "delegated role") {
				t.Fatalf("%v: the guard fired without a delegated role: %v", args, err)
			}
		})
	}
}

// TestAutoReviewNeedsAnExplicitMachineDecision covers the checkpoint: the
// flag that removes the human review only works when the machine policy says
// so, and the project cannot grant it.
func TestAutoReviewNeedsAnExplicitMachineDecision(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := t.TempDir()
	t.Chdir(work)

	if err := requireAutoReviewAuthorization(work); err == nil {
		t.Fatal("auto-review was authorized without any policy")
	}

	machinePath := filepath.Join(home, ".pandorx", "delegation.json")
	machine := govfs.NewDelegationPolicyStoreFS(machinePath)
	if err := machine.Save(governance.DelegationPolicy{Allowed: true, Reason: "trusted"}); err != nil {
		t.Fatal(err)
	}
	if err := requireAutoReviewAuthorization(work); err == nil {
		t.Fatal("auto-review was authorized by a machine policy that did not decide it")
	}

	project := govfs.NewDelegationPolicyStoreFS(govfs.ProjectDelegationPolicyPath(work))
	if err := project.Save(governance.DelegationPolicy{Allowed: true, AutoReview: true}); err != nil {
		t.Fatal(err)
	}
	if err := requireAutoReviewAuthorization(work); err == nil {
		t.Fatal("the project policy lifted the human review checkpoint")
	}

	if err := machine.Save(governance.DelegationPolicy{Allowed: true, AutoReview: true, Reason: "review runs automatically"}); err != nil {
		t.Fatal(err)
	}
	if err := requireAutoReviewAuthorization(work); err != nil {
		t.Fatalf("the explicit machine decision did not authorize auto-review: %v", err)
	}
}

// TestAutoReviewFlagIsMachineScoped covers the write side: --auto-review only
// belongs to the machine policy.
func TestAutoReviewFlagIsMachineScoped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--auto-review"); err == nil || !strings.Contains(err.Error(), "--global") {
		t.Fatalf("a project write accepted --auto-review: %v", err)
	}
	if _, err := os.Stat(govfs.ProjectDelegationPolicyPath(work)); !os.IsNotExist(err) {
		t.Fatalf("the refused project write still wrote the policy: %v", err)
	}

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--auto-review", "--reason", "review runs automatically"); err != nil {
		t.Fatalf("allow --global --auto-review: %v", err)
	}
	if err := requireAutoReviewAuthorization(work); err != nil {
		t.Fatalf("the written machine decision was not read back: %v", err)
	}
}
