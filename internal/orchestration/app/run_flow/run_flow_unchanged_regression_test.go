package run_flow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The flow differential: the same spec, the same scripted provider and the
// same scenarios must produce the same normalized summary on the baseline and
// on the change.

const indepDiffYAML = `
name: indep-diff-flow
providers:
  - name: a
    provider: claude
    model: opus-4
  - name: b
    provider: claude
    model: sonnet-4
  - name: c
    provider: claude
    model: haiku-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: a
    prompt_template: "Plan for: {{task}}"
  - name: code
    role: implementer
    provider_ref: b
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: c
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`

type indepDiffProvider struct {
	name        string
	mu          sync.Mutex
	lensCalls   int
	workCalls   int
	majorLens   int  // the lens call that carries a Major finding (0 = none)
	criticalLen int  // the lens call that carries a Critical finding (0 = none)
	alwaysMajor bool // every lens call carries a Major finding
}

func (p *indepDiffProvider) Name() string { return p.name }

func (p *indepDiffProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req.Lens == "" {
		p.workCalls++
		return run_flow.ProviderResponse{
			Output:     "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nwork output " + fmt.Sprintf("%d", p.workCalls),
			DurationMs: 10, TokensIn: 1, TokensOut: 2, CostUSD: 0.5,
		}, nil
	}
	p.lensCalls++
	resp := run_flow.ProviderResponse{
		Output: "lens output", DurationMs: 10,
		TokensIn: 3, TokensOut: 4, CostUSD: 0.25,
	}
	switch {
	case p.alwaysMajor:
		resp.Findings = []orchestration.Finding{{
			ID: "f_00000000000000b1", Location: "z.go:3",
			Severity: orchestration.SeverityMajor, Claim: "always major claim",
		}}
	case p.criticalLen != 0 && p.lensCalls == p.criticalLen:
		resp.Findings = []orchestration.Finding{{
			ID: "f_00000000000000c1", Location: "x.go:1",
			Severity: orchestration.SeverityCritical, Claim: "critical claim",
		}}
	case p.majorLens != 0 && p.lensCalls == p.majorLens:
		resp.Findings = []orchestration.Finding{{
			ID: "f_00000000000000a1", Location: "y.go:2",
			Severity: orchestration.SeverityMajor, Claim: "major claim",
		}}
	}
	return resp, nil
}

func (p *indepDiffProvider) CountChangedLines(prev, curr string) int {
	if prev == curr {
		return 0
	}
	return 1
}

func (p *indepDiffProvider) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lensCalls + p.workCalls
}

func indepDiffSummary(label string, res *run_flow.RunFlowResult, err error) {
	fmt.Printf("SCENARIO %s\n", label)
	if err != nil {
		fmt.Printf("ERROR %v\n", err)
		return
	}
	l := res.Lineage
	fmt.Printf("STATE %s\n", l.State)
	fmt.Printf("STEPS %d EXECUTED %d\n", len(l.Steps), res.StepsExecuted)
	for _, s := range l.Steps {
		fmt.Printf("STEP %d kind=%s lens=%s provider=%s model=%s tin=%d tout=%d cost=%.6f changed=%d phash=%v ohash=%v findings=%d\n",
			s.Sequence, s.Kind, s.Lens, s.Provider, s.Model, s.TokensIn, s.TokensOut,
			s.CostUSD, s.ChangedLines, s.PromptHash != "", s.OutputHash != "", len(s.Findings))
	}
	fmt.Printf("LENS_RESULTS %d\n", len(l.LensResults))
	for i, lr := range l.LensResults {
		ids := []string{}
		for _, f := range lr.Findings {
			ids = append(ids, f.ID+":"+string(f.Severity)+":"+f.Location+":"+f.Claim)
		}
		sort.Strings(ids)
		fmt.Printf("LR %d lens=%s findings=%s\n", i, lr.Lens, strings.Join(ids, ","))
	}
	r := res.Receipt
	fmt.Printf("RECEIPT schema=%s risk=%s terminal=%s attempts=%d changed=%d counters=%+v lenses=%s policy=%s evidence=%s paths=%s fix=%s\n",
		r.Schema, r.RiskLevel, r.TerminalState, r.CorrectionAttempts, r.ChangedLines,
		r.Counters, strings.Join(r.SelectedLenses, ","), r.PolicyHash, r.EvidenceHash,
		r.PathsDigest, r.FixDeltaHash)
	fmt.Printf("LINEAGE budget=%d changed=%d attempts=%d status=%s\n",
		l.CorrectionBudgetLines, l.CorrectionChangedLines, l.CorrectionAttempts, l.Status)
}

