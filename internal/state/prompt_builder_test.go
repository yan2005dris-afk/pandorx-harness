package state

import (
	"strings"
	"testing"
)

func TestPromptBuilder_Nil(t *testing.T) {
	var pb *PromptBuilder
	_, err := pb.Build()
	if err == nil {
		t.Error("expected error for nil builder, got nil")
	} else if !strings.Contains(err.Error(), "PromptBuilder is nil") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestPromptBuilder_Empty(t *testing.T) {
	pb := NewPromptBuilder()
	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ap == nil {
		t.Fatal("result should not be nil")
	}
	if ap.FullText != "" {
		t.Errorf("FullText = %q, want empty", ap.FullText)
	}
	if len(ap.Blocks) != 0 {
		t.Errorf("Blocks = %d, want 0", len(ap.Blocks))
	}
	if ap.Metadata.TotalTokens != 0 {
		t.Errorf("TotalTokens = %d, want 0", ap.Metadata.TotalTokens)
	}
	if ap.Metadata.HasStatic {
		t.Error("HasStatic should be false")
	}
	if ap.Metadata.HasDynamic {
		t.Error("HasDynamic should be false")
	}
	if ap.Metadata.Breakpoint != nil {
		t.Error("Breakpoint should be nil for empty prompt")
	}
}

func TestPromptBuilder_OnlyStatic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("You are a helpful assistant.", 5)
	pb.AddRoleMandate("Follow the project conventions.", 4)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(ap.Blocks) != 2 {
		t.Errorf("Blocks = %d, want 2", len(ap.Blocks))
	}

	// All blocks should be static.
	for i, b := range ap.Blocks {
		if b.Type != BlockStatic {
			t.Errorf("Block[%d].Type = %v, want BlockStatic", i, b.Type)
		}
	}

	if ap.Metadata.StaticTokens != 9 {
		t.Errorf("StaticTokens = %d, want 9", ap.Metadata.StaticTokens)
	}
	if ap.Metadata.DynamicTokens != 0 {
		t.Errorf("DynamicTokens = %d, want 0", ap.Metadata.DynamicTokens)
	}
	if ap.Metadata.HasStatic != true {
		t.Error("HasStatic should be true")
	}
	if ap.Metadata.HasDynamic != false {
		t.Error("HasDynamic should be false")
	}
	if ap.Metadata.Breakpoint != nil {
		t.Error("Breakpoint should be nil when no dynamic blocks")
	}

	// Check content contains both blocks.
	if !strings.Contains(ap.FullText, "System Instructions") {
		t.Error("FullText should contain 'System Instructions'")
	}
	if !strings.Contains(ap.FullText, "Role Mandate") {
		t.Error("FullText should contain 'Role Mandate'")
	}
}

func TestPromptBuilder_OnlyDynamic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddUserRequest("Please implement the feature.", 6)
	pb.AddRAGMatches("Relevant context from memory.", 5)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(ap.Blocks) != 2 {
		t.Errorf("Blocks = %d, want 2", len(ap.Blocks))
	}

	for i, b := range ap.Blocks {
		if b.Type != BlockDynamic {
			t.Errorf("Block[%d].Type = %v, want BlockDynamic", i, b.Type)
		}
	}

	if ap.Metadata.StaticTokens != 0 {
		t.Errorf("StaticTokens = %d, want 0", ap.Metadata.StaticTokens)
	}
	if ap.Metadata.DynamicTokens != 11 {
		t.Errorf("DynamicTokens = %d, want 11", ap.Metadata.DynamicTokens)
	}
	if ap.Metadata.Breakpoint != nil {
		t.Error("Breakpoint should be nil when no static blocks")
	}
}

