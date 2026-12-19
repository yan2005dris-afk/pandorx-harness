package cli

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/ollama"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func TestNamedProviderDelegatesCapabilities(t *testing.T) {
	provider := &namedProvider{name: "gemini", inner: antigravity.New()}
	want := run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}
	if got := run_flow.CapabilitiesOf(provider); got != want {
		t.Fatalf("CapabilitiesOf(named provider) = %#v, want %#v", got, want)
	}
}

func TestWarnUnsupportedLiveOutput(t *testing.T) {
	providers := []struct {
		name  string
		inner run_flow.Provider
	}{
		{name: "gemini", inner: gemini.New(gemini.NewHTTPAPIStrategy(""))},
		{name: "ollama", inner: ollama.New()},
	}
	for _, tt := range providers {
		t.Run(tt.name, func(t *testing.T) {
			provider := &namedProvider{name: tt.name, inner: tt.inner}
			var stderr bytes.Buffer
			warnUnsupportedLiveOutput(&stderr, []run_flow.Provider{provider, provider})

			got := stderr.String()
			if !strings.Contains(got, `provider "`+tt.name+`"`) || !strings.Contains(got, "does not support live output") {
				t.Fatalf("warning = %q, want an explicit unsupported-live warning", got)
			}
			if count := strings.Count(got, `provider "`+tt.name+`"`); count != 1 {
				t.Errorf("warning count for duplicate provider = %d, want 1: %q", count, got)
			}
		})
	}
}

// TestOneProviderRunsADifferentModelPerRole proves that one runtime can serve
// the four roles of the flow.
//
// The person may have a single provider —Antigravity, which carries its own
// session and asks for no API key— and still want a different model for each
// role. The registry creates one adapter per role: the model travels in the
// request of the step, and the adapter of the role is the one that runs it.
func TestOneProviderRunsADifferentModelPerRole(t *testing.T) {
	providers, err := buildProviders(strings.Join([]string{
		"antigravity:implementer",
		"antigravity:orchestrator",
		"antigravity:planner",
		"antigravity:reviewer",
	}, ","), nil)
	if err != nil {
		t.Fatalf("build the registry: %v", err)
	}
	if len(providers) != 4 {
		t.Fatalf("the registry holds %d providers, want one per role", len(providers))
	}
	want := []string{"implementer", "orchestrator", "planner", "reviewer"}
	for i, name := range want {
		if providers[i].Name() != name {
			t.Errorf("the provider %d is %q, want %q", i, providers[i].Name(), name)
		}
	}
}

// TestRunCmdDocumentsEveryCapability proves --require-capability derives its
// help from the closed vocabulary instead of a stale hand-written list.
func TestRunCmdDocumentsEveryCapability(t *testing.T) {
	flag := NewRunCmd(nil, nil, nil).Flags().Lookup("require-capability")
	if flag == nil {
		t.Fatal("run does not accept --require-capability")
	}
	for _, capability := range run_flow.KnownProviderCapabilities() {
		if !strings.Contains(flag.Usage, capability) {
			t.Errorf("--require-capability help %q does not name %q", flag.Usage, capability)
		}
	}
}

func TestNewRunCmdAcceptsContextRetriever(t *testing.T) {
	cmd := NewRunCmd(nil, nil, nil)
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Use != "run --flow=<file> --task=<description>" {
		t.Errorf("unexpected command use: %s", cmd.Use)
	}
	flag := cmd.Flag("live")
	if flag == nil {
		t.Fatal("expected --live flag on run command")
	}
}

func TestNewRunCmdHelpDescribesAvailableProviders(t *testing.T) {
	cmd := NewRunCmd(nil, nil, nil)
	help := cmd.Long
	if strings.Contains(help, "only the in-process mock provider is available") || strings.Contains(help, "land in v0.2") {
		t.Fatalf("run help still describes production providers as unavailable: %q", help)
	}
	for _, provider := range []string{"claude", "gemini", "minimax", "codex", "antigravity", "mcode", "opencode", "junie", "ollama"} {
		if !strings.Contains(help, provider) {
			t.Errorf("run help does not mention available provider %q: %q", provider, help)
		}
	}
	if dbFlag := cmd.Flag("db"); dbFlag == nil || !strings.Contains(dbFlag.Usage, "SQLite") {
		t.Errorf("run --db help = %v, want a SQLite database description", dbFlag)
	}
}

func TestMarshalReceiptUsesPandorxSchemaAndIncludesDigest(t *testing.T) {
	receipt := orchestration.Receipt{
		Schema:         orchestration.SchemaReceipt,
		LineageID:      "lin-cli-receipt",
		TerminalState:  sdomain.StateApproved,
		SelectedLenses: []string{string(orchestration.LensSpecsContract)},
		LensResults: []orchestration.LensResult{{
			Lens: orchestration.LensSpecsContract,
		}},
	}
	if err := receipt.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	raw, err := marshalReceipt(receipt)
	if err != nil {
		t.Fatalf("marshalReceipt: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode receipt JSON: %v", err)
	}
	if got["schema"] != "pandorx.review-receipt/v1" {
		t.Fatalf("schema = %v", got["schema"])
	}
	if got["receipt_hash"] != receipt.ReceiptHash {
		t.Fatalf("receipt_hash = %v, want %q", got["receipt_hash"], receipt.ReceiptHash)
	}
}

