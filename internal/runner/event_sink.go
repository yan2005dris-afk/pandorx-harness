package runner

// Event carries progress information for a single step or transition in a delegated run.
//
// Event lines carry only lineage id, step kind and state; never agent output or secrets.
// The warning is the one exception: it names why a best effort step did not
// complete (e.g. "knowledge db is locked"). It carries no agent output and no
// secret — only the failure an operator needs to see.
// EventPhase indicates whether an event marks the start or completion of a step.
type EventPhase string

const (
	EventPhaseStart EventPhase = "start"
	EventPhaseEnd   EventPhase = "end"
)

type Event struct {
	// LineageID is the identifier of the lineage being executed.
	LineageID string

	// JobID is the identifier of the background delegation job the event
	// belongs to. Empty for events of a synchronous run.
	JobID string

	// Step is the step kind or perspective of the step (e.g. "implementer", "specs-contract", "terminal").
	Step string

	// State is the state of the lineage at the time of emission (e.g. "implementing", "reviewing", "approved").
	State string

	// ResultCode identifies a classified provider failure.
	ResultCode string

	// Warning is set when a best effort step failed. Empty means nothing
	// went wrong that the operator must know about.
	Warning string

	// Phase indicates whether the event marks the start or end of the step.
	Phase EventPhase
}

// EventSink receives progress events as steps are sealed.
//
// A sink must not fail the run when writing fails; implementations should discard errors.
type EventSink interface {
	Emit(event Event)
}

// EventStepJob is the step name of the terminal event of a background job.
const EventStepJob = "job"

// JobCompletionEvent builds the terminal event of a background job.
//
// The event is emitted once the job reached a terminal state, so a client that
// watches the bus learns the outcome without polling the job store. The
// completion is non-blocking: the worker never waits on the sink.
func JobCompletionEvent(jobID, lineageID, state, warning string) Event {
	return Event{
		JobID:     jobID,
		LineageID: lineageID,
		Step:      EventStepJob,
		State:     state,
		Warning:   warning,
		Phase:     EventPhaseEnd,
	}
}

func emitEvent(sink EventSink, lineageID, step, state string, phase EventPhase) {
	if sink == nil {
		return
	}
	sink.Emit(Event{
		LineageID: lineageID,
		Step:      step,
		State:     state,
		Phase:     phase,
	})
}
