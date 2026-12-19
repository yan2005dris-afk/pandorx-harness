package main

import (
	"strings"
	"testing"
)

func TestBoundedJobOutputDeclaresTheCut(t *testing.T) {
	short := "wrote hello.go"
	if got := boundedJobOutput(short, "lin", "st"); got != short {
		t.Fatalf("short output = %q, want it unchanged", got)
	}

	full := strings.Repeat("work line\n", 1000)
	got := boundedJobOutput(full, "lin-1", "st_1")
	if len(got) >= len(full) {
		t.Fatalf("bounded output has %d bytes, want fewer than the %d-byte source", len(got), len(full))
	}
	if !strings.HasPrefix(got, full[:1024]) {
		t.Error("the preview must keep the head of the source")
	}
	for _, want := range []string{"output truncated", "full source sha256:", "pandorx lineage show lin-1 --output st_1"} {
		if !strings.Contains(got, want) {
			t.Errorf("bounded output does not declare %q", want)
		}
	}
}