func indepRun(t *testing.T, label string, budget int, majorLens, criticalLen int, alwaysMajor bool) {
	t.Helper()
	spec, err := orchestration.ParseFlowSpec([]byte(indepDiffYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &indepDiffProvider{name: "a"}
	pB := &indepDiffProvider{name: "b"}
	pC := &indepDiffProvider{name: "c", majorLens: majorLens, criticalLen: criticalLen, alwaysMajor: alwaysMajor}
	sink := newMemorySink()
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:             []run_flow.Provider{pA, pB, pC},
		Sink:                  sink,
		CorrectionBudgetLines: budget,
	})
	indepDiffSummary(label, res, err)
	fmt.Printf("CALLS %d\n", pC.calls())

	if path := os.Getenv("INDEP_FLOW_ARTIFACT"); path != "" && label == "clean" {
		raw, err := json.Marshal(res.Lineage)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("write artifact: %v", err)
		}
		fmt.Printf("ARTIFACT %s\n", path)
	}
}

func TestIndepDiffTheFlowIsTheSame(t *testing.T) {
	indepRun(t, "clean", 0, 0, 0, false)
	indepRun(t, "correction", 0, 1, 0, false)
	indepRun(t, "escalate-budget", 1, 0, 0, true)
	indepRun(t, "escalate-critical", 0, 0, 1, false)
	indepRun(t, "escalate-always", 1, 0, 0, true)
}

// The storage compatibility: a lineage recorded by another build still loads
// from the real store and still verifies.

type indepStoreSink struct {
	mu       sync.Mutex
	lineages map[string]*orchestration.Lineage
}

func (s *indepStoreSink) Save(_ context.Context, l *orchestration.Lineage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lineages[l.ID] = l
	return nil
}

func (s *indepStoreSink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.lineages[id]
	if !ok {
		return nil, nil
	}
	return l, nil
}

