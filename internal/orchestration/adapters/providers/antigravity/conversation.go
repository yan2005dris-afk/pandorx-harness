package antigravity

import (
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// conversationPrompt renders the prior turns into the prompt.
//
// Without a native session ID, agy gets the preceding turns as a transcript.
// A resumed session already owns those turns, so only the current prompt is
// sent in that case.
func conversationPrompt(req run_flow.ProviderRequest) string {
	if req.SessionID != "" || len(req.History) == 0 {
		return req.Prompt
	}
	var b strings.Builder
	b.WriteString("Conversación previa:\n\n")
	for _, turn := range req.History {
		who := "Persona"
		if turn.Role == "assistant" {
			who = "Orquestador"
		}
		b.WriteString(who)
		b.WriteString(": ")
		b.WriteString(turn.Content)
		b.WriteString("\n\n")
	}
	b.WriteString(req.Prompt)
	return b.String()
}
