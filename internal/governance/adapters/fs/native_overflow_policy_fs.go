package fs

import (
	"context"
	"path/filepath"

	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// NativeOverflowPolicyFileName holds the project's decision on diverting
// delegations to host-native subagents when the external workers are full.
const NativeOverflowPolicyFileName = "native-overflow.json"

// ProjectNativeOverflowPolicyPath is where a project stores that decision.
func ProjectNativeOverflowPolicyPath(workspace string) string {
	return filepath.Join(workspace, sdomain.HomeDirName, NativeOverflowPolicyFileName)
}

// NativeOverflowPolicyFS reads the native overflow decision. It reuses the
// delegation policy format: allowed, reason, source.
type NativeOverflowPolicyFS struct {
	store *DelegationPolicyStoreFS
}

// NewNativeOverflowPolicyFS reads the decision from store.
func NewNativeOverflowPolicyFS(store *DelegationPolicyStoreFS) NativeOverflowPolicyFS {
	return NativeOverflowPolicyFS{store: store}
}

// NativeOverflowAllowed reports the decision; an absent file means no.
func (p NativeOverflowPolicyFS) NativeOverflowAllowed(context.Context) (bool, error) {
	policy, err := p.store.Load()
	if err != nil || policy == nil {
		return false, err
	}
	return policy.Allowed, nil
}