func TestIndepStoreWritesAFlowLineage(t *testing.T) {
	path := os.Getenv("INDEP_STORE_WRITE")
	if path == "" {
		t.Skip("no store requested")
	}
	spec, err := orchestration.ParseFlowSpec([]byte(indepDiffYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &indepDiffProvider{name: "a"}
	pB := &indepDiffProvider{name: "b"}
	pC := &indepDiffProvider{name: "c"}
	sink := &indepStoreSink{lineages: map[string]*orchestration.Lineage{}}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	store, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	defer store.Close()
	if err := store.Save(context.Background(), res.Lineage); err != nil {
		t.Fatalf("save: %v", err)
	}
	fmt.Printf("STORE_WRITE %s id=%s state=%s steps=%d\n", path, res.Lineage.ID, res.Lineage.State, len(res.Lineage.Steps))
}

func TestIndepStoreReadsEveryLineage(t *testing.T) {
	path := os.Getenv("INDEP_STORE_READ")
	if path == "" {
		t.Skip("no store requested")
	}
	store, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	defer store.Close()
	ids, err := store.List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, id := range ids {
		l, err := store.Load(context.Background(), id)
		if err != nil {
			t.Fatalf("load %q: %v", id, err)
		}
		if l == nil {
			t.Fatalf("load %q returned nothing", id)
		}
		fmt.Printf("STORE_LINEAGE id-set=%v state=%s status=%s steps=%d budget=%d changed=%d attempts=%d\n",
			l.ID != "", l.State, l.Status, len(l.Steps), l.CorrectionBudgetLines,
			l.CorrectionChangedLines, l.CorrectionAttempts)
		for _, s := range l.Steps {
			if err := s.Verify(); err != nil {
				t.Errorf("the step %q does not verify: %v", s.StepID, err)
			}
		}
		if l.State.Terminal() {
			receipt, err := l.Finalize()
			if err != nil {
				t.Errorf("the lineage does not finalize: %v", err)
				continue
			}
			if err := receipt.Validate(); err != nil {
				t.Errorf("the receipt does not validate: %v", err)
			}
			fmt.Printf("STORE_RECEIPT schema=%s terminal=%s risk=%s counters=%+v\n",
				receipt.Schema, receipt.TerminalState, receipt.RiskLevel, receipt.Counters)
		} else {
			fmt.Printf("STORE_RECEIPT none (not terminal: %s)\n", l.State)
		}
	}
}

// TestIndepStoreRoundTripsTheDelegateArtifact writes a delegation recorded
// elsewhere into the real store and reads it back.
func TestIndepStoreRoundTripsTheDelegateArtifact(t *testing.T) {
	path := os.Getenv("INDEP_DELEGATE_ARTIFACT")
	storePath := os.Getenv("INDEP_STORE_ROUNDTRIP")
	if path == "" || storePath == "" {
		t.Skip("no artifact requested")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the artifact: %v", err)
	}
	var l orchestration.Lineage
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatalf("unmarshal the lineage: %v", err)
	}
	store, err := orchsqlite.Open(storePath)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	defer store.Close()
	if err := store.Save(context.Background(), &l); err != nil {
		t.Fatalf("save: %v", err)
	}
	back, err := store.Load(context.Background(), l.ID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if back == nil {
		t.Fatal("the store returned nothing")
	}
	fmt.Printf("ROUNDTRIP state=%s status=%s steps=%d budget=%d\n",
		back.State, back.Status, len(back.Steps), back.CorrectionBudgetLines)
	for _, s := range back.Steps {
		if err := s.Verify(); err != nil {
			t.Errorf("the step %q does not verify after the round trip: %v", s.StepID, err)
		}
	}
	if back.State.Terminal() {
		receipt, err := back.Finalize()
		if err != nil {
			t.Errorf("the lineage does not finalize: %v", err)
			return
		}
		if err := receipt.Validate(); err != nil {
			t.Errorf("the receipt does not validate: %v", err)
		}
		fmt.Printf("ROUNDTRIP_RECEIPT schema=%s terminal=%s counters=%+v\n",
			receipt.Schema, receipt.TerminalState, receipt.Counters)
	} else {
		fmt.Printf("ROUNDTRIP_RECEIPT none (not terminal: %s)\n", back.State)
	}
}

// TestIndepDiffReadsALineageRecordedElsewhere proves that a lineage recorded
// by another build still loads and still verifies.
func TestIndepDiffReadsALineageRecordedElsewhere(t *testing.T) {
	path := os.Getenv("INDEP_READ_ARTIFACT")
	if path == "" {
		t.Skip("no artifact requested")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}
	var l orchestration.Lineage
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatalf("unmarshal the lineage: %v", err)
	}
	fmt.Printf("ARTIFACT_LINEAGE id-set=%v state=%s status=%s steps=%d budget=%d changed=%d attempts=%d\n",
		l.ID != "", l.State, l.Status, len(l.Steps), l.CorrectionBudgetLines,
		l.CorrectionChangedLines, l.CorrectionAttempts)
	for _, s := range l.Steps {
		if err := s.Verify(); err != nil {
			t.Errorf("the step %q of the recorded lineage does not verify: %v", s.StepID, err)
		}
		fmt.Printf("ARTIFACT_STEP kind=%s lens=%s provider=%s model=%s schema=%s\n",
			s.Kind, s.Lens, s.Provider, s.Model, s.Schema)
	}
	if l.State.Terminal() {
		receipt, err := l.Finalize()
		if err != nil {
			t.Errorf("the recorded lineage does not finalize: %v", err)
		} else {
			if err := receipt.Validate(); err != nil {
				t.Errorf("the receipt of the recorded lineage does not validate: %v", err)
			}
			fmt.Printf("ARTIFACT_RECEIPT schema=%s terminal=%s risk=%s counters=%+v\n",
				receipt.Schema, receipt.TerminalState, receipt.RiskLevel, receipt.Counters)
		}
	} else {
		fmt.Printf("ARTIFACT_RECEIPT none (not terminal: %s)\n", l.State)
	}
	if l.State != sdomain.StateApproved && l.State != sdomain.StateEscalated && l.State != sdomain.StateInvalidated {
		fmt.Printf("ARTIFACT_NOTE the recorded lineage is not terminal\n")
	}
}