func TestPromptBuilder_StaticAndDynamic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("You are a coding assistant.", 5)
	pb.AddProjectInvariants("Do not modify docs/tesis.", 4)
	pb.AddUserRequest("Implement the new API endpoint.", 6)
	pb.AddRecentHistory("User: Can you help?\nAssistant: Sure.", 5)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(ap.Blocks) != 4 {
		t.Errorf("Blocks = %d, want 4", len(ap.Blocks))
	}

	// First 2 blocks should be static.
	if ap.Blocks[0].Type != BlockStatic {
		t.Error("Block[0] should be static")
	}
	if ap.Blocks[1].Type != BlockStatic {
		t.Error("Block[1] should be static")
	}

	// Last 2 blocks should be dynamic.
	if ap.Blocks[2].Type != BlockDynamic {
		t.Error("Block[2] should be dynamic")
	}
	if ap.Blocks[3].Type != BlockDynamic {
		t.Error("Block[3] should be dynamic")
	}

	if ap.Metadata.StaticTokens != 9 {
		t.Errorf("StaticTokens = %d, want 9", ap.Metadata.StaticTokens)
	}
	if ap.Metadata.DynamicTokens != 11 {
		t.Errorf("DynamicTokens = %d, want 11", ap.Metadata.DynamicTokens)
	}
	if ap.Metadata.TotalTokens != 20 {
		t.Errorf("TotalTokens = %d, want 20", ap.Metadata.TotalTokens)
	}

	// Breakpoint should exist.
	if ap.Metadata.Breakpoint == nil {
		t.Error("Breakpoint should not be nil with both static and dynamic blocks")
	} else {
		if ap.Metadata.Breakpoint.StaticTokens != 9 {
			t.Errorf("Breakpoint.StaticTokens = %d, want 9", ap.Metadata.Breakpoint.StaticTokens)
		}
		if ap.Metadata.Breakpoint.DynamicTokens != 11 {
			t.Errorf("Breakpoint.DynamicTokens = %d, want 11", ap.Metadata.Breakpoint.DynamicTokens)
		}
	}

	// Static blocks should appear before dynamic blocks in FullText.
	staticIdx := strings.Index(ap.FullText, "System Instructions")
	dynamicIdx := strings.Index(ap.FullText, "User Request")
	if staticIdx >= dynamicIdx {
		t.Error("static blocks should appear before dynamic blocks in FullText")
	}
}

func TestPromptBuilder_BlockOrder(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("System rules.", 3)
	pb.AddRoleMandate("Role: implementer.", 3)
	pb.AddProjectInvariants("Invariant: hexagonal architecture.", 4)
	pb.AddToolCatalog("Tools: search, edit, run.", 3)
	pb.AddUserRequest("Build the feature.", 3)
	pb.AddRAGMatches("Context from memory.", 3)
	pb.AddRecentHistory("Previous turns.", 3)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify block order: static first, then dynamic.
	expectedLabels := []string{
		"System Instructions",
		"Role Mandate",
		"Project Invariants",
		"Tool Catalog",
		"User Request",
		"RAG Matches",
		"Recent History",
	}

	if len(ap.Blocks) != len(expectedLabels) {
		t.Fatalf("Blocks = %d, want %d", len(ap.Blocks), len(expectedLabels))
	}

	for i, expected := range expectedLabels {
		if ap.Blocks[i].Label != expected {
			t.Errorf("Block[%d].Label = %q, want %q", i, ap.Blocks[i].Label, expected)
		}
	}
}

func TestPromptBuilder_Separator(t *testing.T) {
	pb := &PromptBuilder{
		Separator: "\n===\n",
	}
	pb.AddStaticBlock("A", "content A", 3)
	pb.AddDynamicBlock("B", "content B", 3)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(ap.FullText, "===\n") {
		t.Error("FullText should contain the custom separator")
	}
}

func TestPromptBuilder_GetStaticBlocks(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("Rules.", 3)
	pb.AddRoleMandate("Role.", 2)

	static := pb.GetStaticBlocks()
	if len(static) != 2 {
		t.Errorf("GetStaticBlocks() = %d, want 2", len(static))
	}

	// Modifying the returned slice should not affect the builder.
	static[0].Content = "modified"
	if pb.StaticBlocks[0].Content == "modified" {
		t.Error("GetStaticBlocks() should return a copy")
	}
}

func TestPromptBuilder_GetDynamicBlocks(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddUserRequest("Request.", 3)

	dynamic := pb.GetDynamicBlocks()
	if len(dynamic) != 1 {
		t.Errorf("GetDynamicBlocks() = %d, want 1", len(dynamic))
	}

	// Modifying the returned slice should not affect the builder.
	dynamic[0].Content = "modified"
	if pb.DynamicBlocks[0].Content == "modified" {
		t.Error("GetDynamicBlocks() should return a copy")
	}
}

