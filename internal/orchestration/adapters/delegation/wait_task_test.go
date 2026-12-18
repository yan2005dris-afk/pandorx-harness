package delegation

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// mutableJobStore wraps memJobStore and allows changing a job's state
// from another goroutine to simulate state transitions during polling.
type mutableJobStore struct {
	mu   sync.Mutex
	jobs map[string]project.DelegateJob
}

func newMutableJobStore(jobs ...project.DelegateJob) *mutableJobStore {
	m := &mutableJobStore{jobs: map[string]project.DelegateJob{}}
	for _, j := range jobs {
		m.jobs[j.ID] = j
	}
	return m
}

func (m *mutableJobStore) SetState(id, state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.State = state
		m.jobs[id] = j
	}
}

func (m *mutableJobStore) SetOutput(id, output string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Output = output
		j.LineageID = "lin-001"
		j.StepID = "step-001"
		m.jobs[id] = j
	}
}

func (m *mutableJobStore) Enqueue(ctx context.Context, job *project.DelegateJob) error {
	m.mu.Lock()
	m.jobs[job.ID] = *job
	m.mu.Unlock()
	return nil
}

func (m *mutableJobStore) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	return nil, delegate_jobs.ErrNoQueuedJob
}

func (m *mutableJobStore) Complete(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string, finishedAt time.Time) error {
	return nil
}

func (m *mutableJobStore) Fail(ctx context.Context, lease delegate_jobs.Lease, errorMessage string, finishedAt time.Time) error {
	return nil
}

func (m *mutableJobStore) Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	return nil
}

func (m *mutableJobStore) ExpireClaimed(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	return nil
}

func (m *mutableJobStore) Skip(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	return nil
}

func (m *mutableJobStore) Get(ctx context.Context, id string) (*project.DelegateJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return nil, delegate_jobs.ErrNotFound
	}
	cp := job
	return &cp, nil
}

func (m *mutableJobStore) List(ctx context.Context, kind ...string) ([]project.DelegateJob, error) {
	return nil, nil
}

func (m *mutableJobStore) Heartbeat(ctx context.Context, lease delegate_jobs.Lease, leaseExpiresAt time.Time) error {
	return nil
}

func (m *mutableJobStore) LastHeartbeat(ctx context.Context, id string) (time.Time, error) {
	return time.Time{}, nil
}

func (m *mutableJobStore) CountQueued(ctx context.Context) (int, error) {
	return 0, nil
}

func (m *mutableJobStore) MaxSeq(ctx context.Context) (int, error) { return 0, nil }

func (m *mutableJobStore) ResumeWithAnswer(ctx context.Context, id string, answer string) error {
	return nil
}

func (m *mutableJobStore) AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error {
	return nil
}

func (m *mutableJobStore) FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error) {
	return nil, delegate_jobs.ErrNotFound
}

func (m *mutableJobStore) PauseNeedsInput(ctx context.Context, lease delegate_jobs.Lease, question string, lineageID string, stepID string) error {
	return nil
}

func (m *mutableJobStore) PauseAwaitingReview(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string) error {
	return nil
}

func (m *mutableJobStore) ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error {
	return nil
}

// TestIsTerminalJobState covers all terminal and non-terminal states.
func TestIsTerminalJobState(t *testing.T) {
	tests := []struct {
		state string
		want  bool
	}{
		{state: "done", want: true},
		{state: "failed", want: true},
		{state: "expired", want: true},
		{state: "skipped", want: true},
		{state: "cancelled", want: true},
		{state: "cancelling", want: false},
		{state: "queued", want: false},
		{state: "running", want: false},
		{state: "needs_input", want: true},
		{state: "awaiting_review_approval", want: true},
		{state: "", want: false},
		{state: "unknown", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.state, func(t *testing.T) {
			got := isTerminalJobState(tc.state)
			if got != tc.want {
				t.Errorf("isTerminalJobState(%q) = %v, want %v", tc.state, got, tc.want)
			}
		})
	}
}

