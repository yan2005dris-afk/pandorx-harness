package config_test

import (
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"path/filepath"
	"testing"
)

// TestTheAbsentMachineScopeIsTheAbsentMachinePolicy covers the machine whose
// home cannot be resolved: the scope does not exist, and an absent scope is
// an absent policy, not an authorization.
func TestTheAbsentMachineScopeIsTheAbsentMachinePolicy(t *testing.T) {
	dir := t.TempDir()
	absentFile := filepath.Join(dir, "home", ".pandorx", "delegation.json")
	absentScope := (*config.DelegationPolicyStoreFS)(nil)

	cases := []struct {
		name    string
		project *config.DelegationPolicy
	}{
		{"the project says nothing", nil},
		{"the project allows it", &config.DelegationPolicy{Allowed: true, Reason: "yes"}},
		{"the project refuses it", &config.DelegationPolicy{Allowed: false, Reason: "no"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projectPath := filepath.Join(t.TempDir(), ".pandorx", "delegation.json")
			if tc.project != nil {
				store := config.NewDelegationPolicyStoreFS(projectPath)
				if err := store.Save(*tc.project); err != nil {
					t.Fatalf("save the project policy: %v", err)
				}
			}

			scopeDecision, err := config.NewDelegationAuthorizerFS(
				absentScope,
				config.NewDelegationPolicyStoreFS(projectPath),
			).Decision()
			if err != nil {
				t.Fatalf("decision: %v", err)
			}
			fileDecision, err := config.NewDelegationAuthorizerFS(
				config.NewDelegationPolicyStoreFS(absentFile),
				config.NewDelegationPolicyStoreFS(projectPath),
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
	absentScope := (*config.DelegationPolicyStoreFS)(nil)
	project := config.NewDelegationPolicyStoreFS(filepath.Join(t.TempDir(), ".pandorx", "delegation.json"))

	decision, err := config.NewDelegationAuthorizerFS(absentScope, project).Decision()
	if err != nil {
		t.Fatalf("decision: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("the absent machine scope authorized the delegation: %+v", decision)
	}
}
