package claude

import (
	"crypto/rand"
	"fmt"
)

// newSessionID returns a fresh version 4 UUID in the canonical textual form
// Claude Code expects for --session-id.
//
// The harness owns the lifecycle of the conversation; the provider owns the
// identifier of the session it opened. The id is a random uuid: it is not a
// credential, but it opens a conversation, so it is never derived from
// anything the workspace holds.
func newSessionID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("claude: session id: %w", err)
	}
	buf[6] = (buf[6] & 0x0f) | 0x40 // version 4
	buf[8] = (buf[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", buf[0:4], buf[4:6], buf[6:8], buf[8:10], buf[10:16]), nil
}
