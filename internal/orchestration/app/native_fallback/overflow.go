package native_fallback

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
)

// OverflowPolicy reads the project's decision on native overflow.
type OverflowPolicy interface {
	NativeOverflowAllowed(ctx context.Context) (bool, error)
}

// Overflow diverts a background delegation to the caller's native subagent
// when the external workers are saturated. It only acts when the project
// authorized overflow, and it records the diversion as a native-fallback
// reservation that the host closes with `native-fallback finish`.
type Overflow struct {
	Service  Service
	Policy   OverflowPolicy
	AgentFor func(host, role string) string
}

var _ delegate.NativeOverflow = Overflow{}

// Divert implements delegate.NativeOverflow.
func (o Overflow) Divert(ctx context.Context, req delegate.OverflowRequest) (delegate.NativeOverflowAssignment, bool, error) {
	allowed, err := o.Policy.NativeOverflowAllowed(ctx)
	if err != nil {
		return delegate.NativeOverflowAssignment{}, false, fmt.Errorf("read native overflow policy: %w", err)
	}
	if !allowed {
		return delegate.NativeOverflowAssignment{}, false, nil
	}
	host, role := strings.TrimSpace(req.Host), strings.TrimSpace(req.Role)
	switch {
	case host == "":
		return delegate.NativeOverflowAssignment{}, false, fmt.Errorf("native overflow requires the calling host")
	case strings.TrimSpace(req.Task) == "":
		return delegate.NativeOverflowAssignment{}, false, fmt.Errorf("native overflow requires a task")
	case !slices.Contains(governance.NativeAgentRoles, role):
		return delegate.NativeOverflowAssignment{}, false, fmt.Errorf("native overflow: role %q has no native subagent", role)
	}
	unit := firstNonEmpty(req.IdempotencyKey, req.Ticket)
	if unit == "" {
		var nonce [8]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return delegate.NativeOverflowAssignment{}, false, err
		}
		unit = "overflow-" + hex.EncodeToString(nonce[:])
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return delegate.NativeOverflowAssignment{}, false, err
	}
	record := orchestration.NativeFallbackRecord{
		ID: hex.EncodeToString(id[:]), Unit: unit, Session: "overflow:" + host + ":" + unit,
		Runtime: host, Cause: orchestration.NativeCauseSaturated, State: orchestration.NativeReserved,
	}
	if err := o.Service.Store.Reserve(ctx, record); err != nil {
		return delegate.NativeOverflowAssignment{}, false, fmt.Errorf("reserve native overflow: %w", err)
	}
	return delegate.NativeOverflowAssignment{
		Host: host, Agent: o.AgentFor(host, role), FallbackID: record.ID,
		Session: record.Session, Cause: record.Cause,
	}, true, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
