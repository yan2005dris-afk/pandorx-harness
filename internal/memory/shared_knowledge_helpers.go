package memory

import (
	"strings"
	"unicode"
)

// The helpers below live in memory because both the memory context and the
// knowledge context use them. Keeping them here lets knowledge import memory
// without a cycle (memory never imports knowledge).

// NormalizeProjectCategory maps supported category names and legacy aliases
// to the canonical project-memory taxonomy.
func NormalizeProjectCategory(raw string) string {
	cat := strings.TrimSpace(strings.ToLower(raw))
	switch cat {
	case "decision", "architecture", "architectural", "design", "adr", "fix", "bug_fix":
		return "decision"
	case "pattern", "convention":
		return "convention"
	case "proposal", "idea", "consideration", "note":
		return "proposal"
	case "gotcha", "risk", "warning", "caveat":
		return "gotcha"
	case "constraint", "invariant":
		return "constraint"
	case "history", "log", "episode":
		return "history"
	default:
		return cat
	}
}

// NormalizeKnowledgeQuery returns the canonical key of a knowledge query:
// case and spacing do not distinguish two queries.
func NormalizeKnowledgeQuery(query string) string {
	return strings.Join(strings.Fields(strings.ToLower(query)), " ")
}

// FTS5MatchQuery sanitizes free-text input into safe double-quoted OR tokens
// for an FTS5 MATCH expression.
func FTS5MatchQuery(query string) string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(query) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tok := cur.String()
			if len(tok) > 1 {
				tokens = append(tokens, `"`+tok+`"`)
			}
			cur.Reset()
		}
	}
	if cur.Len() > 1 {
		tokens = append(tokens, `"`+cur.String()+`"`)
	}
	return strings.Join(tokens, " OR ")
}
