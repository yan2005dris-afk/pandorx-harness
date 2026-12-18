package delegation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type memJobStore struct {
	jobs map[string]project.DelegateJob
}

func newMemJobStore(jobs ...project.DelegateJob) *memJobStore {
	m := &memJobStore{jobs: map[string]project.DelegateJob{}}
	for _, j := range jobs {
		m.jobs[j.ID] = j
	}
	return m
}

func (m *memJobStore) Enqueue(ctx context.Context, job *project.DelegateJob) error {
	m.jobs[job.ID] = *job
	return nil
}

func (m *memJobStore) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	return nil, delegate_jobs.ErrNoQueuedJob
}

func (m *memJobStore) Complete(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string, finishedAt time.Time) error {
	return nil
}

func (m *memJobStore) Fail(ctx context.Context, lease delegate_jobs.Lease, errorMessage string, finishedAt time.Time) error {
	return nil
}

func (m *memJobStore) Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	return nil
}

func (m *memJobStore) ExpireClaimed(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	return nil
}

func (m *memJobStore) Skip(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	return nil
}

func (m *memJobStore) Get(ctx context.Context, id string) (*project.DelegateJob, error) {
	job, ok := m.jobs[id]
	if !ok {
		return nil, delegate_jobs.ErrNotFound
	}
	cp := job
	return &cp, nil
}

func (m *memJobStore) List(ctx context.Context, kind ...string) ([]project.DelegateJob, error) {
	var out []project.DelegateJob
	for _, j := range m.jobs {
		if len(kind) > 0 && kind[0] != "" && j.State != kind[0] {
			continue
		}
		out = append(out, j)
	}
	return out, nil
}

func (m *memJobStore) Heartbeat(ctx context.Context, lease delegate_jobs.Lease, leaseExpiresAt time.Time) error {
	return nil
}

func (m *memJobStore) LastHeartbeat(ctx context.Context, id string) (time.Time, error) {
	return time.Time{}, nil
}

func (m *memJobStore) CountQueued(ctx context.Context) (int, error) {
	n := 0
	for _, j := range m.jobs {
		if j.State == string(project.DelegateJobQueued) {
			n++
		}
	}
	return n, nil
}

func (m *memJobStore) MaxSeq(ctx context.Context) (int, error) { return 0, nil }

func (m *memJobStore) ResumeWithAnswer(ctx context.Context, id string, answer string) error {
	return m.AnswerInputCheckpoint(ctx, &project.DelegateJob{ID: id}, answer, project.CheckpointAnswerDetail{})
}

func (m *memJobStore) AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error {
	j, ok := m.jobs[job.ID]
	if !ok {
		return delegate_jobs.ErrNotFound
	}
	j.State = string(project.DelegateJobQueued)
	j.UserAnswer = answer
	m.jobs[job.ID] = j
	return nil
}

func (m *memJobStore) FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error) {
	for _, j := range m.jobs {
		if j.IdempotencyKey == key {
			cp := j
			return &cp, nil
		}
	}
	return nil, delegate_jobs.ErrNotFound
}

func (m *memJobStore) PauseNeedsInput(ctx context.Context, lease delegate_jobs.Lease, question string, lineageID string, stepID string) error {
	j, ok := m.jobs[lease.JobID]
	if !ok {
		return delegate_jobs.ErrNotFound
	}
	j.State = string(project.DelegateJobNeedsInput)
	j.Question = question
	j.LineageID = lineageID
	j.StepID = stepID
	m.jobs[lease.JobID] = j
	return nil
}

func (m *memJobStore) PauseAwaitingReview(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string) error {
	j, ok := m.jobs[lease.JobID]
	if !ok {
		return delegate_jobs.ErrNotFound
	}
	j.State = string(project.DelegateJobAwaitingReviewApproval)
	j.LineageID = lineageID
	j.StepID = stepID
	j.Output = output
	m.jobs[lease.JobID] = j
	return nil
}

func (m *memJobStore) ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error {
	j, ok := m.jobs[id]
	if !ok {
		return delegate_jobs.ErrNotFound
	}
	if awaitingReview {
		j.State = string(project.DelegateJobAwaitingReviewApproval)
	} else {
		j.State = string(project.DelegateJobDone)
	}
	j.LineageID = lineageID
	j.StepID = stepID
	j.Output = output
	m.jobs[id] = j
	return nil
}

