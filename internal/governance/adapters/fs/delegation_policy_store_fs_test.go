package fs_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestThePolicyStoreReadsAndWritesThePolicy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "delegation.json")
	store := fs.NewDelegationPolicyStoreFS(path)

	policy, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if policy != nil {
		t.Fatalf("the absent policy is %+v, want nothing", policy)
	}

	if err := store.Save(governance.DelegationPolicy{Allowed: true, Reason: "because"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	policy, err = store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if policy == nil || !policy.Allowed || policy.Reason != "because" {
		t.Fatalf("the policy is %+v, want the one that was written", policy)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("the policy file mode = %o, want 600", perm)
	}
}

func TestThePolicyStoreRefusesABrokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "delegation.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := fs.NewDelegationPolicyStoreFS(path)
	if _, err := store.Load(); err == nil {
		t.Fatal("expected the broken policy to be refused")
	}
}

func TestTheAuthorizerMergesTheTwoScopes(t *testing.T) {
	dir := t.TempDir()
	machine := fs.NewDelegationPolicyStoreFS(filepath.Join(dir, "machine.json"))
	project := fs.NewDelegationPolicyStoreFS(filepath.Join(dir, "project.json"))
	authorizer := fs.NewDelegationAuthorizerFS(machine, project)

	allowed, err := authorizer.DelegationAllowed(context.Background())
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	if allowed {
		t.Error("the delegation is allowed without any policy, want denied")
	}

	if err := machine.Save(governance.DelegationPolicy{Allowed: true, Reason: "the machine trusts it"}); err != nil {
		t.Fatalf("save the machine policy: %v", err)
	}
	allowed, err = authorizer.DelegationAllowed(context.Background())
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	if !allowed {
		t.Error("the machine policy does not authorize the delegation")
	}

	if err := project.Save(governance.DelegationPolicy{Allowed: false, Reason: "not in this project"}); err != nil {
		t.Fatalf("save the project policy: %v", err)
	}
	allowed, err = authorizer.DelegationAllowed(context.Background())
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	if allowed {
		t.Error("the project refusal does not deny the delegation")
	}
}
