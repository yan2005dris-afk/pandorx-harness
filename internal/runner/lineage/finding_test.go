package lineage

import (
	"strings"
	"testing"
)

func validFinding(t *testing.T) Finding {
	t.Helper()
	id, err := NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	return Finding{
		ID:                id,
		Lens:              LensSpecsContract,
		Location:          "src/x.go:42",
		Severity:          SeverityMajor,
		Claim:             "unhandled nil pointer",
		ProofRefs:         []string{"src/x.go:42", "src/y.go:7"},
		Evidence:          "input=nil triggers nil deref at line 42",
		EvidenceClass:     EvidenceClassDirect,
		CausalDisposition: CausalIntroduced,
	}
}

func TestFindingValidateOK(t *testing.T) {
	f := validFinding(t)
	if err := f.Validate(); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestFindingValidateRejectsBadID(t *testing.T) {
	f := validFinding(t)
	f.ID = "wrong"
	if err := f.Validate(); err == nil {
		t.Fatal("expected error for bad ID")
	}
}

func TestFindingValidateRejectsBadLocation(t *testing.T) {
	f := validFinding(t)
	f.Location = ""
	if err := f.Validate(); err == nil {
		t.Fatal("expected error for empty location")
	}
	f.Location = "bad format with spaces and :colons:everywhere"
	if err := f.Validate(); err == nil {
		t.Fatal("expected error for malformed location")
	}
}

func TestFindingValidateAcceptsLocationWithoutLine(t *testing.T) {
	f := validFinding(t)
	f.Location = "src/x.go"
	if err := f.Validate(); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestFindingValidateRejectsBadSeverity(t *testing.T) {
	f := validFinding(t)
	f.Severity = Severity("extreme")
	if err := f.Validate(); err == nil {
		t.Fatal("expected error for bad severity")
	}
}

func TestFindingValidateRejectsBadEvidenceClass(t *testing.T) {
	f := validFinding(t)
	f.EvidenceClass = EvidenceClass("observed")
	if err := f.Validate(); err == nil {
		t.Fatal("expected error for bad evidence_class")
	}
}

func TestFindingValidateOptionalFieldsCanBeEmpty(t *testing.T) {
	f := validFinding(t)
	f.EvidenceClass = ""
	f.CausalDisposition = ""
	if err := f.Validate(); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestNewFindingIDFormat(t *testing.T) {
	id, err := NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	if !strings.HasPrefix(id, "f_") {
		t.Fatalf("expected f_ prefix, got %q", id)
	}
	if len(id) != len("f_")+16 {
		t.Fatalf("expected 16 hex chars, got %q", id)
	}
}

func TestLensResultCountsFindings(t *testing.T) {
	mk := func(sev Severity) Finding {
		f := validFinding(t)
		f.Severity = sev
		return f
	}
	lr := LensResult{
		Lens: LensSpecsContract,
		Findings: []Finding{
			mk(SeverityCritical),
			mk(SeverityMajor),
			mk(SeverityMajor),
			mk(SeverityMinor),
			mk(SeverityInfo),
			mk(SeverityInfo),
		},
	}
	if err := lr.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	total, crit, maj, min, info := lr.CountsFindings()
	if total != 6 || crit != 1 || maj != 2 || min != 1 || info != 2 {
		t.Fatalf("counts wrong: total=%d crit=%d maj=%d min=%d info=%d",
			total, crit, maj, min, info)
	}
}
