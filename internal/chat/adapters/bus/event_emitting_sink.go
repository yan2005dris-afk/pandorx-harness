package bus

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// LineageEventBus is the outbound port used by the chat runtime to
// surface lineage updates to the GUI in real time.
type LineageEventBus interface {
	// StepRecorded is fired every time a new StepRecord lands inside a
	// lineage. Implementations are expected to be non-blocking.
	StepRecorded(lineageID string, step *orchestration.StepRecord)

	// LineageCompleted is fired once when the lineage reaches a terminal state.
	LineageCompleted(lineageID string, terminal sdomain.State)
}

// EventEmittingSink wraps a run_flow.LineageSink and emits a
// LineageEventBus.StepRecorded for every step that lands inside a
// lineage.
type EventEmittingSink struct {
	inner run_flow.LineageSink
	bus   LineageEventBus

	lastStepCount    map[string]int
	completedEmitted map[string]bool
}

// NewEventEmittingSink decorates inner with the given bus. A nil bus
// is allowed (the wrapper falls back to a no-op).
func NewEventEmittingSink(inner run_flow.LineageSink, bus LineageEventBus) *EventEmittingSink {
	return &EventEmittingSink{
		inner:            inner,
		bus:              bus,
		lastStepCount:    make(map[string]int),
		completedEmitted: make(map[string]bool),
	}
}

// Save persists the lineage through the wrapped sink and emits a
// StepRecorded event for every step that was added since the last
// observed Save. A LineageCompleted event is fired when the lineage
// reaches a terminal state for the first time.
func (s *EventEmittingSink) Save(ctx context.Context, lineage *orchestration.Lineage) error {
	prev := s.lastStepCount[lineage.ID]
	steps := lineage.StepsList()
	added := steps[prev:]

	if err := s.inner.Save(ctx, lineage); err != nil {
		return err
	}

	if s.bus != nil {
		for _, st := range added {
			s.bus.StepRecorded(lineage.ID, st)
		}
		if lineage.State.Terminal() && !s.completedEmitted[lineage.ID] {
			s.completedEmitted[lineage.ID] = true
			s.bus.LineageCompleted(lineage.ID, lineage.State)
		}
	}

	s.lastStepCount[lineage.ID] = len(steps)
	return nil
}

// Load delegates to the wrapped sink.
func (s *EventEmittingSink) Load(ctx context.Context, lineageID string) (*orchestration.Lineage, error) {
	return s.inner.Load(ctx, lineageID)
}

// Close delegates to the wrapped sink when the inner sink exposes a Close method.
func (s *EventEmittingSink) Close() error {
	if c, ok := s.inner.(interface{ Close() error }); ok {
		return c.Close()
	}
	return nil
}

// Ensure the wrapper satisfies the run_flow.LineageSink interface.
var _ run_flow.LineageSink = (*EventEmittingSink)(nil)
