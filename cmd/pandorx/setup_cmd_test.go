package main

import (
	"testing"
)

// TestResolveMultiProviderModeYesNo pins the explicit CLI overrides.
func TestResolveMultiProviderModeYesNo(t *testing.T) {
	cases := []struct {
		name string
		flag string
		want bool
	}{
		{name: "yes", flag: "yes", want: true},
		{name: "no", flag: "no", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveMultiProviderMode(tc.flag)
			if err != nil {
				t.Fatalf("resolveMultiProviderMode(%q): %v", tc.flag, err)
			}
			if got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestResolveMultiProviderModeAutoLeavesTheSavedValueAlone pins S7: auto
// is an instruction to leave the saved value untouched.
func TestResolveMultiProviderModeAutoLeavesTheSavedValueAlone(t *testing.T) {
	got, err := resolveMultiProviderMode("auto")
	if err != nil || !got {
		t.Fatalf("auto returned (%v, %v), want default true without error", got, err)
	}
}

// TestResolveMultiProviderModeRejectsUnknownFlag pins S2: anything other
// than auto, yes or no is rejected.
func TestResolveMultiProviderModeRejectsUnknownFlag(t *testing.T) {
	for _, flag := range []string{"", "maybe", "true", "false", "AUTO", "Yes"} {
		if _, err := resolveMultiProviderMode(flag); err == nil {
			t.Errorf("flag %q should have been rejected", flag)
		}
	}
}

// TestSetupCmdMultiProviderFlagDefault pins S2: the flag exists and defaults
// to auto.
func TestSetupCmdMultiProviderFlagDefault(t *testing.T) {
	cmd := newSetupCmd()
	flag := cmd.Flags().Lookup("multi-provider")
	if flag == nil {
		t.Fatal("the setup command has no --multi-provider flag")
	}
	if flag.Value.String() != "auto" {
		t.Errorf("the --multi-provider default = %q, want auto", flag.Value.String())
	}
}