// TestTaskStatusJobMeasuresTheJobStateInEveryState is the S7 acceptance
// table: task_status with source job must report the job state, role,
// provider, model, lineage id and summary (error or truncated output) in
// each of the four states.
func TestTaskStatusJobMeasuresTheJobStateInEveryState(t *testing.T) {
	tests := []struct {
		name       string
		job        project.DelegateJob
		wantStatus string
		wantTitle  string
		wantRole   string
		wantProv   string
		wantModel  string
		wantLin    string
		wantSumm   string
		wantPrio   int
	}{
		{
			name:       "queued",
			job:        project.DelegateJob{ID: "j-queued", Role: "implementer", Provider: "mock", Model: "a-model", Task: "queued task", State: string(project.DelegateJobQueued), Priority: 3},
			wantStatus: "queued",
			wantTitle:  "queued task",
			wantRole:   "implementer",
			wantProv:   "mock",
			wantModel:  "a-model",
			wantPrio:   3,
		},
		{
			name:       "running",
			job:        project.DelegateJob{ID: "j-running", Role: "implementer", Provider: "mock", Model: "a-model", Task: "running task", State: string(project.DelegateJobRunning), LineageID: "lin-run"},
			wantStatus: "running",
			wantTitle:  "running task",
			wantRole:   "implementer",
			wantProv:   "mock",
			wantModel:  "a-model",
			wantLin:    "lin-run",
		},
		{
			name:       "done carries the truncated output",
			job:        project.DelegateJob{ID: "j-done", Role: "implementer", Provider: "mock", Model: "a-model", Task: "done task", State: string(project.DelegateJobDone), LineageID: "lin-done", Output: strings.Repeat("x", 300)},
			wantStatus: "done",
			wantTitle:  "done task",
			wantRole:   "implementer",
			wantProv:   "mock",
			wantModel:  "a-model",
			wantLin:    "lin-done",
			wantSumm:   strings.Repeat("x", 200) + "…",
		},
		{
			name:       "failed carries the error",
			job:        project.DelegateJob{ID: "j-failed", Role: "reviewer", Provider: "mock", Model: "b-model", Task: "failed task", State: string(project.DelegateJobFailed), Error: "Junie could not authenticate", ResultCode: "provider_auth_failed", LineageID: "lin-auth"},
			wantStatus: "failed",
			wantTitle:  "failed task",
			wantRole:   "reviewer",
			wantProv:   "mock",
			wantModel:  "b-model",
			wantSumm:   "Junie could not authenticate",
			wantLin:    "lin-auth",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Addr: "127.0.0.1:0", Token: probeToken, Jobs: newMemJobStore(tc.job)}
			out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: tc.job.ID})
			if err != nil {
				t.Fatalf("taskStatus job: %v", err)
			}
			if out.JobID != tc.job.ID || out.ResultCode != tc.job.ResultCode {
				t.Fatalf("job metadata: %+v", out)
			}
			if out.Status != tc.wantStatus {
				t.Fatalf("status=%q want %q", out.Status, tc.wantStatus)
			}
			if out.Title != tc.wantTitle {
				t.Fatalf("title=%q want %q", out.Title, tc.wantTitle)
			}
			if out.Role != tc.wantRole || out.Provider != tc.wantProv || out.Model != tc.wantModel {
				t.Fatalf("role/provider/model=%q/%q/%q want %q/%q/%q", out.Role, out.Provider, out.Model, tc.wantRole, tc.wantProv, tc.wantModel)
			}
			if out.Priority != tc.wantPrio {
				t.Fatalf("priority=%d want %d", out.Priority, tc.wantPrio)
			}
			if out.LineageID != tc.wantLin {
				t.Fatalf("lineage=%q want %q", out.LineageID, tc.wantLin)
			}
			if out.Summary != tc.wantSumm {
				t.Fatalf("summary=%q want %q", out.Summary, tc.wantSumm)
			}
		})
	}
}

