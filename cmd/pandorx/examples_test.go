package main

import (
	"os"
	"path/filepath"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestEveryShippedExampleLoads covers the examples the repository ships.
//
// An example that does not load is a promise the repository breaks: the
// first person who copies it finds out that it was never run. The examples
// are the documentation nobody else writes, so they are checked like code.
func TestEveryShippedExampleLoads(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "..", "examples", "*", "*.yaml"))
	if err != nil {
		t.Fatalf("the examples: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("the repository ships no example")
	}
	for _, path := range matches {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the example: %v", err)
			}
			if _, err := orchestration.ParseFlowSpec(data); err != nil {
				t.Fatalf("the example does not load: %v", err)
			}
		})
	}
}