func TestPromptBuilder_GetBlocks_Nil(t *testing.T) {
	var pb *PromptBuilder

	static := pb.GetStaticBlocks()
	if static != nil {
		t.Error("GetStaticBlocks() on nil should return nil")
	}

	dynamic := pb.GetDynamicBlocks()
	if dynamic != nil {
		t.Error("GetDynamicBlocks() on nil should return nil")
	}
}

func TestEstimateTokensHeuristic(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{
			name: "empty",
			text: "",
			want: 0,
		},
		{
			name: "4 chars",
			text: "abcd",
			want: 1,
		},
		{
			name: "8 chars",
			text: "abcdefgh",
			want: 2,
		},
		{
			name: "100 chars",
			text: strings.Repeat("a", 100),
			want: 25,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EstimateTokens(tt.text)
			if got != tt.want {
				t.Errorf("EstimateTokens(%q) = %d, want %d", tt.text, got, tt.want)
			}
		})
	}
}

func TestBuildClaudePrompt(t *testing.T) {
	// Nil input.
	if got := BuildClaudePrompt(nil); got != nil {
		t.Error("BuildClaudePrompt(nil) should return nil")
	}

	// Valid prompt.
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("You are an assistant.", 5)
	pb.AddUserRequest("Help me.", 3)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries := BuildClaudePrompt(ap)
	if len(entries) != 2 {
		t.Errorf("entries = %d, want 2", len(entries))
	}

	// First entry (static) should have cache_control.
	if cacheCtrl, ok := entries[0]["cache_control"].(map[string]string); !ok {
		t.Error("static block should have cache_control")
	} else if cacheCtrl["type"] != "ephemeral" {
		t.Errorf("cache_control.type = %q, want %q", cacheCtrl["type"], "ephemeral")
	}

	// Second entry (dynamic) should NOT have cache_control.
	if _, ok := entries[1]["cache_control"]; ok {
		t.Error("dynamic block should not have cache_control")
	}

	// All entries should have type and text.
	for i, entry := range entries {
		if entry["type"] != "text" {
			t.Errorf("entry[%d].type = %v, want %q", i, entry["type"], "text")
		}
		if _, ok := entry["text"].(string); !ok {
			t.Errorf("entry[%d].text should be a string", i)
		}
	}
}

func TestBuildClaudePrompt_OnlyStatic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("Rules.", 3)
	pb.AddRoleMandate("Role.", 2)

	ap, _ := pb.Build()
	entries := BuildClaudePrompt(ap)

	// All entries should have cache_control.
	for i, entry := range entries {
		if _, ok := entry["cache_control"].(map[string]string); !ok {
			t.Errorf("entry[%d] should have cache_control (all static)", i)
		}
	}
}

func TestBuildClaudePrompt_OnlyDynamic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddUserRequest("Request.", 3)

	ap, _ := pb.Build()
	entries := BuildClaudePrompt(ap)

	// No entry should have cache_control.
	for i, entry := range entries {
		if _, ok := entry["cache_control"]; ok {
			t.Errorf("entry[%d] should not have cache_control (all dynamic)", i)
		}
	}
}

func TestBuildGeminiPrompt(t *testing.T) {
	// Nil input.
	if got := BuildGeminiPrompt(nil); got != "" {
		t.Error("BuildGeminiPrompt(nil) should return empty string")
	}

	// Valid prompt.
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("You are an assistant.", 5)
	pb.AddUserRequest("Help me.", 3)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := BuildGeminiPrompt(ap)
	if got != ap.FullText {
		t.Error("BuildGeminiPrompt should return the full text")
	}
}

