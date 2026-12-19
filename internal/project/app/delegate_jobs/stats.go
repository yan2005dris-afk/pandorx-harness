package delegate_jobs

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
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

// UnmarshalJSON decodes a measured metric; null (or absent) stays unknown.
func (m *IntMetric) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*m = IntMetric{}
		return nil
	}
	var value int64
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = KnownInt(value)
	return nil
}

func (m IntMetric) String() string {
	if !m.Known {
		return UnknownText
	}
	return strconv.FormatInt(m.Value, 10)
}

// BoolMetric is a measured flag. The zero value is unknown: Known=false means
// the flag was not recorded and must never be read as false.
type BoolMetric struct {
	Value bool
	Known bool
}

// MarshalJSON encodes an unknown flag as null, never as false.
func (m BoolMetric) MarshalJSON() ([]byte, error) {
	if !m.Known {
		return []byte("null"), nil
	}
	return json.Marshal(m.Value)
}

// UnmarshalJSON decodes a measured flag; null (or absent) stays unknown.
func (m *BoolMetric) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*m = BoolMetric{}
		return nil
	}
	var value bool
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = BoolMetric{Value: value, Known: true}
	return nil
}

func (m BoolMetric) String() string {
	if !m.Known {
		return UnknownText
	}
	return strconv.FormatBool(m.Value)
}

// FloatMetric is a measured float. The zero value is unknown: Known=false
// means the value was not measured and must never be read as zero.
type FloatMetric struct {
	Value float64
	Known bool
}

func KnownFloat(value float64) FloatMetric { return FloatMetric{Value: value, Known: true} }

// MarshalJSON encodes an unknown metric as null, never as 0.
func (m FloatMetric) MarshalJSON() ([]byte, error) {
	if !m.Known {
		return []byte("null"), nil
	}
	return json.Marshal(m.Value)
}

// UnmarshalJSON decodes a measured metric; null (or absent) stays unknown.
func (m *FloatMetric) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*m = FloatMetric{}
		return nil
	}
	var value float64
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = KnownFloat(value)
	return nil
}

func (m FloatMetric) String() string {
	if !m.Known {
		return UnknownText
	}
	return strconv.FormatFloat(m.Value, 'f', -1, 64)
}

// Usage aggregates measured token and cost values for one scope (the Job or
// one attempt). Field names mirror telemetry.Aggregation, but every sum is a
// metric: when no contributing step measured it the value is unknown (null),
// never zero. A measured count lower than Count means the sum is a lower
// bound because some steps did not report that value.
type Usage struct {
	TokensIn          IntMetric   `json:"tokens_in"`
	TokensInMeasured  int64       `json:"tokens_in_measured_count"`
	TokensOut         IntMetric   `json:"tokens_out"`
	TokensOutMeasured int64       `json:"tokens_out_measured_count"`
	TotalTokens       IntMetric   `json:"total_tokens"`
	CostUSD           FloatMetric `json:"cost_usd"`
	CostMeasured      int64       `json:"cost_measured_count"`
	// EstimatedTokens is the harness's own count, the one the ledger
	// enforces; the provider counts above are kept for reconciliation and
	// never decide (ADR 0046 D3). Count-EstimatedCount is unknown.
	EstimatedTokens IntMetric `json:"estimated_tokens"`
	EstimatedCount  int64     `json:"estimated_count"`
	Count           int64     `json:"count"`
}

// StepUsage is the measured usage of one sealed step. SealedAt is the durable
// step time used to attribute it to an attempt window, and StepID is the
// explicit link an attempt records when it closes.
type StepUsage struct {
	StepID            string
	SealedAt          time.Time
	TokensIn          int
	TokensOut         int
	CostUSD           float64
	TokensInMeasured  *bool
	TokensOutMeasured *bool
	CostMeasured      *bool
	// EstimatedTokens is the own count of the step, or zero when it is legacy.
	EstimatedTokens int
}

// addStepUsage applies the measurement rule telemetry already uses: an
// explicit flag wins, and a legacy nil flag counts only a non-zero value
// because a legacy zero cannot be known to have been measured. The rule is
// replicated instead of imported so project does not depend on telemetry.
func addStepUsage(usage *Usage, step StepUsage) {
	if metricMeasured(step.TokensInMeasured, step.TokensIn) {
		usage.TokensIn = addInt(usage.TokensIn, step.TokensIn)
		usage.TokensInMeasured++
		usage.TotalTokens = addInt(usage.TotalTokens, step.TokensIn)
	}
	if metricMeasured(step.TokensOutMeasured, step.TokensOut) {
		usage.TokensOut = addInt(usage.TokensOut, step.TokensOut)
		usage.TokensOutMeasured++
		usage.TotalTokens = addInt(usage.TotalTokens, step.TokensOut)
	}
	if metricMeasuredCost(step.CostMeasured, step.CostUSD) {
		usage.CostUSD = addFloat(usage.CostUSD, step.CostUSD)
		usage.CostMeasured++
	}
	if step.EstimatedTokens > 0 {
		usage.EstimatedTokens = addInt(usage.EstimatedTokens, step.EstimatedTokens)
		usage.EstimatedCount++
	}
	usage.Count++
}

