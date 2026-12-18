package native_fallback

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type memStore struct {
	reserved []orchestration.NativeFallbackRecord
}

func (m *memStore) Reserve(_ context.Context, r orchestration.NativeFallbackRecord) error {
	m.reserved = append(m.reserved, r)
	return nil
}
func (m *memStore) Finish(context.Context, string, string, string, string, []string) error {
	return nil
}
func (m *memStore) Get(context.Context, string, string) (orchestration.NativeFallbackRecord, error) {
	return orchestration.NativeFallbackRecord{}, nil
}
func (m *memStore) ListActive(context.Context) ([]orchestration.NativeFallbackRecord, error) {
	return nil, nil
}
func (m *memStore) Reconcile(context.Context, string, string, string, string) (orchestration.NativeFallbackRecord, error) {
	return orchestration.NativeFallbackRecord{}, nil
}

type policy bool

func (p policy) NativeOverflowAllowed(context.Context) (bool, error) { return bool(p), nil }

var _ delegate.NativeOverflow = Overflow{}

func TestOverflowReservesTheConfiguredNativeAgent(t *testing.T) {
	store := &memStore{}
	o := Overflow{
		Service: Service{Store: store},
		Policy:  policy(true),
		AgentFor: func(host, role string) string {
			if host == "claude" && role == "implementer" {
				return "senior-dev"
			}
			return role
		},
	}
	got, ok, err := o.Divert(context.Background(), delegate.OverflowRequest{
		Host: "claude", Role: "implementer", Task: "build it", IdempotencyKey: "unit-7",
	})
	if err != nil || !ok {
		t.Fatalf("ok=%t err=%v", ok, err)
	}
	if got.Agent != "senior-dev" || got.Host != "claude" || got.FallbackID == "" || got.Cause != orchestration.NativeCauseSaturated {
		t.Fatalf("assignment = %+v", got)
	}
	if len(store.reserved) != 1 {
		t.Fatalf("reserved = %v", store.reserved)
	}
	r := store.reserved[0]
	if r.Unit != "unit-7" || r.Runtime != "claude" || r.Cause != orchestration.NativeCauseSaturated ||
		r.State != orchestration.NativeReserved || r.Session != got.Session || !strings.HasPrefix(r.Session, "overflow:claude") {
		t.Fatalf("record = %+v", r)
	}
}

func TestOverflowRefusesWithoutPolicyOrWithBadInput(t *testing.T) {
	store := &memStore{}
	o := Overflow{Service: Service{Store: store}, Policy: policy(false), AgentFor: func(_, role string) string { return role }}
	if _, ok, err := o.Divert(context.Background(), delegate.OverflowRequest{Host: "claude", Role: "implementer", Task: "t"}); ok || err != nil {
		t.Fatalf("without policy: ok=%t err=%v, want not diverted and no error", ok, err)
	}
	o.Policy = policy(true)
	for _, req := range []delegate.OverflowRequest{
		{Host: "", Role: "implementer", Task: "t"},
		{Host: "claude", Role: "implementer", Task: " "},
		{Host: "claude", Role: "janitor", Task: "t"},
	} {
		if _, ok, err := o.Divert(context.Background(), req); ok || err == nil {
			t.Fatalf("%+v: ok=%t err=%v, want an error", req, ok, err)
		}
	}
	if len(store.reserved) != 0 {
		t.Fatal("nothing may be reserved on refusal")
	}
}
