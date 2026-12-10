package fs_test

import (
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheAbsentMachineScopeIsTheAbsentMachinePolicy covers the machine whose
// home cannot be resolved: the scope does not exist, and an absent scope is
// an absent policy, not an authorization.
func TestTheAbsentMachineScopeIsTheAbsentMachinePolicy(t *testing.T) {
	dir := t.TempDir()
	absentFile := filepath.Join(dir, "home", ".pandorx", "delegation.json")
	absentScope := (*fs.DelegationPolicyStoreFS)(nil)

	cases := []struct {
		name    string
		project *governance.DelegationPolicy
	}{
		{"the project says nothing", nil},
		{"the project allows it", &governance.DelegationPolicy{Allowed: true, Reason: "yes"}},
		{"the project refuses it", &governance.DelegationPolicy{Allowed: false, Reason: "no"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projectPath := filepath.Join(t.TempDir(), ".pandorx", "delegation.json")
			if tc.project != nil {
				store := fs.NewDelegationPolicyStoreFS(projectPath)
				if err := store.Save(*tc.project); err != nil {
					t.Fatalf("save the project policy: %v", err)
				}
			}

			scopeDecision, err := fs.NewDelegationAuthorizerFS(
				absentScope,
				fs.NewDelegationPolicyStoreFS(projectPath),
			).Decision()
			if err != nil {
				t.Fatalf("decision: %v", err)
			}
			fileDecision, err := fs.NewDelegationAuthorizerFS(
				fs.NewDelegationPolicyStoreFS(absentFile),
				fs.NewDelegationPolicyStoreFS(projectPath),
			).Decision()
			if err != nil {
				t.Fatalf("decision: %v", err)
			}
			if scopeDecision != fileDecision {
				t.Errorf("the absent scope gave %+v, the absent file gave %+v", scopeDecision, fileDecision)
			}
		})
	}
}

// TestTheAbsentMachineScopeNeverAuthorizesOnItsOwn covers the same scope when
// nothing else says anything: an absent machine scope authorizes nothing.
func TestTheAbsentMachineScopeNeverAuthorizesOnItsOwn(t *testing.T) {
	absentScope := (*fs.DelegationPolicyStoreFS)(nil)
	project := fs.NewDelegationPolicyStoreFS(filepath.Join(t.TempDir(), ".pandorx", "delegation.json"))

	decision, err := fs.NewDelegationAuthorizerFS(absentScope, project).Decision()
	if err != nil {
		t.Fatalf("decision: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("the absent machine scope authorized the delegation: %+v", decision)
	}
}
