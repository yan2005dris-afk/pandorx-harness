package fs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// DelegationPolicyFileName is the name of the file that holds the delegation
// policy of a scope.
const DelegationPolicyFileName = "delegation.json"

// MachineDelegationPolicyPath returns the path of the machine policy: the
// home-scoped state of pandorx.
func MachineDelegationPolicyPath(home string) (string, error) {
	if home == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("delegation policy: resolve the home directory: %w", err)
		}
		home = resolved
	}
	return filepath.Join(home, sdomain.HomeDirName, DelegationPolicyFileName), nil
}

// ProjectDelegationPolicyPath returns the path of the policy of a project.
func ProjectDelegationPolicyPath(workspace string) string {
	return filepath.Join(workspace, sdomain.HomeDirName, DelegationPolicyFileName)
}

// DelegationPolicyStoreFS reads and writes the delegation policy of one scope.
//
// The policy is a file and not a record of the capability catalog: the catalog
// holds capabilities, and the schema of the catalog is fixed by ADR 0015. The
// policy is a trust decision, and it belongs to the person who took it.
type DelegationPolicyStoreFS struct {
	path string
}

// NewDelegationPolicyStoreFS binds a store to the file of a scope.
func NewDelegationPolicyStoreFS(path string) *DelegationPolicyStoreFS {
	return &DelegationPolicyStoreFS{path: path}
}

// Path reports the file the store reads and writes.
func (s *DelegationPolicyStoreFS) Path() string { return s.path }

// Load reads the policy of the scope. An absent file is an absent policy, not
// an error: nothing authorized the delegation.
func (s *DelegationPolicyStoreFS) Load() (*governance.DelegationPolicy, error) {
	if s == nil {
		// An absent scope -a machine whose home cannot be resolved- is an
		// absent policy, not an error: nothing authorized the delegation.
		return nil, nil
	}
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("delegation policy: read %s: %w", s.path, err)
	}
	var policy governance.DelegationPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("delegation policy: parse %s: %w", s.path, err)
	}
	if err := policy.Validate(); err != nil {
		return nil, fmt.Errorf("delegation policy: %s: %w", s.path, err)
	}
	return &policy, nil
}

// Save writes the policy of the scope.
func (s *DelegationPolicyStoreFS) Save(policy governance.DelegationPolicy) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("delegation policy: create the directory of %s: %w", s.path, err)
	}
	data, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		return fmt.Errorf("delegation policy: encode: %w", err)
	}
	if err := os.WriteFile(s.path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("delegation policy: write %s: %w", s.path, err)
	}
	return nil
}

// DelegationAuthorizerFS reads the effective authorization of the delegation
// from the machine policy and the policy of the project.
type DelegationAuthorizerFS struct {
	machine *DelegationPolicyStoreFS
	project *DelegationPolicyStoreFS
}

// NewDelegationAuthorizerFS binds an authorizer to the two scopes.
func NewDelegationAuthorizerFS(machine, project *DelegationPolicyStoreFS) *DelegationAuthorizerFS {
	return &DelegationAuthorizerFS{machine: machine, project: project}
}

// DelegationAllowed reports whether the delegation is authorized.
func (a *DelegationAuthorizerFS) DelegationAllowed(_ context.Context) (bool, error) {
	decision, err := a.Decision()
	if err != nil {
		return false, err
	}
	return decision.Allowed, nil
}

// Decision reports the effective authorization and where it came from.
func (a *DelegationAuthorizerFS) Decision() (governance.DelegationDecision, error) {
	machine, err := a.machine.Load()
	if err != nil {
		return governance.DelegationDecision{}, err
	}
	project, err := a.project.Load()
	if err != nil {
		return governance.DelegationDecision{}, err
	}
	return governance.EffectiveDelegation(machine, project), nil
}
