package lineage

import (
	"strings"
	"testing"
)

func TestLensValid(t *testing.T) {
	for _, l := range SupportedLenses() {
		if !l.Valid() {
			t.Fatalf("expected %q to be valid", l)
		}
	}
	if Lens("nope").Valid() {
		t.Fatal("expected unknown lens to be invalid")
	}
	if Lens("review-risk").Valid() {
		t.Fatal("expected deprecated lens review-risk to be invalid")
	}
}

func TestParseLens(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    Lens
		wantErr bool
	}{
		{"native specs-contract", "specs-contract", LensSpecsContract, false},
		{"native reuse-cohesion", "reuse-cohesion", LensReuseCohesion, false},
		{"native complexity-clarity", "complexity-clarity", LensComplexityClarity, false},
		{"native security-resilience", "security-resilience", LensSecurityResilience, false},
		{"native adversarial-invariants", "adversarial-invariants", LensAdversarialInvariants, false},
		{"native uppercase", "SPECS-CONTRACT", LensSpecsContract, false},
		{"legacy review-risk rejected", "review-risk", "", true},
		{"legacy review-readability rejected", "review-readability", "", true},
		{"legacy review-resilience rejected", "review-resilience", "", true},
		{"legacy review-reliability rejected", "review-reliability", "", true},
		{"legacy review-business-invariants rejected", "review-business-invariants", "", true},
		{"empty", "", "", true},
		{"unknown", "review-foo", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseLens(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q", c.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestNativeLenses(t *testing.T) {
	want := []Lens{
		LensSpecsContract,
		LensReuseCohesion,
		LensComplexityClarity,
		LensSecurityResilience,
		LensAdversarialInvariants,
	}
	got := NativeLenses()
	if len(got) != len(want) {
		t.Fatalf("got %d native lenses, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("native lens %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSupportedLensesIncludesDomain(t *testing.T) {
	supported := SupportedLenses()
	native := NativeLenses()
	domain := DomainLenses()
	wantLen := len(native) + len(domain)
	if len(supported) != wantLen {
		t.Fatalf("got %d supported lenses, want %d (native %d + domain %d)", len(supported), wantLen, len(native), len(domain))
	}
	// Native lenses come first.
	for i, l := range native {
		if supported[i] != l {
			t.Fatalf("supported lens %d = %q, want native %q", i, supported[i], l)
		}
	}
	// Domain lenses follow.
	for i, l := range domain {
		if supported[len(native)+i] != l {
			t.Fatalf("supported lens %d = %q, want domain %q", len(native)+i, supported[len(native)+i], l)
		}
	}
}

func TestLensClassification(t *testing.T) {
	cases := []struct {
		name       string
		lens       Lens
		wantNative bool
		wantValid  bool
	}{
		{"specs-contract", LensSpecsContract, true, true},
		{"reuse-cohesion", LensReuseCohesion, true, true},
		{"complexity-clarity", LensComplexityClarity, true, true},
		{"security-resilience", LensSecurityResilience, true, true},
		{"adversarial-invariants", LensAdversarialInvariants, true, true},
		{"review-risk", Lens("review-risk"), false, false},
		{"review-resilience", Lens("review-resilience"), false, false},
		{"review-readability", Lens("review-readability"), false, false},
		{"review-reliability", Lens("review-reliability"), false, false},
		{"review-business-invariants", Lens("review-business-invariants"), false, false},
		// Domain lenses (ADR 0029).
		{"a11y", LensA11y, false, true},
		{"responsive", LensResponsive, false, true},
		{"performance", LensPerformance, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.lens.Valid() != c.wantValid {
				t.Fatalf("%q Valid() = %v, want %v", c.lens, c.lens.Valid(), c.wantValid)
			}
			if c.lens.Native() != c.wantNative {
				t.Fatalf("%q Native() = %v, want %v", c.lens, c.lens.Native(), c.wantNative)
			}
			if c.wantValid && c.lens.Mandate() == "" {
				t.Fatalf("expected non-empty mandate for %q", c.lens)
			}
			if !c.wantValid && c.lens.Mandate() != "" {
				t.Fatalf("expected empty mandate for invalid lens %q, got %q", c.lens, c.lens.Mandate())
			}
		})
	}
}

func TestNativeMandates(t *testing.T) {
	cases := []struct {
		lens Lens
		want string
	}{
		{LensSpecsContract, "Checks that every specification S1..Sn of the plan has observable verification evidence, and that the input and output contracts of the plan are honored. Map each spec to a relevant observable check and flag missing or irrelevant evidence. When the plan declares a refactor behavior-neutral, the review compares the behavior before and after against the values it replaces, and a value that changed without a spec saying so is a finding."},
		{LensReuseCohesion, "Checks that the change reuses the components the repository already has instead of reinventing them, and that it does not duplicate logic that belongs in a shared helper."},
		{LensComplexityClarity, "Checks that functions stay short, single-purpose and readable, and flags monster methods and deep nesting that need decomposition."},
		{LensSecurityResilience, "Checks that the change validates strictly, fails closed, keeps credentials safe, bounds sandbox operations and degrades gracefully when something fails."},
		{LensAdversarialInvariants, "Checks boundary conditions, concurrency and race conditions, and the declared domain invariants, including property-based verification where the invariants are stated."},
	}
	for _, c := range cases {
		t.Run(string(c.lens), func(t *testing.T) {
			if got := c.lens.Mandate(); !strings.HasPrefix(got, c.want) {
				t.Fatalf("mandate = %q, want %q", got, c.want)
			}
		})
	}
}

func TestMandateUnknownLensIsEmpty(t *testing.T) {
	if got := Lens("nope").Mandate(); got != "" {
		t.Fatalf("expected empty mandate for unknown lens, got %q", got)
	}
}

func TestSupportedLensesReturnsFreshSlice(t *testing.T) {
	first := SupportedLenses()
	if len(first) == 0 {
		t.Fatal("expected supported lenses")
	}
	first[0] = Lens("mutated")
	second := SupportedLenses()
	if second[0] == Lens("mutated") {
		t.Fatal("SupportedLenses() returned a shared backing array")
	}
	if second[0] != NativeLenses()[0] {
		t.Fatalf("second call first lens = %q, want %q", second[0], NativeLenses()[0])
	}
}

func TestAllLensStringsDeterministic(t *testing.T) {
	first := AllLensStrings()
	second := AllLensStrings()
	if len(first) != len(second) {
		t.Fatal("length drift between calls")
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("order drift at %d: %q vs %q", i, first[i], second[i])
		}
	}
}

func TestDomainLensesMandates(t *testing.T) {
	cases := []struct {
		lens Lens
		want string
	}{
		{LensA11y, "Checks accessibility compliance: WCAG criteria, semantic HTML, ARIA attributes, and keyboard navigation."},
		{LensResponsive, "Checks responsive design: breakpoints, fluid layouts, mobile-first patterns, and viewport handling."},
		{LensPerformance, "Checks frontend performance: bundle size, lazy loading, render optimization, and asset strategies."},
	}
	for _, c := range cases {
		t.Run(string(c.lens), func(t *testing.T) {
			if got := c.lens.Mandate(); got != c.want {
				t.Fatalf("mandate = %q, want %q", got, c.want)
			}
		})
	}
}

func TestDomainLenses(t *testing.T) {
	want := []Lens{LensA11y, LensResponsive, LensPerformance}
	got := DomainLenses()
	if len(got) != len(want) {
		t.Fatalf("got %d domain lenses, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("domain lens %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParseLensDomain(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Lens
	}{
		{"a11y", "a11y", LensA11y},
		{"responsive", "responsive", LensResponsive},
		{"performance", "performance", LensPerformance},
		{"a11y uppercase", "A11Y", LensA11y},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseLens(c.in)
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestReceiptSchemaIsPandorxNativeAndOtherContractsRemainStable(t *testing.T) {
	if SchemaReceipt != "pandorx.review-receipt/v1" {
		t.Fatalf("receipt schema = %q", SchemaReceipt)
	}
	if legacySchemaReceipt != "gentle-ai.review-receipt/v1" {
		t.Fatalf("legacy receipt schema = %q", legacySchemaReceipt)
	}
	cases := map[string]string{
		SchemaCorrectionPlanRequest: "gentle-ai.review-correction-plan-request/v1",
		SchemaLensContextEmission:   "gentle-ai.review-lens-context-emission/v1",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("schema mismatch: got %q want %q", got, want)
		}
		if !strings.HasPrefix(got, "gentle-ai.") {
			t.Fatalf("schema %q must start with gentle-ai.", got)
		}
	}
}
