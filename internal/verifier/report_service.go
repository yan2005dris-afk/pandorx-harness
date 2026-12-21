package verifier

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// WorkItemLinePrefix is the prefix of the line that names the work item
// inside a rendered artifact.
//
// The store reads it back to recover the name of the item from the tree on
// disk: the folder of an item carries its slug, and the slug does not
// carry the name back.
const WorkItemLinePrefix = "- **Ítem de trabajo:** "

// stampKey is the metadata key that says when the artifact was written.
const stampKey = "actualizado"

// DefaultTestRunner is the fallback test runner string when no profile
// verification commands are available. It reproduces the pre-profile
// behavior so existing projects do not regress.
const DefaultTestRunner = "go test ./... -count=1"

// ReportService writes the artifacts of a work item and keeps the board of the
// tree up to date.
type ReportService struct {
	store    ReportStore
	verifier Resolver
	profiles []orchestration.Profile
}

// NewReportService returns a Service that writes through the given store.
func NewReportService(store ReportStore) *ReportService {
	return &ReportService{store: store}
}

// WithVerifier sets the verification resolver used to derive test runner
// commands from active profiles. It returns the Service for chaining.
func (s *ReportService) WithVerifier(v Resolver) *ReportService {
	s.verifier = v
	return s
}

// WithProfiles sets the active profiles used to resolve verification commands.
// It returns the Service for chaining.
func (s *ReportService) WithProfiles(p []orchestration.Profile) *ReportService {
	s.profiles = p
	return s
}

// Render returns the Markdown of the artifact. It is pure: the same
// artifact always produces the same bytes.
//
// The document carries the title as its headline, the work item and the
// stage as the first lines, the provenance as a metadata list and the body
// verbatim under the "## Contenido" heading.
func Render(a orchestration.Artifact) string {
	var b strings.Builder
	b.WriteString("# " + a.Title + "\n\n")
	b.WriteString(WorkItemLinePrefix + a.WorkItem + "\n")
	b.WriteString("- **Etapa:** " + string(a.Stage) + "\n")
	if len(a.Meta) > 0 {
		b.WriteString("\n## Metadatos\n\n")
		for _, m := range a.Meta {
			b.WriteString("- " + m.Key + ": " + m.Value + "\n")
		}
	}
	b.WriteString("\n## Contenido\n\n")
	b.WriteString(a.Body)
	if !strings.HasSuffix(a.Body, "\n") {
		b.WriteString("\n")
	}
	return b.String()
}

// WorkItemOf returns the work item a rendered artifact declares, or the
// empty string when the document declares none.
func WorkItemOf(document string) string {
	for _, line := range strings.Split(document, "\n") {
		if strings.HasPrefix(line, WorkItemLinePrefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, WorkItemLinePrefix))
		}
	}
	return ""
}

// Save writes one artifact.
//
// The artifact is validated before anything is delegated: an invalid
// artifact never reaches the store, and the store keeps what it had.
func (s *ReportService) Save(ctx context.Context, a orchestration.Artifact) (string, error) {
	if s == nil || s.store == nil {
		return "", fmt.Errorf("report: store is required")
	}
	if err := a.Validate(); err != nil {
		return "", fmt.Errorf("report: %w", err)
	}
	if a.UpdatedAt.IsZero() {
		a.UpdatedAt = time.Now().UTC()
	}
	a.Meta = stamped(a.Meta, a.UpdatedAt)

	path, err := s.store.SaveArtifact(ctx, a)
	if err != nil {
		return "", fmt.Errorf("report: %w", err)
	}
	return path, nil
}

// Board returns the kanban index of the tree: one entry per work item,
// with the stages that exist on disk.
func (s *ReportService) Board(ctx context.Context) ([]orchestration.BoardEntry, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("report: store is required")
	}
	refs, err := s.store.ListArtifacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("report: %w", err)
	}
	return boardEntries(refs), nil
}

