package delegation

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"strings"
	"testing"
	"time"
)

type capacityJobs struct {
	runner.DelegateJobStore
	running, queued  int
	enqueued         int
	maxAttempts      int
	executionTimeout int64
}

func (c *capacityJobs) List(_ context.Context, states ...string) ([]jobs.DelegateJob, error) {
	var out []jobs.DelegateJob
	for _, s := range states {
		if s == string(jobs.DelegateJobRunning) {
			for i := 0; i < c.running; i++ {
				out = append(out, jobs.DelegateJob{State: s, LeaseExpiresAt: time.Now().Add(time.Hour)})
			}
		}
	}
	return out, nil
}
func (c *capacityJobs) CountQueued(context.Context) (int, error) { return c.queued, nil }
func (c *capacityJobs) FindByIdempotencyKey(context.Context, string) (*jobs.DelegateJob, error) {
	return nil, errNotFoundForTest
}
func (c *capacityJobs) Enqueue(_ context.Context, job *jobs.DelegateJob) error {
	c.enqueued++
	c.maxAttempts = job.MaxAttempts
	c.executionTimeout = job.ExecutionTimeoutMS
	return nil
}

var errNotFoundForTest = errors.New("not found")

type fakeOverflow struct {
	allow bool
	got   []runner.OverflowRequest
}

func (f *fakeOverflow) Divert(_ context.Context, req runner.OverflowRequest) (runner.NativeOverflowAssignment, bool, error) {
	f.got = append(f.got, req)
	if !f.allow {
		return runner.NativeOverflowAssignment{}, false, nil
	}
	return runner.NativeOverflowAssignment{Host: req.Host, Agent: "senior-dev", FallbackID: "fb-1", Session: "overflow:" + req.Host}, true, nil
}

func TestWorkerConcurrencyCeiling(t *testing.T) {
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "")
	if got := WorkerConcurrencyCeiling(); got != 5 {
		t.Fatalf("default ceiling = %d, want 5 (the worker's auto maximum)", got)
	}
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "8")
	if got := WorkerConcurrencyCeiling(); got != 8 {
		t.Fatalf("env ceiling = %d, want 8", got)
	}
}

func TestBackgroundDelegationOverflowsToNativeWhenSaturated(t *testing.T) {
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "2")
	req := DelegateRequest{Role: "implementer", Task: "do it", Background: true, Host: "claude"}
	tests := []struct {
		name           string
		running, queue int
		overflow       *fakeOverflow
		wantOverflow   bool
		wantConsulted  bool
	}{
		{"saturated and allowed", 2, 0, &fakeOverflow{allow: true}, true, true},
		{"queued work fills the free slot", 1, 1, &fakeOverflow{allow: true}, true, true},
		{"free slot keeps the external path", 1, 0, &fakeOverflow{allow: true}, false, false},
		{"saturated but policy denies", 2, 0, &fakeOverflow{allow: false}, false, true},
		{"saturated without overflow port", 2, 0, nil, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &capacityJobs{running: tt.running, queued: tt.queue}
			cfg := runner.DelegateConfig{Authorization: allowedAuthorization{}, Jobs: store}
			if tt.overflow != nil {
				cfg.NativeOverflow = tt.overflow
			}
			out, err := NewDelegateService(cfg).Execute(context.Background(), req)
			if tt.wantOverflow {
				if err != nil {
					t.Fatal(err)
				}
				if out.ResultCode != runner.ResultCapacitySaturated || out.NativeOverflow == nil || out.NativeOverflow.Agent != "senior-dev" {
					t.Fatalf("out = %+v", out)
				}
				if store.enqueued != 0 {
					t.Fatal("an overflowed delegation must not be enqueued")
				}
			} else if err == nil || !strings.Contains(err.Error(), "catalog") {
				// The external path continues to the catalog check, which this config lacks.
				t.Fatalf("err = %v, want the external path (catalog check)", err)
			}
			consulted := tt.overflow != nil && len(tt.overflow.got) > 0
			if consulted != tt.wantConsulted {
				t.Fatalf("overflow consulted = %t, want %t", consulted, tt.wantConsulted)
			}
			if consulted && (tt.overflow.got[0].Host != "claude" || tt.overflow.got[0].Role != "implementer") {
				t.Fatalf("overflow request = %+v", tt.overflow.got[0])
			}
		})
	}
}

func TestOverflowNeedsTheHost(t *testing.T) {
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "1")
	overflow := &fakeOverflow{allow: true}
	cfg := runner.DelegateConfig{Authorization: allowedAuthorization{}, Jobs: &capacityJobs{running: 1}, NativeOverflow: overflow}
	_, _ = NewDelegateService(cfg).Execute(context.Background(), DelegateRequest{Role: "implementer", Task: "t", Background: true})
	if len(overflow.got) != 0 {
		t.Fatal("without a host there is no native agent to divert to")
	}
}
