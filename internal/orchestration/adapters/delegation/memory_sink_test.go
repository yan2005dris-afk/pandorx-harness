package delegation

import (
	"context"
	"fmt"
	"sync"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// memorySink is a small in-memory lineage sink for delegation adapter tests.
type memorySink struct {
	mu       sync.Mutex
	lineages map[string]*orchdomain.Lineage
}

func newMemorySink() *memorySink {
	return &memorySink{lineages: map[string]*orchdomain.Lineage{}}
}

func (m *memorySink) Save(_ context.Context, lineage *orchdomain.Lineage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lineages[lineage.ID] = lineage
	return nil
}

func (m *memorySink) Load(_ context.Context, id string) (*orchdomain.Lineage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lineage, ok := m.lineages[id]
	if !ok {
		return nil, fmt.Errorf("no lineage %q", id)
	}
	return lineage, nil
}
