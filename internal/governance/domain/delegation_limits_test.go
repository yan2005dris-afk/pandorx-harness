package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDelegationLimitsDefaultsAreConservative(t *testing.T) {
	defaults := DefaultDelegationLimitsConfig()
	if defaults.MaxDepth != 1 || defaults.MaxChildrenPerJob != 8 || defaults.MaxDescendantsTotal != 16 {
		t.Fatalf("defaults = %+v, want 1/8/16", defaults)
	}
	if err := defaults.Validate(); err != nil {
		t.Fatalf("the defaults do not validate: %v", err)
	}
	if defaults.IsZero() {
		t.Fatal("the defaults are reported as not configured")
	}
	// Zero means "not configured in this layer", not "unlimited".
	empty := DelegationLimitsConfig{}
	if !empty.IsZero() {
		t.Fatalf("an empty section = %+v, want IsZero", empty)
	}
	if err := empty.Validate(); err != nil {
		t.Fatalf("a zero layer must be accepted and filled by the defaults: %v", err)
	}
}

func TestMergeDelegationLimitsConfigKeepsLowerLayers(t *testing.T) {
	machine := DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 4}
	workspace := DelegationLimitsConfig{MaxChildrenPerJob: 6}
	merged := machine.Merge(workspace)
	if merged.MaxDepth != 2 || merged.MaxChildrenPerJob != 6 || merged.MaxDescendantsTotal != 0 {
		t.Fatalf("merged = %+v, want machine depth, workspace children and no descendants", merged)
	}
	// A zero in the override never resets a value of the base layer.
	if got := machine.Merge(DelegationLimitsConfig{}); got != machine {
		t.Fatalf("an empty override changed the base: %+v", got)
	}
}

func TestDelegationLimitsValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  DelegationLimitsConfig
		want string
	}{
		{"defaults", DefaultDelegationLimitsConfig(), ""},
		{"zero layer", DelegationLimitsConfig{}, ""},
		{"one of each", DelegationLimitsConfig{MaxDepth: 3, MaxChildrenPerJob: 12, MaxDescendantsTotal: 40}, ""},
		{"negative depth", DelegationLimitsConfig{MaxDepth: -1}, "max_depth"},
		{"negative children", DelegationLimitsConfig{MaxChildrenPerJob: -1}, "max_children_per_job"},
		{"negative descendants", DelegationLimitsConfig{MaxDescendantsTotal: -1}, "max_descendants_total"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestResolveDelegationLimitsConfigLayersWorkspaceOverMachine(t *testing.T) {
	machine := &DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 4}
	workspace := &DelegationLimitsConfig{MaxChildrenPerJob: 6, MaxDescendantsTotal: 20}
	effective, source, err := ResolveDelegationLimitsConfig(machine, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if source != DelegationSourceWorkspace {
		t.Fatalf("source = %q, want %q", source, DelegationSourceWorkspace)
	}
	if effective.MaxDepth != 2 || effective.MaxChildrenPerJob != 6 || effective.MaxDescendantsTotal != 20 {
		t.Fatalf("effective = %+v, want machine depth, workspace children/descendants", effective)
	}

	plain, source, err := ResolveDelegationLimitsConfig(nil, nil)
	if err != nil || source != DelegationSourceDefault {
		t.Fatalf("default resolution = %+v source=%q err=%v", plain, source, err)
	}
	if plain != DefaultDelegationLimitsConfig() {
		t.Fatalf("default resolution = %+v, want the defaults", plain)
	}

	machineOnly, source, err := ResolveDelegationLimitsConfig(machine, nil)
	if err != nil || source != DelegationSourceMachine || machineOnly.MaxDepth != 2 {
		t.Fatalf("machine resolution = %+v source=%q err=%v", machineOnly, source, err)
	}
}

func TestResolveDelegationLimitsConfigRejectsInvalidResolvedValues(t *testing.T) {
	if _, _, err := ResolveDelegationLimitsConfig(nil, &DelegationLimitsConfig{MaxDepth: -1}); err == nil {
		t.Fatal("a negative max_depth was accepted")
	}
	// A higher layer can override an invalid lower one: validation runs on
	// the resolved section.
	if _, _, err := ResolveDelegationLimitsConfig(&DelegationLimitsConfig{MaxChildrenPerJob: -1}, &DelegationLimitsConfig{MaxChildrenPerJob: 3}); err != nil {
		t.Fatalf("the workspace did not override the invalid machine value: %v", err)
	}
}

func TestDelegationLimitsFingerprintIsStable(t *testing.T) {
	a := DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 4}
	if !strings.HasPrefix(a.Fingerprint(), "sha256:") {
		t.Fatalf("fingerprint = %q, want a sha256 prefix", a.Fingerprint())
	}
	if a.Fingerprint() != (DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 4}).Fingerprint() {
		t.Fatal("equal sections have different fingerprints")
	}
	changed := a
	changed.MaxDescendantsTotal = 32
	if changed.Fingerprint() == a.Fingerprint() {
		t.Fatal("a changed section kept the same fingerprint")
	}
}

func TestConfigDelegationJSONRoundTrip(t *testing.T) {
	cfg := NewConfig()
	cfg.Delegation = &DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 4}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Delegation == nil || decoded.Delegation.MaxDepth != 2 || decoded.Delegation.MaxChildrenPerJob != 4 {
		t.Fatalf("round trip lost delegation: %+v", decoded.Delegation)
	}
	// A configuration without the section keeps it absent, so defaults are
	// applied at resolution and never persisted by accident.
	plain, err := json.Marshal(NewConfig())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), `"delegation"`) {
		t.Fatalf("absent delegation was serialized: %s", plain)
	}
}