// TestTaskStatusJobExposesExecutionBudget is S7: a job reports its per-attempt
// budget even when disabled, and a deadline only when it is bounded and the
// attempt has started. Unknown values stay nil instead of becoming zero.
func TestTaskStatusJobExposesExecutionBudget(t *testing.T) {
	started := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	job := project.DelegateJob{
		ID: "j-budget", Role: "implementer", State: string(project.DelegateJobRunning),
		ExecutionTimeoutMS: 90_000, StartedAt: started,
	}
	cfg := Config{Addr: "127.0.0.1:0", Token: probeToken, Jobs: newMemJobStore(job)}
	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: job.ID})
	if err != nil {
		t.Fatalf("taskStatus job: %v", err)
	}
	if out.ExecutionTimeoutMS == nil || *out.ExecutionTimeoutMS != 90_000 {
		t.Fatalf("execution_timeout_ms = %v, want 90000", out.ExecutionTimeoutMS)
	}
	if out.ExecutionDeadline == nil || !out.ExecutionDeadline.Equal(started.Add(90*time.Second)) {
		t.Fatalf("execution_deadline = %v, want the claim plus 90s", out.ExecutionDeadline)
	}

	queued := project.DelegateJob{ID: "j-budget-queued", State: string(project.DelegateJobQueued)}
	cfg.Jobs = newMemJobStore(queued)
	out, err = taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: queued.ID})
	if err != nil {
		t.Fatalf("taskStatus queued job: %v", err)
	}
	if out.ExecutionTimeoutMS == nil || *out.ExecutionTimeoutMS != 0 || out.ExecutionDeadline != nil {
		t.Fatalf("queued budget = %v/%v, want a known 0 and no deadline", out.ExecutionTimeoutMS, out.ExecutionDeadline)
	}
}

func TestTaskStatusJobWithLineagePopulatesCurrentStepAndSteps(t *testing.T) {
	sink := newMemorySink()
	lin := &orchdomain.Lineage{
		ID:     "lin-prog",
		Task:   "progress task",
		State:  domain.StateImplementing,
		Status: orchdomain.StatusInProgress,
		Steps: []*orchdomain.StepRecord{
			{StepID: "step_prev", Kind: orchdomain.StepKindImplementer, Output: "done"},
		},
	}
	lin.SetCurrentStep("step_now", orchdomain.StepKindLens, orchdomain.LensSpecsContract, time.Now().UTC())
	sink.Save(context.Background(), lin)

	job := project.DelegateJob{
		ID:        "j-prog",
		Role:      "implementer",
		Provider:  "mock",
		Model:     "a-model",
		Task:      "progress task",
		State:     string(project.DelegateJobRunning),
		LineageID: "lin-prog",
	}

	cfg := Config{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
		Jobs:  newMemJobStore(job),
		Sink:  sink,
	}

	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: "j-prog"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.CurrentStep == nil {
		t.Fatal("expected current_step in task_status output for running job")
	}
	if out.CurrentStep.StepID != "step_now" || out.CurrentStep.Kind != "lens" || out.CurrentStep.Lens != "specs-contract" {
		t.Errorf("unexpected current_step: %+v", out.CurrentStep)
	}
	if len(out.Steps) != 1 || out.Steps[0].StepID != "step_prev" {
		t.Errorf("unexpected steps: %+v", out.Steps)
	}
}

func TestTaskStatusJobWithoutStoreOrJob(t *testing.T) {
	tests := []struct {
		name   string
		cfg    Config
		taskID string
		want   string
	}{
		{name: "no store", cfg: Config{Jobs: nil}, taskID: "x", want: "no job store"},
		{name: "unknown job", cfg: Config{Jobs: newMemJobStore()}, taskID: "missing", want: "not found"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := taskStatus(context.Background(), tc.cfg, TaskStatusInput{Source: "job", TaskID: tc.taskID})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want containing %q", err, tc.want)
			}
			if err != nil && errors.Is(err, delegate_jobs.ErrNotFound) {
				t.Fatalf("internal sentinel leaked: %v", err)
			}
		})
	}
}

func writeJobLogForTest(t *testing.T, dir, jobID, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, jobID+".log"), []byte(content), 0o600); err != nil {
		t.Fatalf("write job log: %v", err)
	}
}

