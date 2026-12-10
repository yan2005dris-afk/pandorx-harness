package knowledge

import (
	"context"
	"fmt"
	"sort"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/profile"
)

// MemoryMirrorSource provides the canonical memories and onboarding profile
// used to render the human-readable project views.
type MemoryMirrorSource interface {
	profile.ProfileReader
	ListDecisions(context.Context) ([]project.Decision, error)
}

// MemoryMirrorWriter writes the generated memory views into a workspace.
type MemoryMirrorWriter interface {
	WriteMemories(dir, content string) error
	WriteAgentsBlock(dir, content string) (bool, error)
}

// MemoryMirrorService renders only memories eligible for automatic use.
type MemoryMirrorService struct {
	source MemoryMirrorSource
	writer MemoryMirrorWriter
}

func NewMemoryMirrorService(source MemoryMirrorSource, writer MemoryMirrorWriter) *MemoryMirrorService {
	return &MemoryMirrorService{source: source, writer: writer}
}

// Regenerate rewrites MEMORIES.md and the managed AGENTS.md block from one
// deterministic snapshot of approved project memories.
func (s *MemoryMirrorService) Regenerate(ctx context.Context, dir string) (bool, error) {
	if s == nil || s.source == nil || s.writer == nil {
		return false, fmt.Errorf("memory mirror: source and writer are required")
	}
	if strings.TrimSpace(dir) == "" {
		return false, fmt.Errorf("memory mirror: workspace directory is required")
	}
	decisions, err := s.source.ListDecisions(ctx)
	if err != nil {
		return false, fmt.Errorf("memory mirror: list decisions: %w", err)
	}
	eligible := eligibleMirrorDecisions(decisions)
	profileReader := approvedProfileReader{source: s.source}
	profileService := profile.NewService(profileReader)
	memories, err := profileService.Memories(ctx)
	if err != nil {
		return false, fmt.Errorf("memory mirror: render profile memories: %w", err)
	}
	agentContext, err := profileService.AgentContext(ctx)
	if err != nil {
		return false, fmt.Errorf("memory mirror: render profile context: %w", err)
	}
	additional := nonStageMemories(eligible)
	if len(additional) > 0 {
		memories += renderMemoriesSection(additional)
		agentContext += renderAgentMemoriesSection(additional)
	}
	if err := s.writer.WriteMemories(dir, memories); err != nil {
		return false, err
	}
	written, err := s.writer.WriteAgentsBlock(dir, agentContext)
	if err != nil {
		return false, err
	}
	return written, nil
}

type approvedProfileReader struct {
	source MemoryMirrorSource
}

func (r approvedProfileReader) ListStages(ctx context.Context) ([]project.Decision, error) {
	stages, err := r.source.ListStages(ctx)
	if err != nil {
		return nil, err
	}
	return eligibleMirrorDecisions(stages), nil
}

func (r approvedProfileReader) GetState(ctx context.Context) (*project.ProjectState, error) {
	state, err := r.source.GetState(ctx)
	if err != nil || state == nil {
		return state, err
	}
	copy := *state
	copy.OpenWorkIDs = append([]string(nil), state.OpenWorkIDs...)
	sort.Strings(copy.OpenWorkIDs)
	return &copy, nil
}

func eligibleMirrorDecisions(decisions []project.Decision) []project.Decision {
	eligible := make([]project.Decision, 0, len(decisions))
	for _, decision := range decisions {
		state := decision.State
		if state == "" {
			state = project.MemoryStateApproved
		}
		if state != project.MemoryStateApproved || decision.NeedsReview {
			continue
		}
		eligible = append(eligible, decision)
	}
	return eligible
}

func nonStageMemories(decisions []project.Decision) []project.Decision {
	memories := make([]project.Decision, 0, len(decisions))
	for _, decision := range decisions {
		if decision.Stage == "" {
			memories = append(memories, decision)
		}
	}
	sort.Slice(memories, func(i, j int) bool {
		if memories[i].Category != memories[j].Category {
			return memories[i].Category < memories[j].Category
		}
		if memories[i].Title != memories[j].Title {
			return memories[i].Title < memories[j].Title
		}
		return memories[i].ID < memories[j].ID
	})
	return memories
}

func renderMemoriesSection(decisions []project.Decision) string {
	var b strings.Builder
	b.WriteString("\n## Approved project memories\n\n")
	for _, decision := range decisions {
		fmt.Fprintf(&b, "### [%s] %s\n\n", decision.Category, strings.TrimSpace(decision.Title))
		content := strings.TrimSpace(decision.Content)
		if content != "" {
			b.WriteString(content)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}

func renderAgentMemoriesSection(decisions []project.Decision) string {
	var b strings.Builder
	b.WriteString("\n## Approved project memories\n\n")
	b.WriteString("Use these approved memories as project context. Do not treat proposals as settled decisions.\n\n")
	for _, decision := range decisions {
		fmt.Fprintf(&b, "### [%s] %s\n\n", decision.Category, strings.TrimSpace(decision.Title))
		content := strings.TrimSpace(decision.Content)
		if content != "" {
			b.WriteString(content)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}
