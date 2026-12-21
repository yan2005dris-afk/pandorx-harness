package delegation

import (
	"strings"
	"testing"
)

// TestDelegateReviewPromptAdaptsForNonWorkspaceReader checks that when the reviewer
// does not have workspace reading / tool calling capabilities, the prompt adapts
// by inlining the diff/change without requiring local tool execution, while
// preserving the findings contract.
func TestDelegateReviewPromptAdaptsForNonWorkspaceReader(t *testing.T) {
	prompt := delegateReviewPrompt("pdd/active/x/ticket.md", true, "", workspaceFilesOS{}, false)

	if strings.Contains(prompt, "Open them") || strings.Contains(prompt, "Read it first") {
		t.Errorf("prompt asks reviewer to open or read files with tools:\n%s", prompt)
	}
	if !strings.Contains(prompt, "{{change}}") {
		t.Errorf("prompt should include diff / change reference or placeholder:\n%s", prompt)
	}
	if !strings.Contains(prompt, "{{work}}") {
		t.Errorf("prompt should include work placeholder:\n%s", prompt)
	}

	for _, want := range []string{
		`"id"`,
		`"lens"`,
		`"location"`,
		`"severity"`,
		`"claim"`,
		"[]",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the review prompt does not declare %q:\n%s", want, prompt)
		}
	}
}

// TestDelegateReviewPromptDemandsTheFindingsContract covers the contract
// between the delegation and the engine.
//
// The engine reads the findings of a lens out of a JSON array. A review
// prompt that does not ask for one gets a review written in prose, and a
// review in prose is a review the engine cannot read: it used to end up
// with no findings at all, which the engine read as a review that
// approved the work.
func TestDelegateReviewPromptDemandsTheFindingsContract(t *testing.T) {
	prompt := delegateReviewPrompt("", false, "", workspaceFilesOS{}, true)

	for _, want := range []string{
		`"id"`,
		`"lens"`,
		`"location"`,
		`"severity"`,
		`"claim"`,
		"[]",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the review prompt does not declare %q:\n%s", want, prompt)
		}
	}
}

// TestDelegateReviewPromptKeepsTheWorkByReference guards the reason the
// prompt does not paste the work: a delegated work can be long, and a
// prompt that pasted it would grow with it.
func TestDelegateReviewPromptKeepsTheWorkByReference(t *testing.T) {
	prompt := delegateReviewPrompt("pdd/active/x/ticket.md", true, "", workspaceFilesOS{}, true)
	if !strings.Contains(prompt, "{{work}}") {
		t.Errorf("the review prompt does not point at the work by reference:\n%s", prompt)
	}
	if !strings.Contains(prompt, "pdd/active/x/ticket.md") {
		t.Errorf("the review prompt does not point at the ticket:\n%s", prompt)
	}
	if !strings.Contains(prompt, "{{change}}") {
		t.Errorf("the review prompt does not point at the changed files:\n%s", prompt)
	}
}

// TestDelegateReviewPromptCarriesTheMandateOfTheLens proves that the review
// prompt asks for the mandate of the lens it runs.
//
// A lens that is only named is not enforced: the reviewer receives
// "specs-contract" and has to guess what it means, and the five lenses become
// one lens. The mandate is the sentence that says what to look at, and it
// travels in the prompt so that no template has to remember it.
func TestDelegateReviewPromptCarriesTheMandateOfTheLens(t *testing.T) {
	prompt := delegateReviewPrompt("", false, "", workspaceFilesOS{}, true)

	if !strings.Contains(prompt, "{{lens_mandate}}") {
		t.Errorf("the review prompt does not carry the mandate of the lens:\n%s", prompt)
	}
	if !strings.Contains(prompt, "mandate") {
		t.Errorf("the review prompt does not mention the mandate:\n%s", prompt)
	}
}
