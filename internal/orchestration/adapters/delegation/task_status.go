// Package delegation contains shared delegation contracts and operations.
//
// This file adds the task_status inspection tool: a read-only tool that lets
// any MCP client consult the state and results of an asynchronous task — a
// local lineage or a delegation job — without shelling out to curl or ad-hoc
// commands.
package delegation

import (
	"context"
	"fmt"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"os"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// TaskStatusInput is the input of the task_status tool.
type TaskStatusInput struct {
	// Source is the system to query: "lineage" (a local bbolt lineage), or
	// "job" (a delegation job enqueued in the store). The client names a source, never
	// a runtime or a binary.
	Source string `json:"source" jsonschema:"the source to query: \"lineage\" or \"job\""`
	TaskID string `json:"task_id" jsonschema:"the identifier of the local lineage or delegation job"`
}

// StepSummary represents a sealed step in task_status output.
type StepSummary struct {
	StepID string `json:"step_id" jsonschema:"the identifier of the sealed step"`
	Kind   string `json:"kind" jsonschema:"the kind of step (e.g. implementer, lens, correction)"`
	Lens   string `json:"lens,omitempty" jsonschema:"the review lens perspective, if applicable"`
}

// CurrentStepSummary represents an in-flight step currently being executed.
type CurrentStepSummary struct {
	StepID    string `json:"step_id" jsonschema:"the identifier of the running step"`
	Kind      string `json:"kind" jsonschema:"the kind of the running step"`
	Lens      string `json:"lens,omitempty" jsonschema:"the review lens, if applicable"`
	StartedAt string `json:"started_at" jsonschema:"the ISO 8601 timestamp when this step started"`
}

// TaskStatusOutput is the structured answer of the task_status tool.
type TaskStatusOutput struct {
	JobID        string              `json:"job_id,omitempty" jsonschema:"the identifier of the delegation job"`
	ResultCode   string              `json:"result_code,omitempty" jsonschema:"the provider failure code"`
	CancelReason string              `json:"cancel_reason,omitempty" jsonschema:"the sanitized motive recorded when the job was cancelled"`
	Status       string              `json:"status" jsonschema:"the current state: \"queued\", \"running\", \"done\" or \"failed\" for a job; \"in_progress\", \"completed\" or \"failed\" otherwise"`
	Title        string              `json:"title" jsonschema:"the title or description of the task"`
	URL          string              `json:"url,omitempty" jsonschema:"the tracking URL, if any (e.g. a Jules session link)"`
	Summary      string              `json:"summary" jsonschema:"the last activity or current state description"`
	Artifacts    []string            `json:"artifacts,omitempty" jsonschema:"modified files, diffs or PR references, if any"`
	CurrentStep  *CurrentStepSummary `json:"current_step,omitempty" jsonschema:"the in-flight step currently running, if any"`
	Steps        []StepSummary       `json:"steps,omitempty" jsonschema:"the sealed steps completed so far"`
	// Role/Provider/Model/LineageID are set for source=job.
	Role      string `json:"role,omitempty" jsonschema:"the role of the delegation job"`
	Provider  string `json:"provider,omitempty" jsonschema:"the provider of the delegation job"`
	Model     string `json:"model,omitempty" jsonschema:"the model of the delegation job"`
	Priority  int    `json:"priority,omitempty" jsonschema:"the claim priority of the delegation job"`
	LineageID string `json:"lineage_id,omitempty" jsonschema:"the lineage of the delegation job, when executed"`
	// Question and UserAnswer are populated when state is needs_input or resumed.
	Question    string                   `json:"question,omitempty" jsonschema:"pending question requiring user decision (when needs_input)"`
	Options     []sdomain.QuestionOption `json:"options,omitempty"`
	MultiSelect bool                     `json:"multi_select,omitempty"`
	UserAnswer  string                   `json:"user_answer,omitempty" jsonschema:"user response provided to continue work"`
	// RecentOutput, LastActivity and ProgressPhase are set for source=job:
	// RecentOutput is the trailing lines of the per-job log, LastActivity
	// the last log line (or summary fallback), ProgressPhase the
	// operational stage derived from the job state and current step.
	RecentOutput  string `json:"recent_output,omitempty" jsonschema:"the trailing lines of the per-job log for a delegation job (live output tail)"`
	LastActivity  string `json:"last_activity,omitempty" jsonschema:"high-level summary of the last action of the delegation job"`
	ProgressPhase string `json:"progress_phase,omitempty" jsonschema:"operational stage of the delegation job: queued, running, testing, completed or failed"`
	// LastActivityAt, Heartbeat and Review complete the live view of a job.
	LastActivityAt *time.Time    `json:"last_activity_at,omitempty" jsonschema:"when the job log was last written: how fresh last_activity is"`
	Heartbeat      *JobHeartbeat `json:"heartbeat,omitempty" jsonschema:"the worker lease of a running job: alive while the worker keeps renewing it"`
	Review         string        `json:"review,omitempty" jsonschema:"the review verdict of the job's lineage (e.g. approved, escalated), once there is one"`
	// ExecutionTimeoutMS and ExecutionDeadline are set for source=job: the
	// per-attempt budget (0 disables it) and its deadline. Both are pointers so
	// an unknown value is omitted instead of reported as zero.
	ExecutionTimeoutMS *int64     `json:"execution_timeout_ms,omitempty" jsonschema:"the per-attempt execution budget in milliseconds (0 disables it)"`
	ExecutionDeadline  *time.Time `json:"execution_deadline,omitempty" jsonschema:"when the current attempt's budget expires; absent when unbounded or unknown"`
	// ExecutionBudget is the ledger report, omitted when not projected.
	ExecutionBudget *sdomain.ExecutionReport `json:"execution_budget,omitempty" jsonschema:"execution budget, consumed and remaining (measured, estimated or unknown)"`
}

// JobHeartbeat is the lease a worker renews while it runs a job.
type JobHeartbeat struct {
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	Alive          bool      `json:"alive"`
}

// StatusSourceOf tells a job id ("job-…") from a lineage id.
func StatusSourceOf(id string) string {
	if strings.HasPrefix(strings.TrimSpace(id), "job-") {
		return "job"
	}
	return "lineage"
}

// TaskStatusOutput is the structured status shared by the MCP and CLI adapters.

// TaskStatus maps a status request to the same read-only projection used by
// the MCP tool.
func TaskStatus(ctx context.Context, cfg Config, source, taskID string) (TaskStatusOutput, error) {
	return taskStatus(ctx, cfg, TaskStatusInput{Source: source, TaskID: taskID})
}

// taskStatus maps a task_status request to a local lineage or delegation job,
// returning a typed, read-only status report.
func taskStatus(ctx context.Context, cfg Config, in TaskStatusInput) (TaskStatusOutput, error) {
	source := strings.TrimSpace(in.Source)
	taskID := strings.TrimSpace(in.TaskID)
	if source == "" {
		return TaskStatusOutput{}, fmt.Errorf("task_status: source is required (\"lineage\" or \"job\")")
	}
	if taskID == "" {
		return TaskStatusOutput{}, fmt.Errorf("task_status: task_id is required")
	}

	switch source {
	case "lineage":
		return taskStatusFromLineage(ctx, cfg.Sink, taskID)
	case "job":
		return taskStatusFromJob(ctx, cfg.Jobs, cfg.Sink, taskID, cfg.JobLogDir)
	default:
		return TaskStatusOutput{}, fmt.Errorf("task_status: unknown source %q; supported sources are \"lineage\" and \"job\"", source)
	}
}

// taskStatusFromLineage consults a local bbolt lineage and maps its state to
// TaskStatusOutput.
func taskStatusFromLineage(ctx context.Context, sink run_flow.LineageSink, lineageID string) (TaskStatusOutput, error) {
	if sink == nil {
		return TaskStatusOutput{}, fmt.Errorf("task_status: the server has no lineage sink configured")
	}

	lineage, err := sink.Load(ctx, lineageID)
	if err != nil {
		return TaskStatusOutput{}, fmt.Errorf("task_status: read lineage %q: %w", lineageID, err)
	}
	if lineage == nil {
		return TaskStatusOutput{}, fmt.Errorf("task_status: lineage %q not found", lineageID)
	}

	out := TaskStatusOutput{
		Status:    mapLineageState(lineage.State),
		Title:     lineage.Task,
		Summary:   string(lineage.Status),
		Artifacts: lineageArtifacts(lineage),
	}

	populateLineageSteps(&out, lineage)
	return out, nil
}

// taskStatusFromJob reads the state of a delegation job from the job store,
// plus the trailing lines of its per-job log as recent_output.
func taskStatusFromJob(ctx context.Context, jobs JobStore, sink run_flow.LineageSink, taskID string, jobLogDir string) (TaskStatusOutput, error) {
	if jobs == nil {
		return TaskStatusOutput{}, fmt.Errorf("task_status: the server has no job store configured for background delegation")
	}
	job, err := jobs.Get(ctx, taskID)
	if err != nil {
		if err == delegate_jobs.ErrNotFound {
			return TaskStatusOutput{}, fmt.Errorf("task_status: job %q not found", taskID)
		}
		return TaskStatusOutput{}, fmt.Errorf("task_status: read job %q: %w", taskID, err)
	}
	summary := ""
	if job.Error != "" {
		summary = job.Error
	} else if job.Output != "" {
		summary = truncate(job.Output, 200)
	}
	out := TaskStatusOutput{
		Status:       job.State,
		JobID:        job.ID,
		Title:        job.Task,
		Summary:      summary,
		Role:         job.Role,
		Provider:     job.Provider,
		Model:        job.Model,
		Priority:     job.Priority,
		LineageID:    job.LineageID,
		ResultCode:   job.ResultCode,
		CancelReason: job.CancelReason,
		Question:     job.Question, Options: job.Options, MultiSelect: job.MultiSelect,
		UserAnswer: job.UserAnswer,
	}
	out.ExecutionTimeoutMS, out.ExecutionDeadline = jobExecutionBudget(job)

	if job.LineageID != "" && sink != nil {
		if lin, err := sink.Load(ctx, job.LineageID); err == nil && lin != nil {
			populateLineageSteps(&out, lin)
			out.Review = string(lin.Status)
		}
	}
	if job.State == string(project.DelegateJobRunning) && !job.LeaseExpiresAt.IsZero() {
		out.Heartbeat = &JobHeartbeat{LeaseExpiresAt: job.LeaseExpiresAt, Alive: job.LeaseExpiresAt.After(time.Now())}
	}
	out.LastActivityAt = jobLogModTime(jobLogDir, taskID)

	// Live tail: read the per-job log. Missing or unreadable logs fall back
	// to empty without failing the tool (TailLog already degrades to "").
	recent := readJobTail(jobLogDir, taskID)
	out.RecentOutput = recent
	out.ProgressPhase = mapJobProgressPhase(job.State, out.CurrentStep)
	out.LastActivity = deriveLastActivity(recent, summary, job.State, job.Role)

	return out, nil
}

// jobLogModTime is when the job log was last written, or nil without a log.
func jobLogModTime(jobLogDir, jobID string) *time.Time {
	var path string
	var err error
	if strings.TrimSpace(jobLogDir) != "" {
		path, err = delegate_jobs.JobLogPathInDir(jobLogDir, jobID)
	} else {
		path, err = delegate_jobs.JobLogPath(jobID)
	}
	if err != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	t := info.ModTime()
	return &t
}

// readJobTail returns the trailing lines of taskID's log. jobLogDir empty
// means the default delegate_jobs directory.
func readJobTail(jobLogDir, taskID string) string {
	var tail string
	var err error
	if strings.TrimSpace(jobLogDir) != "" {
		tail, err = delegate_jobs.TailLogInDir(jobLogDir, taskID, delegate_jobs.DefaultRecentOutputLines)
	} else {
		tail, err = delegate_jobs.TailLog(taskID, delegate_jobs.DefaultRecentOutputLines)
	}
	if err != nil {
		return ""
	}
	return tail
}

// mapJobProgressPhase maps a job state to the operational stage reported as
// progress_phase. A running job whose current step is a lens (review) is in
// its testing phase.
func mapJobProgressPhase(state string, curr *CurrentStepSummary) string {
	switch state {
	case "queued":
		return "queued"
	case "needs_input", "awaiting_review_approval":
		return "waiting_for_input"
	case "running":
		if curr != nil && curr.Kind == "lens" {
			return "testing"
		}
		return "running"
	case "done", "skipped":
		return "completed"
	case "failed", "expired":
		return "failed"
	default:
		if state == "" {
			return "queued"
		}
		return state
	}
}

// deriveLastActivity picks the last log line when available, else the job
// summary, else a state/role description so the field is never empty for a
// known job.
func deriveLastActivity(tail, summary, state, role string) string {
	if last := lastLogLine(tail); last != "" {
		return last
	}
	if summary != "" {
		return summary
	}
	if role != "" {
		return fmt.Sprintf("job %s (%s)", state, role)
	}
	if state != "" {
		return "job " + state
	}
	return ""
}

// lastLogLine returns the last non-empty line of tail, or "".
func lastLogLine(tail string) string {
	trimmed := strings.TrimSpace(tail)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func populateLineageSteps(out *TaskStatusOutput, lineage *orchdomain.Lineage) {
	if lineage.ReviewPauseReason != "" {
		out.Summary = lineage.ReviewPauseReason
	}
	if out.ExecutionBudget == nil {
		report := sdomain.NewExecutionReport(lineage.ExecutionBudgetInForce(), lineage.ExecutionUsage())
		if report.Used.Turns > 0 || !report.Budget.IsZero() {
			out.ExecutionBudget = &report
		}
	}
	if curr := lineage.CurrentStepInfo(); curr != nil {
		out.CurrentStep = &CurrentStepSummary{
			StepID:    curr.StepID,
			Kind:      string(curr.Kind),
			Lens:      string(curr.Lens),
			StartedAt: curr.StartedAt.Format("2006-01-02T15:04:05Z07:00"),
		}
	}
	steps := lineage.StepsList()
	if len(steps) > 0 {
		out.Steps = make([]StepSummary, 0, len(steps))
		for _, s := range steps {
			out.Steps = append(out.Steps, StepSummary{
				StepID: s.StepID,
				Kind:   string(s.Kind),
				Lens:   string(s.Lens),
			})
		}
	}
}

// mapLineageState maps a lineage domain state to a task_status status.
func mapLineageState(state sdomain.State) string {
	switch state {
	case sdomain.StateNeedsInput:
		return "needs_input"
	case sdomain.StateApproved:
		return "completed"
	case sdomain.StateInvalidated, sdomain.StateEscalated:
		return "failed"
	case sdomain.StatePlanning, sdomain.StateImplementing,
		sdomain.StateReviewing, sdomain.StateCorrectionRequired,
		sdomain.StateAwaitingPlanApproval:
		return "in_progress"
	default:
		return "in_progress"
	}
}

// lineageArtifacts extracts the artifact references from a lineage's steps.
func lineageArtifacts(lineage *orchdomain.Lineage) []string {
	var out []string
	for _, step := range lineage.StepsList() {
		if step.Output != "" {
			out = append(out, step.StepID+": "+truncate(step.Output, 80))
		}
	}
	return out
}

// truncate shortens s to at most n runes, appending an ellipsis when it cuts.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