func TestPromptBuilder_CacheBreakpoint(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("System rules for the assistant.", 10)
	pb.AddProjectInvariants("Project invariants.", 5)
	pb.AddUserRequest("User's request here.", 8)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if ap.Metadata.Breakpoint == nil {
		t.Fatal("Breakpoint should not be nil")
	}

	bp := ap.Metadata.Breakpoint
	if bp.StaticTokens != 15 {
		t.Errorf("Breakpoint.StaticTokens = %d, want 15", bp.StaticTokens)
	}
	if bp.DynamicTokens != 8 {
		t.Errorf("Breakpoint.DynamicTokens = %d, want 8", bp.DynamicTokens)
	}
	if bp.Position <= 0 {
		t.Errorf("Breakpoint.Position = %d, should be > 0", bp.Position)
	}

	// The breakpoint position should be within the full text.
	if bp.Position > len(ap.FullText) {
		t.Errorf("Breakpoint.Position = %d exceeds FullText length = %d", bp.Position, len(ap.FullText))
	}
}

func TestPromptBuilder_MultipleStaticMultipleDynamic(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddStaticBlock("Static 1", "Content of static block 1.", 10)
	pb.AddStaticBlock("Static 2", "Content of static block 2.", 10)
	pb.AddStaticBlock("Static 3", "Content of static block 3.", 10)
	pb.AddDynamicBlock("Dynamic 1", "Content of dynamic block 1.", 8)
	pb.AddDynamicBlock("Dynamic 2", "Content of dynamic block 2.", 8)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(ap.Blocks) != 5 {
		t.Errorf("Blocks = %d, want 5", len(ap.Blocks))
	}

	// Verify types.
	for i := 0; i < 3; i++ {
		if ap.Blocks[i].Type != BlockStatic {
			t.Errorf("Block[%d] should be static", i)
		}
	}
	for i := 3; i < 5; i++ {
		if ap.Blocks[i].Type != BlockDynamic {
			t.Errorf("Block[%d] should be dynamic", i)
		}
	}

	if ap.Metadata.StaticTokens != 30 {
		t.Errorf("StaticTokens = %d, want 30", ap.Metadata.StaticTokens)
	}
	if ap.Metadata.DynamicTokens != 16 {
		t.Errorf("DynamicTokens = %d, want 16", ap.Metadata.DynamicTokens)
	}
	if ap.Metadata.TotalTokens != 46 {
		t.Errorf("TotalTokens = %d, want 46", ap.Metadata.TotalTokens)
	}
}

func TestPromptBuilder_FullTextContainsAllContent(t *testing.T) {
	pb := NewPromptBuilder()
	pb.AddSystemInstructions("System: follow rules.", 5)
	pb.AddRoleMandate("Role: implementer.", 4)
	pb.AddProjectInvariants("Invariant: no CGO.", 3)
	pb.AddToolCatalog("Tools: search, edit.", 3)
	pb.AddUserRequest("Implement feature X.", 4)
	pb.AddRAGMatches("Match: relevant code.", 3)
	pb.AddRecentHistory("Turn 1: hello.", 3)

	ap, err := pb.Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedContents := []string{
		"System: follow rules.",
		"Role: implementer.",
		"Invariant: no CGO.",
		"Tools: search, edit.",
		"Implement feature X.",
		"Match: relevant code.",
		"Turn 1: hello.",
	}

	for _, expected := range expectedContents {
		if !strings.Contains(ap.FullText, expected) {
			t.Errorf("FullText should contain %q", expected)
		}
	}
}

func TestFormatBlock(t *testing.T) {
	block := Block{
		Type:    BlockStatic,
		Label:   "Test Label",
		Content: "Test content here.",
		Tokens:  5,
	}

	got := formatBlock(block)
	want := "## Test Label\nTest content here."
	if got != want {
		t.Errorf("formatBlock() = %q, want %q", got, want)
	}
}

func TestBlockType(t *testing.T) {
	// Verify BlockType constants.
	if BlockStatic != 0 {
		t.Errorf("BlockStatic = %d, want 0", BlockStatic)
	}
	if BlockDynamic != 1 {
		t.Errorf("BlockDynamic = %d, want 1", BlockDynamic)
	}
}

func TestSchemaPrompt(t *testing.T) {
	if SchemaPrompt != "pandorx.prompt/v1" {
		t.Errorf("SchemaPrompt = %q, want %q", SchemaPrompt, "pandorx.prompt/v1")
	}
}