// ExecutionEntry is the ledger contribution of one sealed step: the own
// estimate and the provider cost only when it was measured.
func (s StepUsage) ExecutionEntry() sdomain.ExecutionEntry {
	return sdomain.ExecutionEntry{
		StepID:          s.StepID,
		EstimatedTokens: s.EstimatedTokens,
		CostUSD:         s.CostUSD,
		CostMeasured:    metricMeasuredCost(s.CostMeasured, s.CostUSD),
	}
}

// ExecutionUsage projects the Job aggregate onto the ledger's view: turns are
// sealed steps, tokens the own estimates and cost the measured one. What no
// step measured stays unknown, never a claimed zero (ADR 0046 D2/D3).
func (u Usage) ExecutionUsage() sdomain.ExecutionUsage {
	out := sdomain.ExecutionUsage{
		Turns:        int(u.Count),
		Unverified:   int(u.Count - u.EstimatedCount),
		CostMeasured: int(u.CostMeasured),
	}
	if u.EstimatedTokens.Known {
		out.Tokens = int(u.EstimatedTokens.Value)
	}
	if u.CostUSD.Known {
		out.CostUSD = u.CostUSD.Value
	}
	return out
}

func metricMeasured(flag *bool, value int) bool {
	if flag != nil {
		return *flag
	}
	return value != 0
}

func metricMeasuredCost(flag *bool, value float64) bool {
	if flag != nil {
		return *flag
	}
	return value != 0
}

func addInt(metric IntMetric, value int) IntMetric {
	return KnownInt(metric.Value + int64(value))
}

func addFloat(metric FloatMetric, value float64) FloatMetric {
	return KnownFloat(metric.Value + value)
}

