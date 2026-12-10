package fs

import (
	"context"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestNativeOverflowPolicyFS(t *testing.T) {
	ws := t.TempDir()
	store := NewDelegationPolicyStoreFS(ProjectNativeOverflowPolicyPath(ws))
	policy := NewNativeOverflowPolicyFS(store)
	ctx := context.Background()

	if ok, err := policy.NativeOverflowAllowed(ctx); ok || err != nil {
		t.Fatalf("absent file: ok=%t err=%v, want not allowed", ok, err)
	}
	if err := store.Save(governance.DelegationPolicy{Allowed: true, Reason: "saturation at 5"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := policy.NativeOverflowAllowed(ctx); !ok || err != nil {
		t.Fatalf("allowed: ok=%t err=%v", ok, err)
	}
	if err := store.Save(governance.DelegationPolicy{Allowed: false, Reason: "revoked"}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := policy.NativeOverflowAllowed(ctx); ok {
		t.Fatal("revoked policy must not allow")
	}
}
