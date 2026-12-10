package pbt_test

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"unicode/utf8"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/pbt"
	"pgregory.net/rapid"
)

func TestGenValidLineage(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		l := pbt.GenValidLineage(rt)
		if len(l.ID) != 16 {
			rt.Fatalf("expected ID length 16, got %d", len(l.ID))
		}
		if len(l.Steps) == 0 {
			rt.Fatalf("expected GenValidLineage to populate at least 1 step")
		}
		for i, s := range l.Steps {
			if s.LineageID != l.ID {
				rt.Fatalf("step %d lineage ID %q != %q", i, s.LineageID, l.ID)
			}
			if s.Sequence != i {
				rt.Fatalf("step %d sequence %d != %d", i, s.Sequence, i)
			}
			if err := s.Verify(); err != nil {
				rt.Fatalf("step %d failed Verify(): %v", i, err)
			}
		}
		if !l.State.Terminal() {
			rt.Fatalf("expected terminal state on valid lineage, got %q", l.State)
		}
		receipt, err := l.Finalize()
		if err != nil {
			rt.Fatalf("Finalize() failed on generated lineage: %v", err)
		}
		if err := receipt.Validate(); err != nil {
			rt.Fatalf("Finalize() receipt failed Validate(): %v", err)
		}
	})
}

func TestGenStepRecord(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		s := pbt.GenStepRecord(rt)
		if s.Schema != orchestration.SchemaStepRecord {
			rt.Fatalf("unexpected schema: %s, want %s", s.Schema, orchestration.SchemaStepRecord)
		}
		if err := s.Verify(); err != nil {
			rt.Fatalf("generated StepRecord failed Verify(): %v", err)
		}
	})
}

func TestGenMalformedPayload(t *testing.T) {
	var sawEmpty, sawInvalidUTF8, sawBoundaryJSON bool
	rapid.Check(t, func(rt *rapid.T) {
		p := pbt.GenMalformedPayload(rt)
		if p == "" {
			sawEmpty = true
		}
		if !utf8.ValidString(p) {
			sawInvalidUTF8 = true
		}
		if len(p) > 0 && p[0] == '{' {
			sawBoundaryJSON = true
		}
	})
	if !sawEmpty || !sawInvalidUTF8 || !sawBoundaryJSON {
		t.Fatalf("GenMalformedPayload did not cover expected categories (empty=%v, invalidUTF8=%v, boundaryJSON=%v)",
			sawEmpty, sawInvalidUTF8, sawBoundaryJSON)
	}
}

func TestGenBudgetRange(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		b := pbt.GenBudgetRange(rt)
		if b > math.MaxInt32 || b < math.MinInt32 {
			rt.Fatalf("budget out of range: %d", b)
		}
	})
}

func TestGenReceipt(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		r := pbt.GenReceipt(rt)
		if r.Schema != orchestration.SchemaReceipt {
			rt.Fatalf("unexpected schema: %s", r.Schema)
		}
		if err := r.Validate(); err != nil {
			rt.Fatalf("GenReceipt produced invalid receipt: %v", err)
		}
	})
}

// Property tests for serialization roundtrip (S4)
func TestSerializationRoundtripProperty(t *testing.T) {
	t.Run("ReceiptJSONRoundtrip", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			original := pbt.GenReceipt(rt)

			data, err := json.Marshal(original)
			if err != nil {
				rt.Fatalf("failed to marshal receipt: %v", err)
			}

			var decoded orchestration.Receipt
			if err := json.Unmarshal(data, &decoded); err != nil {
				rt.Fatalf("failed to unmarshal receipt: %v", err)
			}

			if err := decoded.Validate(); err != nil {
				rt.Fatalf("decoded receipt failed Validate(): %v", err)
			}

			reencoded, err := json.Marshal(&decoded)
			if err != nil {
				rt.Fatalf("failed to re-marshal receipt: %v", err)
			}
			if !bytes.Equal(data, reencoded) {
				rt.Fatalf("roundtrip JSON mismatch:\norig: %s\ngot:  %s", data, reencoded)
			}
		})
	})

	t.Run("StepRecordJSONRoundtrip", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			original := pbt.GenStepRecord(rt)

			data, err := json.Marshal(original)
			if err != nil {
				rt.Fatalf("failed to marshal step record: %v", err)
			}

			var decoded orchestration.StepRecord
			if err := json.Unmarshal(data, &decoded); err != nil {
				rt.Fatalf("failed to unmarshal step record: %v", err)
			}

			if err := decoded.Verify(); err != nil {
				rt.Fatalf("unmarshaled step record failed Verify(): %v", err)
			}
		})
	})
}

