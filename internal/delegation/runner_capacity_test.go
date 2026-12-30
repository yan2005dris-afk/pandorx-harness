package delegation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

type runnerCapacityStore struct {
	runner.DelegateJobStore
	active []jobs.DelegateJob
	err    error
}

func (s runnerCapacityStore) List(context.Context, ...string) ([]jobs.DelegateJob, error) {
	return s.active, s.err
}

func TestRunnerAtCapacityUsesSharedCeilingAndUnexpiredLeases(t *testing.T) {
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "5")
	now := time.Now().UTC()
	activeJobs := func(count int, expires time.Time) []jobs.DelegateJob {
		result := make([]jobs.DelegateJob, count)
		for i := range result {
			result[i] = jobs.DelegateJob{State: string(jobs.DelegateJobRunning), LeaseExpiresAt: expires}
		}
		return result
	}
	tests := []struct {
		name       string
		jobs       []jobs.DelegateJob
		global     int
		listErr    error
		atCapacity bool
	}{
		{name: "active count below project limit", jobs: activeJobs(1, now.Add(time.Minute)), global: 2, atCapacity: false},
		{name: "active count reaches project limit", jobs: activeJobs(2, now.Add(time.Minute)), global: 2, atCapacity: true},
		{name: "unset project limit uses environment ceiling", jobs: activeJobs(5, now.Add(time.Minute)), global: 0, atCapacity: true},
		{name: "expired leases do not consume slots", jobs: activeJobs(5, now.Add(-time.Minute)), global: 2, atCapacity: false},
		{name: "store errors fail closed", listErr: errors.New("database unavailable"), global: 2, atCapacity: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := runnerCapacityStore{active: tt.jobs, err: tt.listErr}
			if got := runnerAtCapacity(context.Background(), store, tt.global); got != tt.atCapacity {
				t.Fatalf("runnerAtCapacity = %t, want %t", got, tt.atCapacity)
			}
		})
	}
}
