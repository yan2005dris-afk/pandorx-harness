package domain

import "testing"

func TestAgentIDsAreStable(t *testing.T) {
	// These ids are part of the CLI contract and of the manifest format.
	// Changing one silently invalidates an existing manifest.
	cases := map[AgentID]string{
		AgentClaude:      "claude",
		AgentCodex:       "codex",
		AgentAntigravity: "antigravity",
		AgentMCode:       "mcode",
		AgentOpenCode:    "opencode",
		AgentJunie:       "junie",
	}
	for id, want := range cases {
		if string(id) != want {
			t.Errorf("agent id = %q, want %q", string(id), want)
		}
	}
}

func TestLocationKindValues(t *testing.T) {
	// The credential-safety invariant of the registry is expressed with
	// LocationState, so the kind must stay a stable contract.
	if LocationConfig != "config" {
		t.Errorf("LocationConfig = %q", LocationConfig)
	}
	if LocationState != "state" {
		t.Errorf("LocationState = %q", LocationState)
	}
	if LocationDirectory != "directory" {
		t.Errorf("LocationDirectory = %q", LocationDirectory)
	}
}
