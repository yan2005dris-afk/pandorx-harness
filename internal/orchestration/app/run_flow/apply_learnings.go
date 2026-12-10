package run_flow

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// MaxApplyLearningsSize caps the size of the persisted learnings. It is the
// same cap RememberKnowledge applies: the knowledge base is shared, and a
// runaway section must not bloat it.
const MaxApplyLearningsSize = knowledge.MaxContentSize

// LearningsSink is the interface required to persist extracted learnings into the knowledge base.
type LearningsSink interface {
	PutFinding(ctx context.Context, finding project.CommunityFinding) (bool, error)
}

// ExtractApplyLearnings extracts the text under the optional "## Aprendizajes" heading from apply.md.
// It returns the trimmed text and true if the section was found and non-empty.
func ExtractApplyLearnings(output string) (string, bool) {
	lines := strings.Split(output, "\n")
	var collecting bool
	var learningLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			header := strings.TrimPrefix(trimmed, "## ")
			header = strings.TrimSuffix(header, ":")
			header = strings.TrimSpace(header)
			if strings.EqualFold(header, "Aprendizajes") {
				collecting = true
				continue
			} else if collecting {
				// Reached another section heading
				break
			}
		}
		if collecting {
			learningLines = append(learningLines, line)
		}
	}

	content := strings.TrimSpace(strings.Join(learningLines, "\n"))
	if content == "" {
		return "", false
	}
	return content, true
}

// PersistApplyLearnings checks if apply.md output contains a "## Aprendizajes" section,
// and if so, persists it to the knowledge base as a CommunityFinding with provenance.
//
// It refuses to persist without a work item slug: the learnings of two flows
// without a work item would share one key, and the second would silently
// overwrite the first. It refuses content past the cap for the same reason
// RememberKnowledge does: the knowledge base is shared.
func PersistApplyLearnings(ctx context.Context, sink LearningsSink, taskSlug, output string) error {
	if sink == nil {
		return nil
	}
	learnings, ok := ExtractApplyLearnings(output)
	if !ok || strings.TrimSpace(learnings) == "" {
		return nil
	}

	slug := strings.TrimSpace(taskSlug)
	if slug == "" {
		return fmt.Errorf("persist apply learnings: the work item slug is required (learnings without a work item cannot be attributed)")
	}
	if len(learnings) > MaxApplyLearningsSize {
		return fmt.Errorf("persist apply learnings: the learnings exceed the maximum allowed size (%d bytes)", MaxApplyLearningsSize)
	}

	sourceURL := fmt.Sprintf("pdd/active/%s/apply.md", slug)

	finding := project.CommunityFinding{
		Query:     fmt.Sprintf("aprendizajes %s", slug),
		Title:     fmt.Sprintf("Aprendizajes de %s", slug),
		Problem:   fmt.Sprintf("Lecciones aprendidas en la tarea %s", slug),
		Solution:  learnings,
		SourceURL: sourceURL,
		Community: "implementer",
		Score:     100,
		CachedAt:  time.Now().UTC(),
	}

	_, err := sink.PutFinding(ctx, finding)
	if err != nil {
		return fmt.Errorf("persist apply learnings: %w", err)
	}
	return nil
}

// persistLearningsBestEffort persists the learnings of a step without ever
// failing the flow: learnings are a Plus, not a condition of the run.
//
// The failure is never silent. It becomes an event when the caller has an
// event sink, and a warning on stderr either way: a sink that died must not
// leave a report claiming that the learnings were stored.
func persistLearningsBestEffort(ctx context.Context, sink LearningsSink, slug, output string, events EventSink, lineageID, step, state string) {
	if sink == nil {
		return
	}
	err := PersistApplyLearnings(ctx, sink, slug, output)
	if err == nil {
		return
	}
	if events != nil {
		events.Emit(Event{
			LineageID: lineageID,
			Step:      step,
			State:     state,
			Warning:   err.Error(),
		})
	}
	fmt.Fprintf(os.Stderr, "warning: %v\n", err)
}