// SaveLineage writes the artifacts of a lineage: the orchestrator step is
// the plan, the last implementer or correction step is the apply, and the
// lens steps are the review. It returns the paths it wrote.
//
// The work item is the task of the lineage and the title of the plan is
// the name of the flow. A stage without a step produces no artifact: the
// board counts the stages that exist, not the stages that were expected.
func (s *ReportService) SaveLineage(ctx context.Context, lineage *orchestration.Lineage) ([]string, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("report: store is required")
	}
	if lineage == nil {
		return nil, fmt.Errorf("report: lineage is required")
	}

	workItem := lineage.Task
	var paths []string

	planStep := firstStep(lineage, orchestration.StepKindPlanner)
	if planStep == nil {
		planStep = firstStep(lineage, orchestration.StepKindOrchestrator)
	}
	if step := planStep; step != nil {
		path, err := s.Save(ctx, orchestration.Artifact{
			WorkItem: workItem,
			Stage:    orchestration.ArtifactStagePlan,
			Title:    lineage.FlowName,
			Body:     step.Output,
			Meta:     stepMeta(step),
		})
		if path != "" {
			paths = append(paths, path)
		}
		if err != nil {
			return paths, err
		}
		// H-9: materialize pdd/tasks/<slug>.md when the planner produced
		// a plan and the spec still does not exist. Non-destructive on
		// both levels; the adapter preserves human-authored files.
		// Failure is tolerated: the plan artifact is already saved.
		if slug := orchestration.Slug(workItem); slug != "" {
			testRunner := s.resolveTestRunner(ctx, lineage)
			if taskPath, taskErr := s.store.SaveTask(ctx, slug, renderTaskSpec(workItem, step.Output, testRunner)); taskErr == nil {
				if taskPath != "" {
					paths = append(paths, taskPath)
				}
			}
		}
	}

	if step := lastApplyStep(lineage); step != nil {
		path, err := s.Save(ctx, orchestration.Artifact{
			WorkItem: workItem,
			Stage:    orchestration.ArtifactStageApply,
			Title:    "Aplicación",
			Body:     step.Output,
			Meta:     stepMeta(step),
		})
		if path != "" {
			paths = append(paths, path)
		}
		if err != nil {
			return paths, err
		}
	}

	lenses := lensSteps(lineage)
	if len(lenses) > 0 {
		path, err := s.Save(ctx, orchestration.Artifact{
			WorkItem: workItem,
			Stage:    orchestration.ArtifactStageReview,
			Title:    "Revisión",
			Body:     joinLensOutputs(lenses),
			Meta:     lensMeta(lenses),
		})
		if path != "" {
			paths = append(paths, path)
		}
		if err != nil {
			return paths, err
		}
	}

	return paths, nil
}

// resolveTestRunner returns the test runner string derived from active
// profiles. If the verifier is not set or profiles cannot be resolved,
// it falls back to DefaultTestRunner.
func (s *ReportService) resolveTestRunner(ctx context.Context, lineage *orchestration.Lineage) string {
	if s.verifier == nil || len(s.profiles) == 0 {
		return DefaultTestRunner
	}
	steps, err := s.verifier.Resolve(ctx, s.profiles, nil, "")
	if err != nil || len(steps) == 0 {
		return DefaultTestRunner
	}
	commands := make([]string, 0, len(steps))
	for _, step := range steps {
		if step.Dir != "" {
			commands = append(commands, "(cd "+step.Dir+" && "+step.Command+")")
		} else {
			commands = append(commands, step.Command)
		}
	}
	return strings.Join(commands, " && ")
}