// TestTaskStatusJobLiveTailRunning verifies S1: running jobs surface recent_output.
func TestTaskStatusJobLiveTailRunning(t *testing.T) {
	dir := t.TempDir()
	var sb strings.Builder
	for i := 1; i <= 30; i++ {
		sb.WriteString("log line ")
		if i < 10 {
			sb.WriteString("0")
		}
		sb.WriteString(itoa(i))
		sb.WriteString("\n")
	}
	jobID := "job-live-1"
	writeJobLogForTest(t, dir, jobID, sb.String())

	job := project.DelegateJob{ID: jobID, Role: "implementer", Provider: "mock", Model: "a-model", Task: "running task", State: string(project.DelegateJobRunning)}
	cfg := Config{Addr: "127.0.0.1:0", Token: probeToken, Jobs: newMemJobStore(job), JobLogDir: dir}
	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: jobID})
	if err != nil {
		t.Fatalf("taskStatus job live tail: %v", err)
	}
	if out.RecentOutput == "" {
		t.Fatal("recent_output is empty for running job with log")
	}
	if !strings.Contains(out.RecentOutput, "log line 30") {
		t.Errorf("recent_output should contain last line, got %q", out.RecentOutput)
	}
	if strings.Contains(out.RecentOutput, "log line 01") {
		t.Errorf("recent_output should be trailing lines only (20), got %q", out.RecentOutput)
	}
	if out.ProgressPhase != "running" {
		t.Errorf("progress_phase = %q, want running", out.ProgressPhase)
	}
	if out.LastActivity == "" || !strings.Contains(out.LastActivity, "log line 30") {
		t.Errorf("last_activity = %q, want last log line", out.LastActivity)
	}
}

// TestTaskStatusJobProgressPhases maps job states to progress_phase values.
func TestTaskStatusJobProgressPhases(t *testing.T) {
	tests := []struct {
		name  string
		state string
		want  string
	}{
		{"queued", string(project.DelegateJobQueued), "queued"},
		{"running", string(project.DelegateJobRunning), "running"},
		{"done", string(project.DelegateJobDone), "completed"},
		{"failed", string(project.DelegateJobFailed), "failed"},
		{"expired", string(project.DelegateJobExpired), "failed"},
		{"needs_input", string(project.DelegateJobNeedsInput), "waiting_for_input"},
		{"awaiting_review_approval", string(project.DelegateJobAwaitingReviewApproval), "waiting_for_input"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			jobID := "job-phase-" + tc.name
			job := project.DelegateJob{ID: jobID, Role: "implementer", Provider: "mock", Model: "a-model", Task: "t", State: tc.state}
			cfg := Config{Addr: "127.0.0.1:0", Token: probeToken, Jobs: newMemJobStore(job), JobLogDir: dir}
			out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: jobID})
			if err != nil {
				t.Fatalf("taskStatus: %v", err)
			}
			if out.ProgressPhase != tc.want {
				t.Fatalf("progress_phase = %q, want %q", out.ProgressPhase, tc.want)
			}
			if out.RecentOutput != "" {
				t.Fatalf("recent_output = %q, want empty for missing log", out.RecentOutput)
			}
		})
	}
}

// TestTaskStatusJobMissingLogFallsBack verifies missing log never fails the tool.
func TestTaskStatusJobMissingLogFallsBack(t *testing.T) {
	dir := t.TempDir()
	jobID := "job-nolog-1"
	job := project.DelegateJob{ID: jobID, Role: "implementer", Provider: "mock", Model: "a-model", Task: "t", State: string(project.DelegateJobRunning), Output: "some output"}
	cfg := Config{Addr: "127.0.0.1:0", Token: probeToken, Jobs: newMemJobStore(job), JobLogDir: dir}
	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "job", TaskID: jobID})
	if err != nil {
		t.Fatalf("taskStatus must not fail on missing log: %v", err)
	}
	if out.RecentOutput != "" {
		t.Errorf("recent_output = %q, want empty", out.RecentOutput)
	}
	if out.LastActivity == "" {
		t.Errorf("last_activity should fall back to summary, got empty (summary=%q)", out.Summary)
	}
	if out.ProgressPhase == "" {
		t.Errorf("progress_phase should be populated even without log")
	}
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}

func (m *memJobStore) FailProvider(context.Context, delegate_jobs.Lease, string, string, string, time.Time) error {
	return errors.New("unexpected FailProvider")
}