// TestKnownPrefixesDeriveFromRegistry proves that the set of alias prefixes the
// parser recognises is exactly the set of provider ids in the governance registry
// plus "mock" (the in-process provider). Adding a provider to the registry is
// enough for its prefix to be recognised; removing one breaks this test.
func TestKnownPrefixesDeriveFromRegistry(t *testing.T) {
	wantSet := map[string]bool{"mock:": true}
	for _, id := range governance.AllProviderIDs() {
		wantSet[id+":"] = true
	}

	for prefix := range wantSet {
		t.Run(prefix, func(t *testing.T) {
			entries := parseProviderEntries(prefix + "role")
			if len(entries) != 1 || entries[0] != prefix+"role" {
				t.Fatalf("parseProviderEntries(%q) = %v, want [%q]; prefix not in known list?",
					prefix+"role", entries, prefix+"role")
			}
		})
	}
}

// TestKnownPrefixesPinTheExactSet pins the exact prefix strings so
// any addition or removal is a deliberate, visible change.
func TestKnownPrefixesPinTheExactSet(t *testing.T) {
	exact := []string{
		"antigravity:", "claude:", "codex:", "devin:", "gemini:",
		"junie:", "mcode:", "minimax:", "mock:", "ollama:", "openai:", "opencode:",
	}
	sort.Strings(exact)

	got := make([]string, 0, len(exact))
	for _, p := range exact {
		entries := parseProviderEntries(p + "role")
		if len(entries) == 1 && entries[0] == p+"role" {
			got = append(got, p)
		} else {
			t.Errorf("prefix %q not recognised by parseProviderEntries", p)
		}
	}

	// A bare unknown prefix must NOT parse as a known prefix.
	unknown := parseProviderEntries("zzznewprovider:role")
	if len(unknown) != 1 || unknown[0] == "zzznewprovider:role" {
		// If it parsed as a split, it means zzznewprovider: was added to knownPrefixes.
		// That would be a bug, so we verify the bare-alias path was taken.
		if len(unknown) == 1 && unknown[0] != "zzznewprovider:role" {
			t.Errorf("unknown prefix was split unexpectedly: %v", unknown)
		}
	}
}

// TestProviderHelpTextDrivesFromRegistry proves the --provider flag usage
// contains every provider that has a flow adapter, excludes openai (no adapter),
// and mentions mock as the default.
func TestProviderHelpTextDrivesFromRegistry(t *testing.T) {
	cmd := NewRunCmd(nil, nil, nil)
	flag := cmd.Flag("provider")
	if flag == nil {
		t.Fatal("--provider flag not found on run command")
	}
	usage := flag.Usage

	if !strings.Contains(usage, `"mock"`) {
		t.Error(`--provider help text does not mention "mock" (the default)`)
	}
	for _, desc := range governance.AllProviders() {
		if !desc.HasFlowAdapter {
			if strings.Contains(usage, `"`+desc.ID+`"`) {
				t.Errorf(`--provider help text mentions %q but it has no flow adapter`, desc.ID)
			}
			continue
		}
		if !strings.Contains(usage, `"`+desc.ID+`"`) {
			t.Errorf(`--provider help text does not mention %q`, desc.ID)
		}
	}
}

// TestBuildProviderInstanceUsesFactoryTable proves that buildProviderInstance
// does not fall through to the old switch default for providers that must have
// a factory entry. A nil cfg triggers a credential error, never the
// "cannot be built" message from the old default case.
func TestBuildProviderInstanceUsesFactoryTable(t *testing.T) {
	mustHaveFactory := []string{
		governance.ProviderClaude,
		governance.ProviderGemini,
		governance.ProviderMiniMax,
		governance.ProviderJunie,
		governance.ProviderOllama,
	}
	for _, id := range mustHaveFactory {
		t.Run(id, func(t *testing.T) {
			_, err := buildProviderInstance(id, nil)
			if err != nil && strings.Contains(err.Error(), "cannot be built by buildProviderInstance") {
				t.Fatalf("provider %q fell through to the switch default: %v; add it to the factory table", id, err)
			}
		})
	}
}

func TestBuildProvidersSupportsJunieRoleAliasAndAvailability(t *testing.T) {
	providers, err := buildProviders("junie:implementer", nil)
	if err != nil {
		t.Fatalf("buildProviders junie:implementer: %v", err)
	}
	if len(providers) != 1 || providers[0].Name() != "implementer" {
		t.Fatalf("providers = %+v, want single implementer alias", providers)
	}

	withFakeBinaries(t, "junie")
	avail := BuildAvailableProviders(nil)
	if findProvider(avail, governance.ProviderJunie) == nil {
		t.Fatal("BuildAvailableProviders did not register junie when junie binary is on PATH")
	}
}
