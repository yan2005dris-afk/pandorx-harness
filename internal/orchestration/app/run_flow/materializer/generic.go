package materializer

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// GenericPromptMaterializer is the fallback materializer for providers without
// native skill directories (codex, ollama, minimax, mcode). It renders
// capability records as a prompt injection block and returns empty Args.
type GenericPromptMaterializer struct{}

// Ensure compile-time satisfaction of ProviderMaterializer.
var _ ProviderMaterializer = (*GenericPromptMaterializer)(nil)

// Provider returns a generic identifier. This materializer is used as a
// fallback, so the provider name is not fixed.
func (m *GenericPromptMaterializer) Provider() string {
	return "generic"
}

// Materialize renders capability records as a prompt injection block.
// It returns empty Args and no cleanup since no files are written.
func (m *GenericPromptMaterializer) Materialize(_ context.Context, req MaterializeRequest) (MaterializeResult, error) {
	if req.Records == nil {
		return MaterializeResult{}, nil
	}
	// Capability records are rendered as a prompt injection block.
	// The caller is responsible for prepending the rendered block to the
	// provider's prompt. This materializer does not write any files.
	_ = renderPromptBlock(req.Records)
	return MaterializeResult{}, nil
}

// renderPromptBlock renders capability records as a markdown block suitable
// for injection into a provider prompt.
func renderPromptBlock(records *run_flow.CapabilityRecords) string {
	var sb strings.Builder
	sb.WriteString("## Capabilities\n\n")
	if len(records.Skills) > 0 {
		sb.WriteString("### Skills\n\n")
		for _, skill := range records.Skills {
			sb.WriteString(fmt.Sprintf("- **%s**: %s\n", skill.ID, skill.Description))
		}
		sb.WriteString("\n")
	}
	if len(records.MCPServers) > 0 {
		sb.WriteString("### MCP Servers\n\n")
		for _, server := range records.MCPServers {
			sb.WriteString(fmt.Sprintf("- **%s**: %s\n", server.ID, server.Description))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
