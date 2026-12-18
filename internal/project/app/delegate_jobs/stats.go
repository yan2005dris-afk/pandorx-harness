package delegate_jobs

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// UnknownText marks a dimension that was not recorded.
const UnknownText = "unknown"

// IntMetric is a measured integer. The zero value is unknown: Known=false
// means the value was not measured and must never be read as zero.
type IntMetric struct {
	Value int64
	Known bool
}

func KnownInt(value int64) IntMetric { return IntMetric{Value: value, Known: true} }

// MarshalJSON encodes an unknown metric as null, never as 0.
func (m IntMetric) MarshalJSON() ([]byte, error) {
	if !m.Known {
		return []byte("null"), nil
	}
	return json.Marshal(m.Value)
}

func (m IntMetric) String() string {
	if !m.Known {
		return UnknownText
	}
	return strconv.FormatInt(m.Value, 10)
}

type CauseCount struct {
	Cause string `json:"cause"`
	Count int64  `json:"count"`
}

// AttemptStats is one accepted claim, identified by delegation_attempts.id and
// correlated with the journal by (job_id, lease_generation). Provider and
// model are the effective ones the attempt recorded, or UnknownText.
type AttemptStats struct {
	AttemptID       string     `json:"attempt_id"`
	Number          int64      `json:"number"`
	LeaseGeneration int64      `json:"lease_generation"`
	Provider        string     `json:"provider"`
	Model           string     `json:"model"`
	State           string     `json:"state"`
	ErrorCode       string     `json:"error_code,omitempty"`
	ClaimedAt       time.Time  `json:"claimed_at"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	QueueWait       IntMetric  `json:"queue_wait_ms"`
	Execution       IntMetric  `json:"execution_ms"`
}

// JobStats is the read model of one Job: durable dimensions plus metrics
// projected from the journal, attempts, child ledger and sealed steps. Every
// metric is measured or unknown; none is defaulted to zero.
type JobStats struct {
	JobID      string     `json:"job_id"`
	Role       string     `json:"role"`
	State      string     `json:"state"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	AsOf       time.Time  `json:"as_of"`

	AttemptCount      IntMetric `json:"attempt_count"`
	RetryCount        IntMetric `json:"retry_count"`
	QueueWait         IntMetric `json:"queue_wait_ms"`
	Execution         IntMetric `json:"execution_ms"`
	TotalDuration     IntMetric `json:"total_duration_ms"`
	HumanWait         IntMetric `json:"human_wait_ms"`
	ChildJobs         IntMetric `json:"child_job_count"`
	Corrections       IntMetric `json:"correction_count"`
	ProviderErrors    IntMetric `json:"provider_error_count"`
	LeaseRecovery     IntMetric `json:"lease_recovery_count"`
	HeartbeatFailures IntMetric `json:"heartbeat_failure_count"`

	CauseCounts []CauseCount   `json:"cause_counts"`
	Attempts    []AttemptStats `json:"attempts"`
}

type StatsInput struct {
	Job         project.DelegateJob
	Attempts    []project.DelegateAttempt
	Events      []project.DelegateJobEvent
	ChildJobs   int64
	Corrections IntMetric
	AsOf        time.Time
}

func ProjectJobStats(in StatsInput) JobStats {
	asOf := in.AsOf
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	job := in.Job
	events := append([]project.DelegateJobEvent(nil), in.Events...)
	sort.Slice(events, func(i, j int) bool { return events[i].Cursor < events[j].Cursor })
	stats := JobStats{
		JobID: job.ID, Role: job.Role, State: job.State,
		CreatedAt: job.CreatedAt, AsOf: asOf,
		AttemptCount: KnownInt(int64(len(in.Attempts))), RetryCount: KnownInt(int64(job.RetryCount)),
		ChildJobs: KnownInt(in.ChildJobs), Corrections: in.Corrections,
		CauseCounts: countCauses(events), Attempts: make([]AttemptStats, 0, len(in.Attempts)),
	}
	if job.FinishedAt.IsZero() {
		stats.TotalDuration = durationMetric(job.CreatedAt, asOf)
	} else {
		finished := job.FinishedAt
		stats.FinishedAt = &finished
		stats.TotalDuration = durationMetric(job.CreatedAt, finished)
	}
	var queues, executions []IntMetric
	for i := range in.Attempts {
		attempt := in.Attempts[i]
		var previous *project.DelegateAttempt
		if i > 0 {
			previous = &in.Attempts[i-1]
		}
		entry := AttemptStats{
			AttemptID: attempt.ID, Number: attempt.Number, LeaseGeneration: attempt.LeaseGeneration,
			Provider: attempt.Provider, Model: attempt.Model,
			State: string(attempt.State), ErrorCode: attempt.ErrorCode,
			ClaimedAt: attempt.ClaimedAt, StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt,
			QueueWait: attemptQueueWait(previous, attempt, job.CreatedAt, events),
			Execution: attemptExecution(attempt),
		}
		if entry.Provider == "" {
			entry.Provider = UnknownText
		}
		if entry.Model == "" {
			entry.Model = UnknownText
		}
		if attempt.ErrorCode != "" {
			stats.ProviderErrors.Value++
		}
		queues = append(queues, entry.QueueWait)
		executions = append(executions, entry.Execution)
		stats.Attempts = append(stats.Attempts, entry)
	}
	stats.ProviderErrors.Known = true
	stats.HumanWait = humanWait(events)
	stats.QueueWait = sumMetrics(queues, false)
	if len(queues) == 0 {
		start := job.QueuedAt
		if start.IsZero() {
			start = job.CreatedAt
		}
		end := asOf
		if !job.FinishedAt.IsZero() {
			end = job.FinishedAt
		}
		stats.QueueWait = durationMetric(start, end)
	}
	stats.Execution = sumMetrics(executions, true)
	return stats
}

