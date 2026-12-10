package prompt

import (
	"fmt"
	"strings"
)

// SchemaPrompt is the JSON schema identifier for prompt assembly artifacts.
const SchemaPrompt = "pandorx.prompt/v1"

// BlockType indicates whether a prompt block is cacheable or ephemeral.
type BlockType int

const (
	BlockStatic  BlockType = iota // Cacheable: system instructions, invariants, tool catalog
	BlockDynamic                  // Ephemeral: user request, RAG matches, recent history
)

// Block represents a section of the assembled prompt.
type Block struct {
	// Type indicates whether this block is static (cacheable) or dynamic (ephemeral).
	Type BlockType

	// Label is a human-readable identifier for this block.
	Label string

	// Content is the text content of this block.
	Content string

	// Tokens is the estimated token count.
	Tokens int
}

// CacheBreakpoint marks the boundary between cacheable and ephemeral content.
// Different providers use different markers:
//   - Claude: {"type": "text", "text": "...", "cache_control": {"type": "ephemeral"}}
//   - Gemini: cacheable content prefix
type CacheBreakpoint struct {
	// Position is the character offset where the breakpoint occurs.
	Position int

	// StaticTokens is the token count of all static blocks before the breakpoint.
	StaticTokens int

	// DynamicTokens is the token count of all dynamic blocks after the breakpoint.
	DynamicTokens int
}

// PromptMetadata carries cache-related information for the assembled prompt.
type PromptMetadata struct {
	// TotalTokens is the total estimated token count.
	TotalTokens int

	// StaticTokens is the token count of static (cacheable) blocks.
	StaticTokens int

	// DynamicTokens is the token count of dynamic (ephemeral) blocks.
	DynamicTokens int

	// Breakpoint indicates where cacheable content ends and ephemeral begins.
	Breakpoint *CacheBreakpoint

	// HasStatic reports whether there are any static blocks.
	HasStatic bool

	// HasDynamic reports whether there are any dynamic blocks.
	HasDynamic bool
}

// AssembledPrompt is the result of prompt assembly.
type AssembledPrompt struct {
	// FullText is the complete prompt text.
	FullText string

	// Blocks are the individual blocks in order.
	Blocks []Block

	// Metadata carries cache-related information.
	Metadata PromptMetadata
}

// PromptBuilder assembles prompts with cache-aware block separation.
type PromptBuilder struct {
	// StaticBlocks are cacheable blocks (system instructions, invariants, etc.).
	StaticBlocks []Block

	// DynamicBlocks are ephemeral blocks (user request, RAG matches, etc.).
	DynamicBlocks []Block

	// Separator is the text between blocks.
	Separator string
}

// NewPromptBuilder creates a builder with default settings.
func NewPromptBuilder() *PromptBuilder {
	return &PromptBuilder{
		Separator: "\n\n---\n\n",
	}
}

// AddStaticBlock adds a cacheable block (system instructions, role mandate,
// project invariants, tool catalog definitions).
func (pb *PromptBuilder) AddStaticBlock(label, content string, tokens int) {
	pb.StaticBlocks = append(pb.StaticBlocks, Block{
		Type:    BlockStatic,
		Label:   label,
		Content: content,
		Tokens:  tokens,
	})
}

// AddDynamicBlock adds an ephemeral block (user request, RAG matches,
// recent history).
func (pb *PromptBuilder) AddDynamicBlock(label, content string, tokens int) {
	pb.DynamicBlocks = append(pb.DynamicBlocks, Block{
		Type:    BlockDynamic,
		Label:   label,
		Content: content,
		Tokens:  tokens,
	})
}

// AddSystemInstructions adds system instructions as a static block.
func (pb *PromptBuilder) AddSystemInstructions(instructions string, tokens int) {
	pb.AddStaticBlock("System Instructions", instructions, tokens)
}

// AddRoleMandate adds the role mandate as a static block.
func (pb *PromptBuilder) AddRoleMandate(mandate string, tokens int) {
	pb.AddStaticBlock("Role Mandate", mandate, tokens)
}

// AddProjectInvariants adds project invariants as a static block.
func (pb *PromptBuilder) AddProjectInvariants(invariants string, tokens int) {
	pb.AddStaticBlock("Project Invariants", invariants, tokens)
}

// AddToolCatalog adds tool catalog definitions as a static block.
func (pb *PromptBuilder) AddToolCatalog(catalog string, tokens int) {
	pb.AddStaticBlock("Tool Catalog", catalog, tokens)
}

// AddUserRequest adds the user's current request as a dynamic block.
func (pb *PromptBuilder) AddUserRequest(request string, tokens int) {
	pb.AddDynamicBlock("User Request", request, tokens)
}

