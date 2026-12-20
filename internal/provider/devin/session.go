package devin

import "strings"

// sessionArgs returns the flags that continue an existing Devin session.
//
// Devin names its sessions itself (for example "brisk-otter") and has no
// flag to open one under a harness-chosen id, unlike claude's --session-id.
// Print mode does not document returning the id it assigned either, so the
// adapter only ever resumes an id the caller already holds; it never opens a
// conversation under an invented one.
func sessionArgs(sessionID string) []string {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		return nil
	}
	return []string{"-r", id}
}

// sessionOf links a response with the session the turn actually used. The id
// is the one the request carried: without it there is nothing to report, and
// an empty answer is honest where a fabricated id would break the next turn.
func sessionOf(sessionID string) (id string, resumed bool) {
	id = strings.TrimSpace(sessionID)
	return id, id != ""
}