// renderTaskSpec synthesizes the initial content of the task specification
// pdd/tasks/<slug>.md from the task of the lineage and the planner output.
// It carries only what the planner gave: the title, the objective, the
// proposed branch and the initial context/plan.
// The testRunner parameter supplies the verification command string derived
// from the active profile; if empty, DefaultTestRunner is used.
func renderTaskSpec(task, planOutput, testRunner string) string {
	if strings.TrimSpace(testRunner) == "" {
		testRunner = DefaultTestRunner
	}
	slug := orchestration.Slug(task)
	var b strings.Builder
	b.WriteString("# Tarea — " + task + "\n\n")
	b.WriteString("Objective: " + task + "\n\n")
	b.WriteString("Branch: feat/" + slug + " | Delivery: ask-on-risk | Test runner: " + testRunner + "\n\n")
	if output := strings.TrimSpace(planOutput); output != "" {
		b.WriteString(output)
		if !strings.HasSuffix(output, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// stamped returns the metadata with the moment of the write in it. The
// stamp is the one thing the document says about itself that the caller
// did not write by hand.
func stamped(meta []orchestration.ArtifactMeta, at time.Time) []orchestration.ArtifactMeta {
	out := make([]orchestration.ArtifactMeta, 0, len(meta)+1)
	for _, m := range meta {
		if m.Key == stampKey {
			continue
		}
		out = append(out, m)
	}
	return append(out, orchestration.ArtifactMeta{
		Key:   stampKey,
		Value: at.UTC().Format(time.RFC3339),
	})
}

// stepMeta is the provenance of one step.
func stepMeta(step *orchestration.StepRecord) []orchestration.ArtifactMeta {
	return []orchestration.ArtifactMeta{
		{Key: "provider", Value: step.Provider},
		{Key: "model", Value: step.Model},
		{Key: "tokens_in", Value: strconv.Itoa(step.TokensIn)},
		{Key: "tokens_out", Value: strconv.Itoa(step.TokensOut)},
		{Key: "cost_usd", Value: strconv.FormatFloat(step.CostUSD, 'f', 6, 64)},
		{Key: "duration_ms", Value: strconv.FormatInt(step.DurationMs, 10)},
		{Key: "step_id", Value: step.StepID},
	}
}

// lensMeta is the provenance of every lens of a review, one block per lens.
func lensMeta(steps []*orchestration.StepRecord) []orchestration.ArtifactMeta {
	var out []orchestration.ArtifactMeta
	for _, s := range steps {
		out = append(out, orchestration.ArtifactMeta{Key: "lens", Value: string(s.Lens)})
		out = append(out, stepMeta(s)...)
	}
	return out
}

// joinLensOutputs is the body of a review: the output of every lens,
// under the name of the lens that produced it.
func joinLensOutputs(steps []*orchestration.StepRecord) string {
	var b strings.Builder
	for i, s := range steps {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("### " + string(s.Lens) + "\n\n")
		b.WriteString(s.Output)
		if !strings.HasSuffix(s.Output, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// firstStep returns the first step of the given kind, or nil.
func firstStep(lineage *orchestration.Lineage, kind orchestration.StepKind) *orchestration.StepRecord {
	for _, s := range lineage.StepsList() {
		if s.Kind == kind {
			return s
		}
	}
	return nil
}

// lastApplyStep returns the step that holds the work: the last implementer
// or correction of the lineage. A correction is the work after the
// correction, so it wins over the implementer that came before it.
func lastApplyStep(lineage *orchestration.Lineage) *orchestration.StepRecord {
	var found *orchestration.StepRecord
	for _, s := range lineage.StepsList() {
		switch s.Kind {
		case orchestration.StepKindImplementer, orchestration.StepKindCorrection:
			found = s
		}
	}
	return found
}

// lensSteps returns the lens steps of the lineage, in order.
func lensSteps(lineage *orchestration.Lineage) []*orchestration.StepRecord {
	var out []*orchestration.StepRecord
	for _, s := range lineage.StepsList() {
		if s.Kind == orchestration.StepKindLens {
			out = append(out, s)
		}
	}
	return out
}

// boardEntries folds the artifacts of the tree into one entry per work
// item, sorted by work item.
func boardEntries(refs []orchestration.ArtifactRef) []orchestration.BoardEntry {
	bySlug := map[string]*orchestration.BoardEntry{}
	var slugs []string
	for _, ref := range refs {
		entry, ok := bySlug[ref.Slug]
		if !ok {
			entry = &orchestration.BoardEntry{WorkItem: ref.WorkItem, Slug: ref.Slug}
			bySlug[ref.Slug] = entry
			slugs = append(slugs, ref.Slug)
		}
		if ref.WorkItem != "" {
			entry.WorkItem = ref.WorkItem
		}
		entry.Stages = append(entry.Stages, ref.Stage)
		if ref.UpdatedAt.After(entry.UpdatedAt) {
			entry.UpdatedAt = ref.UpdatedAt
		}
	}

	out := make([]orchestration.BoardEntry, 0, len(slugs))
	for _, slug := range slugs {
		entry := bySlug[slug]
		entry.Stages = orderedStages(entry.Stages)
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkItem != out[j].WorkItem {
			return out[i].WorkItem < out[j].WorkItem
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

// orderedStages returns the stages without repetition, in the order of the
// flow: the plan comes before the work and the work before the review.
func orderedStages(stages []orchestration.ArtifactStage) []orchestration.ArtifactStage {
	seen := map[orchestration.ArtifactStage]bool{}
	out := make([]orchestration.ArtifactStage, 0, len(stages))
	for _, s := range stages {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	rank := map[orchestration.ArtifactStage]int{
		orchestration.ArtifactStagePlan:   0,
		orchestration.ArtifactStageApply:  1,
		orchestration.ArtifactStageReview: 2,
	}
	sort.SliceStable(out, func(i, j int) bool {
		return rank[out[i]] < rank[out[j]]
	})
	return out
}