// AddRAGMatches adds retrieved context matches as a dynamic block.
func (pb *PromptBuilder) AddRAGMatches(matches string, tokens int) {
	pb.AddDynamicBlock("RAG Matches", matches, tokens)
}

// AddRecentHistory adds recent conversation history as a dynamic block.
func (pb *PromptBuilder) AddRecentHistory(history string, tokens int) {
	pb.AddDynamicBlock("Recent History", history, tokens)
}

// Build assembles all blocks into an AssembledPrompt with cache metadata.
func (pb *PromptBuilder) Build() (*AssembledPrompt, error) {
	if pb == nil {
		return nil, fmt.Errorf("prompt: PromptBuilder is nil")
	}

	var allBlocks []Block
	var sb strings.Builder

	staticTokens := 0
	dynamicTokens := 0
	charOffset := 0

	// Write static blocks first.
	for i, block := range pb.StaticBlocks {
		if i > 0 || len(allBlocks) > 0 {
			sb.WriteString(pb.Separator)
			charOffset += len(pb.Separator)
		}
		sb.WriteString(formatBlock(block))
		charOffset += len(formatBlock(block))
		staticTokens += block.Tokens
		allBlocks = append(allBlocks, block)
	}

	// Write dynamic blocks after.
	for i, block := range pb.DynamicBlocks {
		if i > 0 || len(allBlocks) > 0 {
			sb.WriteString(pb.Separator)
			charOffset += len(pb.Separator)
		}
		sb.WriteString(formatBlock(block))
		charOffset += len(formatBlock(block))
		dynamicTokens += block.Tokens
		allBlocks = append(allBlocks, block)
	}

	totalTokens := staticTokens + dynamicTokens

	var breakpoint *CacheBreakpoint
	if len(pb.StaticBlocks) > 0 && len(pb.DynamicBlocks) > 0 {
		// Breakpoint is at the end of static blocks (before the separator to dynamic).
		breakpoint = &CacheBreakpoint{
			Position:      charOffset - len(pb.Separator) - len(formatBlock(pb.DynamicBlocks[0])),
			StaticTokens:  staticTokens,
			DynamicTokens: dynamicTokens,
		}
		// Recalculate: breakpoint is after all static content + last separator.
		breakpoint.Position = 0
		for _, block := range pb.StaticBlocks {
			breakpoint.Position += len(formatBlock(block))
			breakpoint.Position += len(pb.Separator)
		}
	}

	metadata := PromptMetadata{
		TotalTokens:   totalTokens,
		StaticTokens:  staticTokens,
		DynamicTokens: dynamicTokens,
		Breakpoint:    breakpoint,
		HasStatic:     len(pb.StaticBlocks) > 0,
		HasDynamic:    len(pb.DynamicBlocks) > 0,
	}

	return &AssembledPrompt{
		FullText: sb.String(),
		Blocks:   allBlocks,
		Metadata: metadata,
	}, nil
}

// formatBlock returns the formatted text for a single block.
func formatBlock(b Block) string {
	var sb strings.Builder
	sb.WriteString("## ")
	sb.WriteString(b.Label)
	sb.WriteString("\n")
	sb.WriteString(b.Content)
	return sb.String()
}

// GetStaticBlocks returns a copy of the static blocks.
func (pb *PromptBuilder) GetStaticBlocks() []Block {
	if pb == nil {
		return nil
	}
	result := make([]Block, len(pb.StaticBlocks))
	copy(result, pb.StaticBlocks)
	return result
}

// GetDynamicBlocks returns a copy of the dynamic blocks.
func (pb *PromptBuilder) GetDynamicBlocks() []Block {
	if pb == nil {
		return nil
	}
	result := make([]Block, len(pb.DynamicBlocks))
	copy(result, pb.DynamicBlocks)
	return result
}

// EstimateTokens provides a rough token estimate for text.
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + 3) / 4
}

// BuildClaudePrompt formats the assembled prompt for Claude's API,
// adding cache_control markers for static blocks.
func BuildClaudePrompt(ap *AssembledPrompt) []map[string]interface{} {
	if ap == nil {
		return nil
	}

	var content []map[string]interface{}

	for _, block := range ap.Blocks {
		entry := map[string]interface{}{
			"type": "text",
			"text": block.Content,
		}

		if block.Type == BlockStatic {
			entry["cache_control"] = map[string]string{
				"type": "ephemeral",
			}
		}

		content = append(content, entry)
	}

	return content
}

// BuildGeminiPrompt formats the assembled prompt for Gemini's API,
// where the prefix is cacheable and suffix is ephemeral.
func BuildGeminiPrompt(ap *AssembledPrompt) string {
	if ap == nil {
		return ""
	}
	// For Gemini, the full text is already ordered: static first, dynamic after.
	// The API handles caching based on the prefix stability.
	return ap.FullText
}