func attemptQueueWait(previous *project.DelegateAttempt, attempt project.DelegateAttempt, created time.Time, events []project.DelegateJobEvent) IntMetric {
	from := created
	if previous != nil {
		if previous.FinishedAt == nil {
			if resumed, ok := lastResumeBefore(events, attempt.ClaimedAt); ok {
				return durationMetric(resumed, attempt.ClaimedAt)
			}
			return IntMetric{}
		}
		from = *previous.FinishedAt
	}
	if resumed, ok := lastResumeBefore(events, attempt.ClaimedAt); ok && resumed.After(from) {
		from = resumed
	}
	return durationMetric(from, attempt.ClaimedAt)
}

func attemptExecution(attempt project.DelegateAttempt) IntMetric {
	if attempt.StartedAt == nil || attempt.FinishedAt == nil {
		return IntMetric{}
	}
	return durationMetric(*attempt.StartedAt, *attempt.FinishedAt)
}

func humanWait(events []project.DelegateJobEvent) IntMetric {
	var total time.Duration
	var pending *time.Time
	for i := range events {
		switch events[i].CauseCode {
		case project.JobEventCauseNeedsInput, project.JobEventCauseAwaitingReview:
			pending = &events[i].CreatedAt
		case project.JobEventCauseHumanAnswer, project.JobEventCauseChildCheckpoint, project.JobEventCauseSuspendedJobResolved:
			if pending != nil {
				total += events[i].CreatedAt.Sub(*pending)
				pending = nil
			}
		}
	}
	if pending != nil {
		return IntMetric{}
	}
	return KnownInt(total.Milliseconds())
}

func lastResumeBefore(events []project.DelegateJobEvent, limit time.Time) (time.Time, bool) {
	var latest time.Time
	found := false
	for _, event := range events {
		switch event.CauseCode {
		case project.JobEventCauseHumanAnswer, project.JobEventCauseChildCheckpoint, project.JobEventCauseSuspendedJobResolved:
		default:
			continue
		}
		if event.CreatedAt.After(limit) {
			continue
		}
		if !found || event.CreatedAt.After(latest) {
			latest, found = event.CreatedAt, true
		}
	}
	return latest, found
}

func countCauses(events []project.DelegateJobEvent) []CauseCount {
	counts := map[string]int64{}
	for _, event := range events {
		if event.CauseCode != "" {
			counts[event.CauseCode]++
		}
	}
	causes := make([]CauseCount, 0, len(counts))
	for cause, count := range counts {
		causes = append(causes, CauseCount{Cause: cause, Count: count})
	}
	sort.Slice(causes, func(i, j int) bool { return causes[i].Cause < causes[j].Cause })
	return causes
}

func durationMetric(from, to time.Time) IntMetric {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return IntMetric{}
	}
	return KnownInt(to.Sub(from).Milliseconds())
}

func sumMetrics(values []IntMetric, emptyKnown bool) IntMetric {
	if len(values) == 0 {
		if emptyKnown {
			return KnownInt(0)
		}
		return IntMetric{}
	}
	var total int64
	for _, value := range values {
		if !value.Known {
			return IntMetric{}
		}
		total += value.Value
	}
	return KnownInt(total)
}
