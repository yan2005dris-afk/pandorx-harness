package cli

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
)

func TestBuildProvidersSupportsDevinAndItsAliases(t *testing.T) {
	providers, err := buildProviders("devin", nil)
	if err != nil {
		t.Fatalf("buildProviders(devin): %v", err)
	}
	if len(providers) != 1 || providers[0].Name() != "devin" {
		t.Fatalf("providers = %v, want one devin", providers)
	}
	if _, ok := providers[0].(*devin.Provider); !ok {
		t.Fatalf("provider = %T, want *devin.Provider", providers[0])
	}

	aliased, err := buildProviders("devin:reviewer,planner", nil)
	if err != nil {
		t.Fatalf("buildProviders(devin:...): %v", err)
	}
	if len(aliased) != 2 || aliased[0].Name() != "reviewer" || aliased[1].Name() != "planner" {
		t.Fatalf("aliases = %v, want reviewer and planner", aliased)
	}
	for _, p := range aliased {
		np, ok := p.(*namedProvider)
		if !ok {
			t.Fatalf("alias provider = %T, want *namedProvider", p)
		}
		if _, ok := np.inner.(*devin.Provider); !ok {
			t.Fatalf("alias inner = %T, want *devin.Provider", np.inner)
		}
	}
}

func TestBuildAvailableProvidersOffersDevinOnlyWhenInstalled(t *testing.T) {
	withFakeBinaries(t, "devin")
	if findProvider(BuildAvailableProviders(nil), "devin") == nil {
		t.Fatal("devin was not offered although its binary is on PATH")
	}

	withoutBinaries(t)
	if p := findProvider(BuildAvailableProviders(nil), "devin"); p != nil {
		t.Fatalf("devin was offered without its binary: %T", p)
	}
}