// TestWaitTask covers the main paths of the wait_task tool.
func TestWaitTask(t *testing.T) {
	tests := []struct {
		name    string
		input   WaitTaskInput
		setup   func(*mutableJobStore)
		wantErr string
		want    func(t *testing.T, out WaitTaskOutput)
	}{
		{
			name: "job already done returns immediately",
			input: WaitTaskInput{
				JobID: "job-1",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-1"] = project.DelegateJob{
					ID:        "job-1",
					State:     "done",
					Task:      "implement /ping",
					Role:      "implementer",
					Provider:  "junie",
					Model:     "qwen3",
					Output:    "wrote hello.go",
					LineageID: "lin-001",
					StepID:    "step-001",
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.JobID != "job-1" {
					t.Errorf("job_id = %q, want job-1", out.JobID)
				}
				if out.State != "done" {
					t.Errorf("state = %q, want done", out.State)
				}
				if out.Output != "wrote hello.go" {
					t.Errorf("output = %q, want wrote hello.go", out.Output)
				}
				if out.LineageID != "lin-001" {
					t.Errorf("lineage_id = %q, want lin-001", out.LineageID)
				}
			},
		},
		{
			name: "job already failed returns immediately",
			input: WaitTaskInput{
				JobID: "job-2",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-2"] = project.DelegateJob{
					ID:         "job-2",
					State:      "failed",
					Error:      "Junie could not authenticate",
					ResultCode: "provider_auth_failed",
					LineageID:  "lin-auth",
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.State != "failed" {
					t.Errorf("state = %q, want failed", out.State)
				}
				if out.Error != "Junie could not authenticate" || out.ResultCode != "provider_auth_failed" || out.LineageID != "lin-auth" {
					t.Errorf("unexpected failure result: %+v", out)
				}
			},
		},
		{
			name: "cancelled job returns the stored motive",
			input: WaitTaskInput{
				JobID: "job-3",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-3"] = project.DelegateJob{
					ID: "job-3", State: "cancelled", ResultCode: "cancelled",
					CancelReason: "human_requested: deploy freeze",
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.State != "cancelled" || out.CancelReason != "human_requested: deploy freeze" {
					t.Errorf("unexpected cancellation result: %+v", out)
				}
			},
		},
		{
			name: "job not found returns error",
			input: WaitTaskInput{
				JobID: "job-missing",
			},
			setup: func(m *mutableJobStore) {
				// No job added.
			},
			wantErr: "not found",
		},
		{
			name: "empty job_id returns error",
			input: WaitTaskInput{
				JobID: "  ",
			},
			setup:   func(m *mutableJobStore) {},
			wantErr: "job_id is required",
		},
		{
			name: "polling succeeds after state transition",
			input: WaitTaskInput{
				JobID:               "job-3",
				PollIntervalSeconds: 1,
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-3"] = project.DelegateJob{
					ID:    "job-3",
					State: "running",
				}
				// Transition to done after a short delay.
				go func() {
					time.Sleep(200 * time.Millisecond)
					m.SetState("job-3", "done")
					m.SetOutput("job-3", "all tests pass")
				}()
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.State != "done" {
					t.Errorf("state = %q, want done", out.State)
				}
				if out.Output != "all tests pass" {
					t.Errorf("output = %q, want all tests pass", out.Output)
				}
			},
		},
		{
			name: "timeout when job never finishes",
			input: WaitTaskInput{
				JobID:               "job-4",
				TimeoutSeconds:      1,
				PollIntervalSeconds: 1,
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-4"] = project.DelegateJob{
					ID:    "job-4",
					State: "running",
				}
			},
			wantErr: "timed out",
		},
		{
			name: "expired state is terminal",
			input: WaitTaskInput{
				JobID: "job-5",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-5"] = project.DelegateJob{
					ID:    "job-5",
					State: "expired",
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.State != "expired" {
					t.Errorf("state = %q, want expired", out.State)
				}
			},
		},
		{
			name: "skipped state is terminal",
			input: WaitTaskInput{
				JobID: "job-6",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-6"] = project.DelegateJob{
					ID:    "job-6",
					State: "skipped",
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.State != "skipped" {
					t.Errorf("state = %q, want skipped", out.State)
				}
			},
		},
		{
			name: "execution budget and deadline are exposed",
			input: WaitTaskInput{
				JobID: "job-7",
			},
			setup: func(m *mutableJobStore) {
				started := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
				m.jobs["job-7"] = project.DelegateJob{
					ID: "job-7", State: "failed",
					ExecutionTimeoutMS: int64(time.Hour / time.Millisecond), StartedAt: started,
				}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.ExecutionTimeoutMS == nil || *out.ExecutionTimeoutMS != int64(time.Hour/time.Millisecond) {
					t.Fatalf("execution_timeout_ms = %v, want %d", out.ExecutionTimeoutMS, int64(time.Hour/time.Millisecond))
				}
				want := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
				if out.ExecutionDeadline == nil || !out.ExecutionDeadline.Equal(want) {
					t.Fatalf("execution_deadline = %v, want the claim plus one hour", out.ExecutionDeadline)
				}
			},
		},
		{
			name: "job without a claim exposes a zero budget but no deadline",
			input: WaitTaskInput{
				JobID: "job-8",
			},
			setup: func(m *mutableJobStore) {
				m.jobs["job-8"] = project.DelegateJob{ID: "job-8", State: "expired"}
			},
			want: func(t *testing.T, out WaitTaskOutput) {
				if out.ExecutionTimeoutMS == nil || *out.ExecutionTimeoutMS != 0 || out.ExecutionDeadline != nil {
					t.Fatalf("queued job budget = %v/%v, want a known 0 and no deadline", out.ExecutionTimeoutMS, out.ExecutionDeadline)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newMutableJobStore()
			if tc.setup != nil {
				tc.setup(store)
			}
			cfg := Config{
				Addr:  "127.0.0.1:0",
				Token: probeToken,
				Jobs:  store,
			}
			out, err := WaitTask(context.Background(), cfg, tc.input)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.want != nil {
				tc.want(t, out)
			}
		})
	}
}

// TestWaitTask_NoJobStore verifies the error when the server has no job store.
func TestWaitTask_NoJobStore(t *testing.T) {
	cfg := Config{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
		Jobs:  nil,
	}
	_, err := WaitTask(context.Background(), cfg, WaitTaskInput{JobID: "job-x"})
	if err == nil {
		t.Fatal("expected an error when no job store is configured")
	}
	if !strings.Contains(err.Error(), "no job store") {
		t.Errorf("error should mention no job store: %q", err.Error())
	}
}

func (m *mutableJobStore) FailProvider(context.Context, delegate_jobs.Lease, string, string, string, time.Time) error {
	panic("unexpected FailProvider")
}
