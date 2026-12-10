package run_flow

import (
	"context"
	"sort"
	"sync"
)

// recallTracker batches usage updates across all retrieval hooks in one flow.
type recallTracker struct {
	mu       sync.Mutex
	provider RecallContextProvider
	used     map[string]float64
}

func newRecallTracker(provider ContextRetriever) *recallTracker {
	detailed, _ := provider.(RecallContextProvider)
	if detailed == nil {
		return nil
	}
	return &recallTracker{provider: detailed, used: make(map[string]float64)}
}

func (t *recallTracker) add(used []RecalledMemory) {
	if t == nil || len(used) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, item := range used {
		if item.ID == "" {
			continue
		}
		if old, exists := t.used[item.ID]; !exists || item.Score > old {
			t.used[item.ID] = item.Score
		}
	}
}

// flush drains one batch. A failed batch is restored for a later tick/final flush.
func (t *recallTracker) flush(ctx context.Context) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	if len(t.used) == 0 {
		t.mu.Unlock()
		return nil
	}
	used := make([]RecalledMemory, 0, len(t.used))
	for id, score := range t.used {
		used = append(used, RecalledMemory{ID: id, Score: score})
	}
	t.used = make(map[string]float64)
	t.mu.Unlock()
	sort.Slice(used, func(i, j int) bool { return used[i].ID < used[j].ID })
	if err := t.provider.RecordUsed(ctx, used); err != nil {
		t.mu.Lock()
		for _, item := range used {
			if old, exists := t.used[item.ID]; !exists || item.Score > old {
				t.used[item.ID] = item.Score
			}
		}
		t.mu.Unlock()
		return err
	}
	return nil
}
