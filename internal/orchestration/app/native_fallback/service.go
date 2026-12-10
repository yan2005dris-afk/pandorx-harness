package native_fallback

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type Store interface {
	Reserve(context.Context, orchestration.NativeFallbackRecord) error
	Finish(ctx context.Context, id, session, state, agentID string, evidence []string) error
	Get(ctx context.Context, id, session string) (orchestration.NativeFallbackRecord, error)
}

type Service struct {
	Store Store
}

func (s Service) Begin(ctx context.Context, req orchestration.NativeFallbackRequest, policyAllowed bool) (orchestration.NativeFallbackRecord, error) {
	if !policyAllowed || !req.Authorized {
		return orchestration.NativeFallbackRecord{}, fmt.Errorf("native fallback requires effective policy and explicit human authorization")
	}
	if req.Cause != orchestration.NativeCauseUnavailable {
		return orchestration.NativeFallbackRecord{}, fmt.Errorf("native fallback requires an unavailable delegate provider")
	}
	if req.Runtime != "codex" || req.Capability != "spawn_agent" {
		return orchestration.NativeFallbackRecord{}, fmt.Errorf("native fallback is unavailable in this host session")
	}
	if req.Depth != 0 {
		return orchestration.NativeFallbackRecord{}, fmt.Errorf("native fallback is limited to the root orchestrator")
	}
	if strings.TrimSpace(req.Unit) == "" || strings.TrimSpace(req.Session) == "" ||
		strings.TrimSpace(req.Task) == "" || len(req.Acceptance) == 0 {
		return orchestration.NativeFallbackRecord{}, fmt.Errorf("native fallback requires a unit, host session, task and acceptance criteria")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return orchestration.NativeFallbackRecord{}, err
	}
	record := orchestration.NativeFallbackRecord{
		ID: hex.EncodeToString(nonce[:]), Unit: strings.TrimSpace(req.Unit), Session: strings.TrimSpace(req.Session),
		Runtime: req.Runtime, Cause: req.Cause, State: orchestration.NativeReserved,
	}
	if err := s.Store.Reserve(ctx, record); err != nil {
		return orchestration.NativeFallbackRecord{}, err
	}
	return record, nil
}

func (s Service) Finish(ctx context.Context, id, session, state, agentID string, evidence []string) error {
	switch state {
	case orchestration.NativeAwaitingReview:
		if strings.TrimSpace(agentID) == "" || len(evidence) == 0 {
			return fmt.Errorf("completed fallback requires a native agent ID and evidence")
		}
	case orchestration.NativeFailed, orchestration.NativeIndeterminate:
		if len(evidence) == 0 {
			return fmt.Errorf("failed or indeterminate fallback requires evidence of the outcome")
		}
	default:
		return fmt.Errorf("invalid native fallback outcome %q", state)
	}
	return s.Store.Finish(ctx, id, session, state, agentID, evidence)
}
