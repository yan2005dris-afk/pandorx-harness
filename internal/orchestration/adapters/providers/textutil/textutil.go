package textutil

import (
	"encoding/json"
	"fmt"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// SplitLines splits a string by newline. If s is empty, it returns nil.
func SplitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// CountChangedLines estimates how many lines a corrected string changes
// compared to original, defined as added lines plus removed lines (symmetric
// difference between distinct non-empty line sets). If original equals
// corrected, it returns 0. Repeated empty lines are ignored.
func CountChangedLines(original, corrected string) int {
	if original == corrected {
		return 0
	}

	origSet := make(map[string]struct{})
	for _, l := range SplitLines(original) {
		if l == "" {
			continue
		}
		origSet[l] = struct{}{}
	}

	corrSet := make(map[string]struct{})
	for _, l := range SplitLines(corrected) {
		if l == "" {
			continue
		}
		corrSet[l] = struct{}{}
	}

	changed := 0
	for l := range corrSet {
		if _, ok := origSet[l]; !ok {
			changed++
		}
	}
	for l := range origSet {
		if _, ok := corrSet[l]; !ok {
			changed++
		}
	}

	return changed
}

// ExtractJSONArray returns the elements of the first JSON array in output.
//
// The reviewer is a language model: its answer is prose that usually
// *contains* the array, not the array itself. Brackets that belong to the
// prose ("[RISK-1 — HIGH]") are not arrays, and taking the text from the
// first "[" to the last "]" turns them into one.
//
// A JSON array starts with "[" followed by whitespace and then a value, so
// only those positions are candidates. Every candidate is decoded with a
// json.Decoder and the first one that decodes wins.
//
// When no candidate decodes the function returns an explicit error. An
// unreadable answer is a failure the caller has to see, never a review
// that found nothing.
func ExtractJSONArray(output string) ([]json.RawMessage, error) {
	var firstErr error
	for _, start := range jsonArrayStarts(output) {
		decoder := json.NewDecoder(strings.NewReader(output[start:]))
		var items []json.RawMessage
		if err := decoder.Decode(&items); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		return items, nil
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, fmt.Errorf("no JSON array found in reviewer output")
}

// jsonArrayStarts returns the offsets where a JSON array can begin.
//
// After the bracket only whitespace and the start of a value may follow:
// "]", "{", a quote, a digit, "-" or one of the literals true, false and
// null. A letter that starts a word is prose, so "[RISK-1]" is not a
// candidate and never reaches the decoder.
func jsonArrayStarts(output string) []int {
	var starts []int
	for i := 0; i < len(output); i++ {
		if output[i] != '[' {
			continue
		}
		j := i + 1
		for j < len(output) && isJSONSpace(output[j]) {
			j++
		}
		if j >= len(output) {
			continue
		}
		switch c := output[j]; {
		case c == ']' || c == '{' || c == '"' || c == '-' || c == 't' || c == 'f' || c == 'n':
			starts = append(starts, i)
		case c >= '0' && c <= '9':
			starts = append(starts, i)
		}
	}
	return starts
}

// isJSONSpace reports whether b is one of the four characters JSON allows
// as whitespace.
func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// ParseFindings reads the findings of a lens out of the reviewer's output.
//
// The lens is imposed by the caller, not by the answer: a model that labels
// its own lens wrong does not get to rename the lens.
//
// When the output carries no readable array the function returns an
// explicit error. It never returns an empty slice to mean "the reviewer
// found nothing": the caller has to be able to tell a review that passed
// from a review that could not be read.
func ParseFindings(lens orchestration.Lens, output string) ([]orchestration.Finding, error) {
	items, err := ExtractJSONArray(output)
	if err != nil {
		return nil, err
	}
	findings := make([]orchestration.Finding, 0, len(items))
	for _, item := range items {
		var finding orchestration.Finding
		if err := json.Unmarshal(item, &finding); err != nil {
			continue
		}
		finding.Lens = lens
		if err := finding.Validate(); err != nil {
			continue
		}
		findings = append(findings, finding)
	}
	if len(items) > 0 && len(findings) == 0 {
		return nil, fmt.Errorf("textutil: the reviewer returned %d items and none of them is a finding", len(items))
	}
	return findings, nil
}

// ParseFindingsForLenses reads the findings of a consolidated review pass
// out of the reviewer's output, attributing each finding to the lens the
// answer names.
//
// A finding that names no lens is attributed to the first lens of the pass.
// A finding that names a lens outside the pass is an error: the answer
// invented a perspective the review did not run.
//
// When the output carries no readable array the function returns the same
// explicit error ExtractJSONArray returns. It never returns an empty slice
// to mean "the reviewer found nothing": the caller has to be able to tell a
// review that passed from a review that could not be read.
func ParseFindingsForLenses(lenses []orchestration.Lens, output string) ([]orchestration.Finding, error) {
	if len(lenses) == 0 {
		return nil, fmt.Errorf("textutil: cannot parse findings for lenses: the lens set is empty")
	}
	items, err := ExtractJSONArray(output)
	if err != nil {
		return nil, err
	}
	allowed := make(map[orchestration.Lens]struct{}, len(lenses))
	for _, lens := range lenses {
		allowed[lens] = struct{}{}
	}
	findings := make([]orchestration.Finding, 0, len(items))
	for _, item := range items {
		var finding orchestration.Finding
		if err := json.Unmarshal(item, &finding); err != nil {
			continue
		}
		resolved, err := resolveLens(finding.Lens, lenses, allowed)
		if err != nil {
			return nil, err
		}
		finding.Lens = resolved
		if err := finding.Validate(); err != nil {
			continue
		}
		findings = append(findings, finding)
	}
	if len(items) > 0 && len(findings) == 0 {
		return nil, fmt.Errorf("textutil: the reviewer returned %d items and none of them is a finding", len(items))
	}
	return findings, nil
}

// resolveLens maps the lens an answer named onto the set of lenses the pass
// ran. An answer that names no lens belongs to the first lens of the pass; an
// answer that names a lens the pass did not run is an error.
func resolveLens(named orchestration.Lens, lenses []orchestration.Lens, allowed map[orchestration.Lens]struct{}) (orchestration.Lens, error) {
	if strings.TrimSpace(string(named)) == "" {
		return lenses[0], nil
	}
	parsed, err := orchestration.ParseLens(string(named))
	if err != nil {
		return "", fmt.Errorf("textutil: finding names an unknown lens %q: %w", named, err)
	}
	if _, ok := allowed[parsed]; !ok {
		return "", fmt.Errorf("textutil: finding names lens %q, which is not part of this review pass", parsed)
	}
	return parsed, nil
}

// WrapLensPrompt formats a prompt instructing the model to review an artifact
// through a specific lens and return a structured JSON array of findings.
func WrapLensPrompt(lens orchestration.Lens, base string) string {
	return fmt.Sprintf(`You are running the "%s" lens on the artifact below.
Respond with a JSON array of findings. Each finding has the shape:

{
  "id": "f_<16 hex chars>",
  "location": "<path>:<line>",
  "severity": "info|minor|major|critical",
  "claim": "<one sentence>",
  "proof_refs": ["<path>:<line>", ...],
  "evidence": "<concrete evidence>",
  "evidence_class": "direct|indirect|heuristic",
  "causal_disposition": "introduced|behavior_activated|worsened|pre_existing"
}

If you find no issues, return [].

Return ONLY the JSON array, no prose, no code fence.

Artifact:
%s`, lens, base)
}
