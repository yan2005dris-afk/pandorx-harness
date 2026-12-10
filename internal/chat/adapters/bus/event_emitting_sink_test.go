package bus_test

import (
	"context"
	"errors"
	"testing"
	"time"

	chatbus "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/bus"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type recordingBus struct {
	stepEvents    []stepEvent
	completedEvts []completedEvent
}

type stepEvent struct {
	LineageID string
	Kind      orchestration.StepKind
	Sequence  int
}

type completedEvent struct {
	LineageID string
	State     sdomain.State
}

func (b *recordingBus) StepRecorded(lineageID string, step *orchestration.StepRecord) {
	b.stepEvents = append(b.stepEvents, stepEvent{
		LineageID: lineageID, Kind: step.Kind, Sequence: step.Sequence,
	})
}

func (b *recordingBus) LineageCompleted(lineageID string, state sdomain.State) {
	b.completedEvts = append(b.completedEvts, completedEvent{LineageID: lineageID, State: state})
}

type stubSink struct {
	saved   []*orchestration.Lineage
	failErr error
}

func (s *stubSink) Save(_ context.Context, l *orchestration.Lineage) error {
	if s.failErr != nil {
		return s.failErr
	}
	s.saved = append(s.saved, l)
	return nil
}
func (s *stubSink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	for _, l := range s.saved {
		if l.ID == id {
			return l, nil
		}
	}
	return nil, nil
}

var stepCounter int

func newStep(seq int, kind orchestration.StepKind, parent string) *orchestration.StepRecord {
	stepCounter++
	return &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_test" + string(rune('a'+stepCounter)),
		LineageID:    "lin-1",
		ParentStepID: parent,
		Sequence:     seq,
		Kind:         kind,
		Provider:     "mock",
		Model:        "mock-default",
	}
}

func TestEventEmittingSinkFiresOneStepPerAppend(t *testing.T) {
	inner := &stubSink{}
	bus := &recordingBus{}
	wrapper := chatbus.NewEventEmittingSink(inner, bus)

	lineage := orchestration.NewLineage("lin-1", "f", "task")
	startedAt := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	lineage.StartedAt = startedAt

	step1 := newStep(0, orchestration.StepKindOrchestrator, "")
	step1.StartedAt = startedAt
	if err := lineage.AppendStep(step1); err != nil {
		t.Fatal(err)
	}
	if err := wrapper.Save(context.Background(), lineage); err != nil {
		t.Fatal(err)
	}

	step2 := newStep(1, orchestration.StepKindImplementer, step1.StepID)
	step2.StartedAt = startedAt
	if err := lineage.AppendStep(step2); err != nil {
		t.Fatal(err)
	}
	if err := wrapper.Save(context.Background(), lineage); err != nil {
		t.Fatal(err)
	}

	if got := len(bus.stepEvents); got != 2 {
		t.Fatalf("step events = %d, want 2", got)
	}
	if bus.stepEvents[0].Kind != orchestration.StepKindOrchestrator {
		t.Fatalf("first event kind = %q", bus.stepEvents[0].Kind)
	}
	if bus.stepEvents[1].Kind != orchestration.StepKindImplementer {
		t.Fatalf("second event kind = %q", bus.stepEvents[1].Kind)
	}
}

func TestEventEmittingSinkFiresCompletedOnTerminal(t *testing.T) {
	inner := &stubSink{}
	bus := &recordingBus{}
	wrapper := chatbus.NewEventEmittingSink(inner, bus)

	lineage := orchestration.NewLineage("lin-1", "f", "task")
	lineage.StartedAt = time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	step := newStep(0, orchestration.StepKindOrchestrator, "")
	step.StartedAt = lineage.StartedAt
	if err := lineage.AppendStep(step); err != nil {
		t.Fatal(err)
	}
	if err := lineage.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}
	if err := wrapper.Save(context.Background(), lineage); err != nil {
		t.Fatal(err)
	}
	if len(bus.completedEvts) != 1 || bus.completedEvts[0].State != sdomain.StateApproved {
		t.Fatalf("completed events = %+v", bus.completedEvts)
	}

	if err := wrapper.Save(context.Background(), lineage); err != nil {
		t.Fatal(err)
	}
	if len(bus.completedEvts) != 1 {
		t.Fatalf("completed fired twice: %+v", bus.completedEvts)
	}
}

func TestEventEmittingSinkReturnsInnerError(t *testing.T) {
	inner := &stubSink{failErr: errors.New("disk full")}
	bus := &recordingBus{}
	wrapper := chatbus.NewEventEmittingSink(inner, bus)

	lineage := orchestration.NewLineage("lin-1", "f", "task")
	lineage.StartedAt = time.Now().UTC()
	if err := wrapper.Save(context.Background(), lineage); err == nil || err.Error() != "disk full" {
		t.Fatalf("expected disk full, got %v", err)
	}
	if len(bus.stepEvents) != 0 {
		t.Fatalf("bus should not see events when inner Save fails: %+v", bus.stepEvents)
	}
}

func TestEventEmittingSinkNilBusIsNoOp(t *testing.T) {
	inner := &stubSink{}
	wrapper := chatbus.NewEventEmittingSink(inner, nil)

	lineage := orchestration.NewLineage("lin-1", "f", "task")
	lineage.StartedAt = time.Now().UTC()
	if err := wrapper.Save(context.Background(), lineage); err != nil {
		t.Fatal(err)
	}
	if len(inner.saved) != 1 {
		t.Fatalf("inner Save count = %d, want 1", len(inner.saved))
	}
}
