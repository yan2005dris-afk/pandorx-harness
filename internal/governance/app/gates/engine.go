package gates

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// EngineMode selects how gates are executed.
type EngineMode string

const (
	// Sequential executes gates one after another, stopping on the first error.
	Sequential EngineMode = "sequential"
	// Parallel executes all gates concurrently and aggregates results.
	Parallel EngineMode = "parallel"
)

// GovernanceEngine orchestrates the execution of multiple verification gates.
type GovernanceEngine struct {
	gates    []Gate
	mode     EngineMode
	failFast bool // stop on first error in sequential mode
}

// EngineConfig holds configuration for the governance engine.
type EngineConfig struct {
	Mode     EngineMode
	FailFast bool
}

// NewGovernanceEngine creates a new engine with the given gates and config.
func NewGovernanceEngine(gates []Gate, config EngineConfig) *GovernanceEngine {
	mode := config.Mode
	if mode == "" {
		mode = Sequential
	}
	return &GovernanceEngine{
		gates:    gates,
		mode:     mode,
		failFast: config.FailFast,
	}
}

// Verify executes all configured gates against the target and returns the
// aggregated verification report.
//
// The aggregation rule is deterministic: if any gate produces a violation
// with SeverityError, the final report.Passed is false.
func (e *GovernanceEngine) Verify(ctx context.Context, target Target) (*VerificationReport, error) {
	start := time.Now()

	switch e.mode {
	case Sequential:
	case Parallel:
	default:
		return nil, fmt.Errorf("unknown engine mode: %s", e.mode)
	}

	if len(e.gates) == 0 {
		report := NewVerificationReport()
		report.Duration = time.Since(start)
		return report, nil
	}

	switch e.mode {
	case Sequential:
		return e.verifySequential(ctx, target, start)
	case Parallel:
		return e.verifyParallel(ctx, target, start)
	default:
		return nil, fmt.Errorf("unknown engine mode: %s", e.mode)
	}
}

func (e *GovernanceEngine) verifySequential(ctx context.Context, target Target, start time.Time) (*VerificationReport, error) {
	report := NewVerificationReport()

	for _, gate := range e.gates {
		select {
		case <-ctx.Done():
			report.Duration = time.Since(start)
			return report, ctx.Err()
		default:
		}

		gateReport, err := gate.Verify(ctx, target)
		if err != nil {
			report.Duration = time.Since(start)
			return report, fmt.Errorf("gate verification failed: %w", err)
		}

		report.Merge(gateReport)

		if e.failFast && !report.Passed {
			report.Duration = time.Since(start)
			return report, nil
		}
	}

	report.Duration = time.Since(start)
	return report, nil
}

func (e *GovernanceEngine) verifyParallel(ctx context.Context, target Target, start time.Time) (*VerificationReport, error) {
	report := NewVerificationReport()
	var mu sync.Mutex
	var wg sync.WaitGroup
	errCh := make(chan error, len(e.gates))

	for _, gate := range e.gates {
		wg.Add(1)
		go func(g Gate) {
			defer wg.Done()
			gateReport, err := g.Verify(ctx, target)
			if err != nil {
				errCh <- fmt.Errorf("gate verification failed: %w", err)
				return
			}
			mu.Lock()
			report.Merge(gateReport)
			mu.Unlock()
		}(gate)
	}

	wg.Wait()
	close(errCh)

	// Check for any errors
	var firstErr error
	for err := range errCh {
		if firstErr == nil {
			firstErr = err
		}
	}

	report.Duration = time.Since(start)
	return report, firstErr
}

// Gates returns the list of configured gates (read-only view).
func (e *GovernanceEngine) Gates() []Gate {
	return append([]Gate(nil), e.gates...)
}

// Mode returns the execution mode of the engine.
func (e *GovernanceEngine) Mode() EngineMode {
	return e.mode
}
