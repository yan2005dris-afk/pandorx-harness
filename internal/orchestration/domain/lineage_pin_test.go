package domain

import (
	"errors"
	"sync"
	"testing"

	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func pinnedSpec(version, prompt string) FlowSpec {
	return FlowSpec{
		Schema: FlowSchemaV1, Version: version, Name: "t-flow",
		Providers: []ProviderRef{{Name: "a", Provider: "claude", Model: "opus"}},
		Steps:     []StepSpec{{Name: "plan", Role: "orchestrator", ProviderRef: "a", PromptTemplate: prompt}},
	}
}

func TestPinFlowIsWriteOnce(t *testing.T) {
	l := NewLineage("lin-1", "t-flow", "task")
	first := pinnedSpec("1", "plan")
	adopted, err := l.PinFlow(first)
	if err != nil || !adopted {
		t.Fatalf("first pin: adopted=%v err=%v", adopted, err)
	}
	want, err := first.Pin()
	if err != nil {
		t.Fatal(err)
	}
	if pin, ok := l.PinnedTemplate(); !ok || pin != want {
		t.Fatalf("pin = %#v ok=%v, want %#v", pin, ok, want)
	}
	// The same template is verified, not written again.
	if adopted, err := l.PinFlow(pinnedSpec("1", "plan")); err != nil || adopted {
		t.Fatalf("second pin: adopted=%v err=%v", adopted, err)
	}
	// A new version and edited content under the same identity are both drift.
	for _, other := range []FlowSpec{pinnedSpec("2", "plan"), pinnedSpec("1", "plan edited")} {
		_, err := l.PinFlow(other)
		var drift *FlowDriftError
		if !errors.As(err, &drift) {
			t.Fatalf("expected a typed drift error, got %v", err)
		}
		if drift.Pinned != want || drift.Pinned.Hash == drift.Current.Hash {
			t.Fatalf("drift = %#v, want the pinned %#v and a different current hash", drift, want)
		}
		if pin, _ := l.PinnedTemplate(); pin != want {
			t.Fatalf("a rejected template rewrote the pin: %#v", pin)
		}
	}
}

func TestPinFlowLegacyLineageDoesNotAdoptAnotherFlow(t *testing.T) {
	l := NewLineage("lin-1", "other-flow", "task")
	_, err := l.PinFlow(pinnedSpec("1", "plan"))
	var drift *FlowDriftError
	if !errors.As(err, &drift) {
		t.Fatalf("expected a typed drift error, got %v", err)
	}
	if _, ok := l.PinnedTemplate(); ok {
		t.Fatal("a legacy lineage adopted a pin for a different flow name")
	}
}

// TestConcurrentLegacyAdoptionConverges models two processes resuming the same
// legacy instance with the same template: the pin is written once and both see
// the same value. Without CAS on the store, two *different* templates can both
// adopt (last writer wins), which is the documented best-effort limit (plan R2).
func TestConcurrentLegacyAdoptionConverges(t *testing.T) {
	l := NewLineage("lin-1", "t-flow", "task")
	spec := pinnedSpec("1", "plan")
	const attempts = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	adoptions := 0
	errs := make([]error, attempts)
	for i := range attempts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			adopted, err := l.PinFlow(spec)
			errs[i] = err
			if adopted {
				mu.Lock()
				adoptions++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if adoptions != 1 {
		t.Fatalf("the pin was adopted %d times, want exactly once", adoptions)
	}
	want, _ := spec.Pin()
	if pin, _ := l.PinnedTemplate(); pin != want {
		t.Fatalf("pin = %#v, want %#v", pin, want)
	}
	// After the adoption, another template is rejected.
	if _, err := l.PinFlow(pinnedSpec("2", "plan")); err == nil {
		t.Fatal("a different template was accepted after adoption")
	}
}

func TestReceiptPolicyHashAttestsThePinnedTemplate(t *testing.T) {
	spec := pinnedSpec("1", "plan")
	pin, _ := spec.Pin()
	seal := func(t *testing.T, l *Lineage) Receipt {
		t.Helper()
		l.RegisterLenses([]Lens{LensSpecsContract})
		if err := l.AppendStep(mkStep(t, l.ID, "", 0, StepKindOrchestrator)); err != nil {
			t.Fatal(err)
		}
		for _, state := range []sdomain.State{sdomain.StateImplementing, sdomain.StateReviewing, sdomain.StateApproved} {
			if err := l.Transition(state); err != nil {
				t.Fatal(err)
			}
		}
		r, err := l.Finalize()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	t.Run("pinned instance", func(t *testing.T) {
		l := NewLineage("lin-pinned", "t-flow", "task")
		if _, err := l.PinFlow(spec); err != nil {
			t.Fatal(err)
		}
		if got := seal(t, l).PolicyHash; got != pin.Hash {
			t.Fatalf("PolicyHash = %s, want the pinned %s", got, pin.Hash)
		}
	})
	t.Run("legacy instance keeps the name hash", func(t *testing.T) {
		l := NewLineage("lin-legacy", "t-flow", "task")
		if got, want := seal(t, l).PolicyHash, digestFlowName("t-flow"); got != want {
			t.Fatalf("PolicyHash = %s, want the name hash %s", got, want)
		}
	})
}