// RetryDetail is the parsed audit payload of the retry_scheduled event that
// preceded an attempt. A field absent from the payload is unknown, never zero;
// a truncated or invalid payload leaves every field unknown.
type RetryDetail struct {
	Source     string     `json:"source,omitempty"`
	Delay      IntMetric  `json:"delay_ms"`
	RetryAfter IntMetric  `json:"retry_after_ms"`
	Jitter     IntMetric  `json:"jitter_ms"`
	Capped     BoolMetric `json:"capped"`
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
	Worker          string     `json:"worker"`
	Provider        string     `json:"provider"`
	Model           string     `json:"model"`
	State           string     `json:"state"`
	ErrorCode       string     `json:"error_code,omitempty"`
	ClaimedAt       time.Time  `json:"claimed_at"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	QueueWait       IntMetric  `json:"queue_wait_ms"`
	Execution       IntMetric  `json:"execution_ms"`
	// Retry is the scheduling breakdown recorded after the previous attempt.
	// It is nil for the first attempt or when no retry was scheduled.
	Retry *RetryDetail `json:"retry,omitempty"`
	// Usage is the measured token and cost usage attributed to this attempt.
	// It is unknown when no step measured it, and fully unknown when
	// UsageAmbiguous is set.
	Usage Usage `json:"usage"`
	// UsageAmbiguous reports that the attempt's steps could not be attributed
	// uniquely (overlapping or incomplete attempt windows); Usage is then
	// unknown, never a partial sum.
	UsageAmbiguous bool `json:"usage_ambiguous,omitempty"`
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

	// Usage is the Job total from its lineage set. It is independent of the
	// per-attempt split, so it stays complete even when an attempt is
	// ambiguous.
	Usage Usage `json:"usage"`

	// ExecutionBudget is the additive execution view of the Job: the durable
	// budget, the ledger consumption and the remaining caps, with measured,
	// estimated and unknown kept apart (ADR 0046 D7).
	ExecutionBudget sdomain.ExecutionReport `json:"execution_budget"`

	// Steps are the durable rows Usage was projected from, kept out of the
	// report so the next attempt can seed its ledger with them.
	Steps []StepUsage `json:"-"`

	CauseCounts []CauseCount   `json:"cause_counts"`
	Attempts    []AttemptStats `json:"attempts"`
}

type StatsInput struct {
	Job         project.DelegateJob
	Attempts    []project.DelegateAttempt
	Events      []project.DelegateJobEvent
	Steps       []StepUsage
	ChildJobs   int64
	Corrections IntMetric
	AsOf        time.Time
}

// attemptWindow is the interval a step can be attributed to. An attempt that
// never started has no window; a running attempt is bounded by asOf and is
// incomplete, so a step inside it is ambiguous instead of attributed.
type attemptWindow struct {
	valid    bool
	complete bool
	start    time.Time
	end      time.Time
}

// attributeUsage computes the Job total from every sealed step of its lineage
// set and attributes each step to at most one attempt. A step named by
// attempt.step_id is explicit and wins; otherwise it belongs to the single
// complete window containing sealed_at. Overlapping windows, or an incomplete
// one, mark every candidate attempt ambiguous and none receives the step:
// usage is never split or double-counted.
func attributeUsage(steps []StepUsage, attempts []project.DelegateAttempt, asOf time.Time) (Usage, []Usage, []bool) {
	var job Usage
	perAttempt := make([]Usage, len(attempts))
	ambiguous := make([]bool, len(attempts))
	explicit := make(map[string][]int, len(attempts))
	windows := make([]attemptWindow, len(attempts))
	for i := range attempts {
		if stepID := attempts[i].StepID; stepID != "" {
			explicit[stepID] = append(explicit[stepID], i)
		}
		if attempts[i].StartedAt == nil {
			continue
		}
		start := *attempts[i].StartedAt
		end := asOf
		complete := false
		if attempts[i].FinishedAt != nil {
			end, complete = *attempts[i].FinishedAt, true
		}
		if end.Before(start) {
			continue
		}
		windows[i] = attemptWindow{valid: true, complete: complete, start: start, end: end}
	}
	for _, step := range steps {
		addStepUsage(&job, step)
		if owners := explicit[step.StepID]; step.StepID != "" && len(owners) > 0 {
			if len(owners) == 1 {
				addStepUsage(&perAttempt[owners[0]], step)
			} else {
				for _, owner := range owners {
					ambiguous[owner] = true
				}
			}
			continue
		}
		var owners []int
		for i := range windows {
			if windows[i].valid && !step.SealedAt.Before(windows[i].start) && !step.SealedAt.After(windows[i].end) {
				owners = append(owners, i)
			}
		}
		if len(owners) == 1 && windows[owners[0]].complete {
			addStepUsage(&perAttempt[owners[0]], step)
			continue
		}
		for _, owner := range owners {
			ambiguous[owner] = true
		}
	}
	for i := range perAttempt {
		if ambiguous[i] {
			perAttempt[i] = Usage{}
		}
	}
	return job, perAttempt, ambiguous
}

func ProjectJobStats(in StatsInput) JobStats {
	asOf := in.AsOf
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	job := in.Job
	events := append([]project.DelegateJobEvent(nil), in.Events...)
	sort.Slice(events, func(i, j int) bool { return events[i].Cursor < events[j].Cursor })
	retries := retryDetails(events)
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
	jobUsage, attemptUsages, attemptAmbiguous := attributeUsage(in.Steps, in.Attempts, asOf)
	stats.Usage = jobUsage
	stats.ExecutionBudget = sdomain.NewExecutionReport(job.ExecutionBudget(), jobUsage.ExecutionUsage())
	stats.Steps = append([]StepUsage(nil), in.Steps...)
	var queues, executions []IntMetric
	for i := range in.Attempts {
		attempt := in.Attempts[i]
		var previous *project.DelegateAttempt
		if i > 0 {
			previous = &in.Attempts[i-1]
		}
		entry := AttemptStats{
			AttemptID: attempt.ID, Number: attempt.Number, LeaseGeneration: attempt.LeaseGeneration,
			Worker: attempt.ClaimedBy, Provider: attempt.Provider, Model: attempt.Model,
			State: string(attempt.State), ErrorCode: attempt.ErrorCode,
			ClaimedAt: attempt.ClaimedAt, StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt,
			QueueWait: attemptQueueWait(previous, attempt, job.CreatedAt, events),
			Execution: attemptExecution(attempt),
			Usage:     attemptUsages[i], UsageAmbiguous: attemptAmbiguous[i],
		}
		if previous != nil {
			if retry, ok := retries[previous.LeaseGeneration]; ok {
				entry.Retry = &retry
			}
		}
		if entry.Provider == "" {
			entry.Provider = UnknownText
		}
		if entry.Model == "" {
			entry.Model = UnknownText
		}
		if entry.Worker == "" {
			entry.Worker = UnknownText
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

// retryDetails parses the retry_scheduled audit payload per lease generation.
// The last event wins, and a payload that does not decode (for example one
// truncated at the 512-byte bound) stays fully unknown instead of zero.
func retryDetails(events []project.DelegateJobEvent) map[int64]RetryDetail {
	details := map[int64]RetryDetail{}
	for _, event := range events {
		if event.CauseCode != project.JobEventCauseRetryScheduled {
			continue
		}
		details[event.LeaseGeneration] = parseRetryDetail(event.Detail)
	}
	return details
}

func parseRetryDetail(detail string) RetryDetail {
	var raw struct {
		DelayMS      *int64 `json:"delay_ms"`
		RetryAfterMS *int64 `json:"retry_after_ms"`
		JitterMS     *int64 `json:"jitter_ms"`
		Capped       *bool  `json:"capped"`
		Source       string `json:"source"`
	}
	if detail == "" || json.Unmarshal([]byte(detail), &raw) != nil {
		return RetryDetail{}
	}
	parsed := RetryDetail{Source: raw.Source}
	if raw.DelayMS != nil {
		parsed.Delay = KnownInt(*raw.DelayMS)
	}
	if raw.RetryAfterMS != nil {
		parsed.RetryAfter = KnownInt(*raw.RetryAfterMS)
	}
	if raw.JitterMS != nil {
		parsed.Jitter = KnownInt(*raw.JitterMS)
	}
	if raw.Capped != nil {
		parsed.Capped = BoolMetric{Value: *raw.Capped, Known: true}
	}
	return parsed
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
