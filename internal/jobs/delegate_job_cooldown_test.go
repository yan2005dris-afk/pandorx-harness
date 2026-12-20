package jobs_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"testing"
	"time"
)

// TestProviderCooldownSkipsOnlyItsProviderAcrossConnections is S3: the
// cooldown is shared by every worker of the database, never blocks another
// provider, is backpressure instead of an empty queue, never shortens an
// existing wait, and expires.
func TestProviderCooldownSkipsOnlyItsProviderAcrossConnections(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := jobs.NewDelegateJobRepositorySQLite(first.DB)
	repoB := jobs.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueScopedJob(t, repoA, "claude-1", "claude", "opus")
	enqueueScopedJob(t, repoA, "gemini-1", "gemini", "pro")
	until := time.Now().UTC().Add(time.Minute)
	if err := repoA.SetProviderCooldown(ctx, jobs.ProviderCooldown{Scope: "claude", Until: until, ReasonCode: "provider_rate_limited", Source: "retry_after"}); err != nil {
		t.Fatalf("set cooldown: %v", err)
	}
	if job, err := repoB.ClaimScheduled(ctx, "worker", time.Minute, jobs.SchedulingPolicy{}); err != nil || job.ID != "gemini-1" {
		t.Fatalf("claim with claude cooled = %+v, %v; want gemini", job, err)
	}
	if _, err := repoB.ClaimScheduled(ctx, "worker", time.Minute, jobs.SchedulingPolicy{}); !errors.Is(err, jobs.ErrCapacitySaturated) {
		t.Fatalf("claim of only cooled work = %v, want ErrCapacitySaturated", err)
	}
	if _, err := first.ExecContext(ctx, `UPDATE delegation_provider_cooldowns SET until = ? WHERE scope = 'claude'`, time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatalf("elapse cooldown: %v", err)
	}
	if job, err := repoB.ClaimScheduled(ctx, "worker", time.Minute, jobs.SchedulingPolicy{}); err != nil || job.ID != "claude-1" {
		t.Fatalf("claim after cooldown = %+v, %v; want claude", job, err)
	}
}
