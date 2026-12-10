package main

import (
	"strings"
	"testing"
)

// TestCapabilitySentenceTellsWhatTheProviderCanDo pins the sentence the
// orchestrator reads about its own capabilities.
//
// A provider that cannot read the project must not be left to answer from
// what it assumes the documentation says: that is how the orchestrator ended
// up explaining the roles of a project it had never read.
func TestCapabilitySentenceTellsWhatTheProviderCanDo(t *testing.T) {
	withWorkspace := capabilitySentence("base", true)
	if !strings.Contains(withWorkspace, "lee la documentación") {
		t.Errorf("the sentence does not tell the model it can read the project: %q", withWorkspace)
	}
	if !strings.Contains(withWorkspace, "base") {
		t.Errorf("the sentence dropped the prompt: %q", withWorkspace)
	}

	withoutWorkspace := capabilitySentence("base", false)
	if !strings.Contains(withoutWorkspace, "no puede leer los archivos") {
		t.Errorf("the sentence does not tell the model it cannot read the project: %q", withoutWorkspace)
	}
	if strings.Contains(withoutWorkspace, "lee la documentación") {
		t.Errorf("the sentence promises the documentation to a provider that cannot read it: %q", withoutWorkspace)
	}
}
