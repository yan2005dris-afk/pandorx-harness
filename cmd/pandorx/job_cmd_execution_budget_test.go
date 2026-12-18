package main

import (
	"bytes"
	"testing"
	"time"
)

// TestWriteExecutionBudgetText is S7 for the human output: a known budget is
// printed, zero reads as disabled, and an unknown value prints nothing instead
// of a fake zero.
func TestWriteExecutionBudgetText(t *testing.T) {
	deadline := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	timeout := int64(90_000)
	var out bytes.Buffer
	if err := writeExecutionBudgetText(&out, &timeout, &deadline); err != nil {
		t.Fatal(err)
	}
	if want := "execution_timeout: 1m30s\nexecution_deadline: 2026-12-17T11:00:00Z\n"; out.String() != want {
		t.Fatalf("bounded budget text = %q, want %q", out.String(), want)
	}

	out.Reset()
	zero := int64(0)
	if err := writeExecutionBudgetText(&out, &zero, nil); err != nil {
		t.Fatal(err)
	}
	if want := "execution_timeout: disabled\n"; out.String() != want {
		t.Fatalf("disabled budget text = %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := writeExecutionBudgetText(&out, nil, nil); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("unknown budget printed %q, want nothing", out.String())
	}
}
