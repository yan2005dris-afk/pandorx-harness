// Package delegation contains shared delegation contracts and operations.
package delegation

import (
	"context"
	"fmt"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"strings"
	"time"

	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// WaitTaskInput is the input of the wait_task tool.
type WaitTaskInput struct {
	// JobID is the identifier of the delegation job to wait on. Required.
	JobID string `json:"job_id" jsonschema:"the identifier of the delegation job to wait on"`

	// TimeoutSeconds is the maximum time to wait, in seconds. Optional;
	// defaults to 900 (15 minutes).
	TimeoutSeconds int `json:"timeout_seconds,omitempty" jsonschema:"maximum wait time in seconds (default 900)"`

	// PollIntervalSeconds is how often the job state is re-read, in seconds.
	// Optional; defaults to 1.
	PollIntervalSeconds int `json:"poll_interval_seconds,omitempty" jsonschema:"poll interval in seconds (default 1)"`
}

// WaitTaskOutput is the structured answer of the wait_task tool.
type WaitTaskOutput struct {
	Question     string                   `json:"question,omitempty"`
	Options      []sdomain.QuestionOption `json:"options,omitempty"`
	MultiSelect  bool                     `json:"multi_select,omitempty"`
	ResultCode   string                   `json:"result_code,omitempty" jsonschema:"the provider failure code"`
	CancelReason string                   `json:"cancel_reason,omitempty" jsonschema:"the sanitized motive recorded when the job was cancelled"`
	JobID        string                   `json:"job_id" jsonschema:"the identifier of the delegation job"`
	State        string                   `json:"state" jsonschema:"the final state of the job"`
	Task         string                   `json:"task,omitempty" jsonschema:"the task description"`
	Role         string                   `json:"role,omitempty" jsonschema:"the role that ran the job"`
	Provider     string                   `json:"provider,omitempty" jsonschema:"the provider that ran the job"`
	Model        string                   `json:"model,omitempty" jsonschema:"the model that ran the job"`
	Output       string                   `json:"output,omitempty" jsonschema:"the worker output, when the job succeeded"`
	Error        string                   `json:"error,omitempty" jsonschema:"the error message, when the job failed"`
	LineageID    string                   `json:"lineage_id,omitempty" jsonschema:"the lineage identifier, when executed"`
	StepID       string                   `json:"step_id,omitempty" jsonschema:"the step identifier, when executed"`
	// ExecutionTimeoutMS is the per-attempt budget (0 disables it). It is a
	// pointer so an unknown value is omitted instead of reported as zero.
	ExecutionTimeoutMS *int64     `json:"execution_timeout_ms,omitempty" jsonschema:"the per-attempt execution budget in milliseconds (0 disables it)"`
	ExecutionDeadline  *time.Time `json:"execution_deadline,omitempty" jsonschema:"when the current attempt's budget expires; absent when unbounded or unknown"`
}

// jobExecutionBudget returns the durable per-attempt budget and, when the
// attempt is bounded and has started, its deadline. Pointers keep "unknown"
// (nil) distinct from "disabled" (0).
func jobExecutionBudget(job *project.DelegateJob) (timeoutMS *int64, deadline *time.Time) {
	ms := job.ExecutionTimeoutMS
	timeoutMS = &ms
	if ms <= 0 || job.StartedAt.IsZero() {
		return timeoutMS, nil
	}
	expires := job.StartedAt.Add(job.ExecutionTimeout())
	return timeoutMS, &expires
}

// isTerminalJobState reports whether the job state is terminal.
func isTerminalJobState(state string) bool {
	switch state {
	case string(project.DelegateJobDone),
		string(project.DelegateJobFailed),
		string(project.DelegateJobExpired),
		string(project.DelegateJobSkipped), string(project.DelegateJobCancelled),
		string(project.DelegateJobNeedsInput), string(project.DelegateJobAwaitingReviewApproval):
		return true
	}
	return false
}

// WaitTask polls cfg.Jobs.Get until the job reaches a terminal state or the
// timeout expires. It returns the final job payload on success.
func WaitTask(ctx context.Context, cfg Config, in WaitTaskInput) (WaitTaskOutput, error) {
	jobID := strings.TrimSpace(in.JobID)
	if jobID == "" {
		return WaitTaskOutput{}, fmt.Errorf("wait_task: job_id is required")
	}
	if cfg.Jobs == nil {
		return WaitTaskOutput{}, fmt.Errorf("wait_task: the server has no job store configured")
	}

	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 900 * time.Second
	}
	interval := time.Duration(in.PollIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = time.Second
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		job, err := cfg.Jobs.Get(ctx, jobID)
		if err != nil {
			if err == delegate_jobs.ErrNotFound {
				return WaitTaskOutput{}, fmt.Errorf("wait_task: job %q not found", jobID)
			}
			return WaitTaskOutput{}, fmt.Errorf("wait_task: read job %q: %w", jobID, err)
		}

		if isTerminalJobState(job.State) {
			return JobWaitResult(job), nil
		}

		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return WaitTaskOutput{}, fmt.Errorf("wait_task: job %q timed out after %v (state: %s)", jobID, timeout, job.State)
			}
			return WaitTaskOutput{}, fmt.Errorf("wait_task: job %q cancelled: %w", jobID, ctx.Err())
		case <-ticker.C:
		}
	}
}

// JobWaitResult maps a DelegateJob to the wait_task output.
func JobWaitResult(job *project.DelegateJob) WaitTaskOutput {
	timeoutMS, deadline := jobExecutionBudget(job)
	return WaitTaskOutput{
		JobID: job.ID, Question: job.Question, Options: job.Options, MultiSelect: job.MultiSelect,
		State:        job.State,
		Task:         job.Task,
		Role:         job.Role,
		Provider:     job.Provider,
		Model:        job.Model,
		Output:       job.Output,
		Error:        job.Error,
		LineageID:    job.LineageID,
		ResultCode:   job.ResultCode,
		CancelReason: job.CancelReason,
		StepID:       job.StepID,

		ExecutionTimeoutMS: timeoutMS,
		ExecutionDeadline:  deadline,
	}
}