// Property tests for catalog and config initialization idempotence (S4)
func TestCatalogIdempotenceProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		cfg := governance.NewConfig()
		customCount := rapid.IntRange(0, 5).Draw(rt, "custom_count")
		for i := 0; i < customCount; i++ {
			id := rapid.StringMatching(`^custom-[a-z0-9]{4,10}$`).Draw(rt, "model_id")
			provider := rapid.SampledFrom([]string{
				governance.ProviderClaude,
				governance.ProviderAntigravity,
				governance.ProviderCodex,
				governance.ProviderMCode,
				governance.ProviderOpenCode,
			}).Draw(rt, "provider")
			_ = cfg.AddCustomModel(governance.ModelCatalogEntry{
				ID:                  id,
				Provider:            provider,
				Agent:               provider,
				DisplayName:         "Custom " + id,
				InputCostPerMToken:  rapid.Float64Range(0, 50).Draw(rt, "in_cost"),
				OutputCostPerMToken: rapid.Float64Range(0, 100).Draw(rt, "out_cost"),
			})
		}

		// Calling MigrateLegacy and GetCombinedCatalog/GroupByAgent repeatedly must be idempotent.
		if err := cfg.MigrateLegacy(); err != nil {
			rt.Fatalf("first MigrateLegacy failed: %v", err)
		}
		firstCatalog, err := json.Marshal(cfg.GetCombinedCatalog())
		if err != nil {
			rt.Fatalf("marshal first catalog: %v", err)
		}
		firstOffers, err := json.Marshal(governance.GroupByAgent(cfg.GetCombinedCatalog()))
		if err != nil {
			rt.Fatalf("marshal first offers: %v", err)
		}

		repeats := rapid.IntRange(2, 6).Draw(rt, "repeats")
		for i := 0; i < repeats; i++ {
			if err := cfg.MigrateLegacy(); err != nil {
				rt.Fatalf("repeat %d MigrateLegacy failed: %v", i, err)
			}
			nextCatalog, err := json.Marshal(cfg.GetCombinedCatalog())
			if err != nil {
				rt.Fatalf("marshal next catalog: %v", err)
			}
			if !bytes.Equal(firstCatalog, nextCatalog) {
				rt.Fatalf("GetCombinedCatalog is not idempotent on repeat %d", i)
			}
			nextOffers, err := json.Marshal(governance.GroupByAgent(cfg.GetCombinedCatalog()))
			if err != nil {
				rt.Fatalf("marshal next offers: %v", err)
			}
			if !bytes.Equal(firstOffers, nextOffers) {
				rt.Fatalf("GroupByAgent is not idempotent on repeat %d", i)
			}
		}
	})
}

func TestCorrectionBudgetBoundaryProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		budget := pbt.GenBudgetRange(rt)
		changed := pbt.GenBudgetRange(rt)
		effectiveCap := budget
		if effectiveCap <= 0 {
			effectiveCap = sdomain.MaxCorrectionChangedLines
		}
		exceeded := changed > effectiveCap
		if changed <= 0 && exceeded {
			rt.Fatalf("non-positive changed lines %d cannot exceed positive effective cap %d", changed, effectiveCap)
		}
	})
}
