package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	inspectfs "github.com/yan2005dris-afk/pandorx/internal/project/adapters/fs"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// listOutput is the JSON output of `pandorx init stage list`.
type listOutput struct {
	Stages         []stageCatalogItem `json:"stages"`
	TotalStages    int                `json:"total_stages"`
	ResolvedStages int                `json:"resolved_stages"`
	StateError     string             `json:"state_error,omitempty"`
}

type stageCatalogItem struct {
	Stage    string         `json:"stage"`
	Title    string         `json:"title"`
	Text     string         `json:"text"`
	Options  []optionOutput `json:"options"`
	Resolved bool           `json:"resolved"`
}

// newInitStageListCmd creates the `init stage list` sub-command.
func newInitStageListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [path]",
		Short: "List all eight architecture onboarding stages with options and resolved state",
		Long:  "List all eight architecture onboarding stages with their questions, options, letters and resolved status as JSON.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			return runList(cmd.Context(), dir, cmd.OutOrStdout())
		},
	}
	return cmd
}

// runList implements the `list` sub-command: it reads the domain stage questions
// from project.StageQuestions(), inspects the project database to determine which
// stages have decisions, and outputs the full catalog as JSON.
func runList(ctx context.Context, dir string, out io.Writer) error {
	questions := project.StageQuestions()
	resolvedSet := make(map[project.Stage]bool)
	var stateErr string

	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		stateErr = err.Error()
	} else {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			stateErr = err.Error()
		} else {
			db, err := sqlite.Open(dbPath)
			if err != nil {
				stateErr = err.Error()
			} else {
				defer db.Close()
				repo := projectsqlite.NewProjectRepositorySQLite(db)
				decisions, err := repo.ListDecisions(ctx)
				if err != nil {
					stateErr = err.Error()
				} else {
					for _, d := range decisions {
						resolvedSet[d.Stage] = true
					}
				}
			}
		}
	}

	stages := make([]stageCatalogItem, 0, len(questions))
	resolvedCount := 0
	for _, q := range questions {
		stage := project.Stage(q.ID)
		resolved := resolvedSet[stage]
		if resolved {
			resolvedCount++
		}

		opts := make([]optionOutput, 0, len(q.Options))
		for _, o := range q.Options {
			opts = append(opts, optionOutput{
				Letter: o.Letter,
				Label:  o.Label,
				Detail: o.Detail,
			})
		}

		stages = append(stages, stageCatalogItem{
			Stage:    q.ID,
			Title:    q.Title,
			Text:     q.Text,
			Options:  opts,
			Resolved: resolved,
		})
	}

	result := listOutput{
		Stages:         stages,
		TotalStages:    len(questions),
		ResolvedStages: resolvedCount,
		StateError:     stateErr,
	}

	return emitJSON(out, result)
}

// nextOutput is the JSON output of `pandorx init stage next`.
type nextOutput struct {
	Completed      bool            `json:"completed"`
	TotalStages    int             `json:"total_stages"`
	ResolvedStages int             `json:"resolved_stages"`
	Stage          string          `json:"stage"`
	Question       *questionOutput `json:"question,omitempty"`
	Proposal       *proposalOutput `json:"proposal,omitempty"`
}

type questionOutput struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Options     []optionOutput `json:"options"`
}

type optionOutput struct {
	Letter    string           `json:"letter"`
	Label     string           `json:"label"`
	Detail    string           `json:"detail,omitempty"`
	FollowUps []followUpOutput `json:"follow_ups,omitempty"`
}

type followUpOutput struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type proposalOutput struct {
	Stage         string   `json:"stage"`
	Option        string   `json:"option"`
	Label         string   `json:"label"`
	Evidence      []string `json:"evidence"`
	Justification string   `json:"justification,omitempty"`
	Guardrails    []string `json:"guardrails,omitempty"`
}

// newInitStageCmd adds the `init stage` group to the init command.
func newInitStageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stage",
		Short: "Inspect and resolve project architecture stages (agentic)",
		Long:  "Inspect and resolve the architecture onboarding stages one by one, suitable for AI agent-driven flows.",
	}
	cmd.AddCommand(newInitStageListCmd())
	cmd.AddCommand(newInitStageNextCmd())
	cmd.AddCommand(newInitStageAnswerCmd())
	return cmd
}

// newInitStageNextCmd creates the `init stage next` sub-command.
func newInitStageNextCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "next [path]",
		Short: "Show the next unresolved stage",
		Long:  "Show the next unresolved architecture onboarding stage as JSON.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			return runNext(cmd.Context(), dir, cmd.OutOrStdout())
		},
	}
	return cmd
}

// runNext implements the `next` sub-command: it lists persisted decisions,
// runs the inspector to get proposals, and returns the first unresolved
// stage with its question and optional proposal as JSON.
func runNext(ctx context.Context, dir string, out io.Writer) error {
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		return fmt.Errorf("resolve project db path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return fmt.Errorf("create project db dir: %w", err)
	}
	db, err := sqlite.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer db.Close()

	repo := projectsqlite.NewProjectRepositorySQLite(db)

	decisions, err := repo.ListDecisions(ctx)
	if err != nil {
		return fmt.Errorf("list decisions: %w", err)
	}

	inspector := inspect.NewService(inspectfs.NewWorkspaceInspectorFS())
	proposals, err := inspector.Propose(ctx, dir)
	if err != nil {
		return fmt.Errorf("inspect proposals: %w", err)
	}
	proposalByStage := make(map[project.Stage]project.StageProposal, len(proposals))
	for _, p := range proposals {
		proposalByStage[p.Stage] = p
	}

	unresolved := project.UnresolvedStages(decisions)
	result := nextOutput{
		Completed:      len(unresolved) == 0,
		TotalStages:    len(project.Stages),
		ResolvedStages: len(decisions),
	}

	if len(unresolved) == 0 {
		return emitJSON(out, result)
	}

	stage := unresolved[0]
	result.Stage = string(stage)

	question, ok := project.QuestionFor(stage)
	if !ok {
		return fmt.Errorf("no question for stage %q", stage)
	}
	qOut := questionOutput{
		Title:       question.Title,
		Description: question.Text,
	}
	for _, opt := range question.Options {
		oOut := optionOutput{
			Letter: opt.Letter,
			Label:  opt.Label,
			Detail: opt.Detail,
		}
		for _, fu := range opt.FollowUps {
			oOut.FollowUps = append(oOut.FollowUps, followUpOutput{
				ID:    fu.ID,
				Title: fu.Title,
				Text:  fu.Text,
			})
		}
		qOut.Options = append(qOut.Options, oOut)
	}
	result.Question = &qOut

	if proposal, ok := proposalByStage[stage]; ok {
		result.Proposal = &proposalOutput{
			Stage:         string(proposal.Stage),
			Option:        proposal.Option,
			Label:         proposal.Label,
			Evidence:      proposal.Evidence,
			Justification: proposal.Justification,
			Guardrails:    proposal.Guardrails,
		}
	}

	return emitJSON(out, result)
}

// emitJSON encodes v as indented JSON to out.
func emitJSON(out io.Writer, v interface{}) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// answerOutput is the JSON output of `pandorx init stage answer`.
type answerOutput struct {
	Status          string   `json:"status"`
	Stage           string   `json:"stage"`
	RemainingStages int      `json:"remaining_stages"`
	Completed       bool     `json:"completed"`
	Artifacts       []string `json:"artifacts,omitempty"`
}

// newInitStageAnswerCmd creates the `init stage answer` sub-command.
func newInitStageAnswerCmd() *cobra.Command {
	var stage, option, text, justification string
	var guardrails []string
	cmd := &cobra.Command{
		Use:   "answer [path]",
		Short: "Answer a stage with an option letter",
		Long:  "Record a decision for an architecture onboarding stage as JSON.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			return runAnswer(cmd.Context(), dir, stage, option, text, justification, guardrails, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&stage, "stage", "", "stage identifier (e.g. system_nature)")
	cmd.Flags().StringVar(&option, "option", "", "option letter (e.g. A)")
	cmd.Flags().StringVar(&text, "text", "", "free text answer")
	cmd.Flags().StringVar(&justification, "justification", "", "business justification")
	cmd.Flags().StringArrayVar(&guardrails, "guardrail", nil, "guardrail constraint (repeatable)")
	cmd.MarkFlagRequired("stage")
	cmd.MarkFlagRequired("option")
	return cmd
}

// runAnswer implements the `answer` sub-command: it validates the stage and
// option against StageQuestions(), determines provenance (confirmed if the
// option matches the inspector's proposal, otherwise user), persists the
// Decision in the project database, and returns JSON with the remaining
// stage count.
func runAnswer(ctx context.Context, dir, stage, option, text, justification string, guardrails []string, out io.Writer) error {
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		return fmt.Errorf("resolve project db path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return fmt.Errorf("create project db dir: %w", err)
	}
	db, err := sqlite.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer db.Close()

	repo := projectsqlite.NewProjectRepositorySQLite(db)

	stageVal := project.Stage(stage)
	question, ok := project.QuestionFor(stageVal)
	if !ok {
		return fmt.Errorf("unknown stage %q", stage)
	}
	opt, ok := question.Find(option)
	if !ok {
		return fmt.Errorf("unknown option %q for stage %q", option, stage)
	}

	inspector := inspect.NewService(inspectfs.NewWorkspaceInspectorFS())
	proposals, err := inspector.Propose(ctx, dir)
	if err != nil {
		return fmt.Errorf("inspect proposals: %w", err)
	}
	proposalByStage := make(map[project.Stage]project.StageProposal, len(proposals))
	for _, p := range proposals {
		proposalByStage[p.Stage] = p
	}

	source := project.ProvenanceUser
	justificationFinal := justification
	guardrailsFinal := guardrails
	var evidence []string
	if proposal, ok := proposalByStage[stageVal]; ok {
		if proposal.Option == option {
			source = project.ProvenanceConfirmed
			evidence = proposal.Evidence
		}
		if justificationFinal == "" {
			justificationFinal = proposal.Justification
		}
		if len(guardrailsFinal) == 0 {
			guardrailsFinal = proposal.Guardrails
		}
	}

	key, err := project.StageKey(stageVal)
	if err != nil {
		return fmt.Errorf("stage key: %w", err)
	}
	answer := jobs.Answer{
		Option: option,
		Other:  text,
	}
	content := renderDecisionContent(question, opt, answer, source, evidence)

	decision := &project.Decision{
		ID:            key,
		Category:      project.CategoryDecision,
		Stage:         stageVal,
		Option:        option,
		Title:         opt.Label,
		Content:       content,
		Source:        source,
		Evidence:      evidence,
		Justification: justificationFinal,
		Guardrails:    guardrailsFinal,
	}
	if err := decision.Validate(); err != nil {
		return fmt.Errorf("validate decision: %w", err)
	}

	if err := repo.PutDecision(ctx, decision); err != nil {
		return fmt.Errorf("persist decision: %w", err)
	}
	if _, err := regenerateProjectMemoryViews(ctx, dir, db); err != nil {
		return fmt.Errorf("refresh project memory views: %w", err)
	}

	allDecisions, err := repo.ListDecisions(ctx)
	if err != nil {
		return fmt.Errorf("list decisions: %w", err)
	}
	remaining := len(project.UnresolvedStages(allDecisions))
	completed := remaining == 0

	// Cerrar el DB antes de compilar KDD (que lo reabre)
	if err := db.Close(); err != nil {
		return fmt.Errorf("close db: %w", err)
	}

	var artifacts []string
	if completed {
		arts, err := finalizeAnswer(dir)
		if err != nil {
			return fmt.Errorf("finalize: %w", err)
		}
		artifacts = arts
	}

	return emitJSON(out, answerOutput{
		Status:          "recorded",
		Stage:           string(stage),
		RemainingStages: remaining,
		Completed:       completed,
		Artifacts:       artifacts,
	})
}

// finalizeAnswer writes mirror memories and the agent context block, and
// compiles KDD artifacts when the wizard completes.
func finalizeAnswer(dir string) ([]string, error) {
	var artifacts []string

	memoriesPath := filepath.Join(dir, ".pandorx", "MEMORIES.md")
	if _, err := os.Stat(memoriesPath); err == nil {
		artifacts = append(artifacts, memoriesPath)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
		artifacts = append(artifacts, filepath.Join(dir, "AGENTS.md"))
	}

	// KDD artifacts (ADRs + project-context.md).
	kddArtifacts, err := compileKddArtifacts(dir)
	if err != nil {
		return nil, fmt.Errorf("compile kdd artifacts: %w", err)
	}
	artifacts = append(artifacts, kddArtifacts...)

	return artifacts, nil
}

// renderDecisionContent renders the markdown body of a decision.
func renderDecisionContent(question project.Question, option project.Option, answer jobs.Answer, source project.Provenance, evidence []string) string {
	lines := []string{
		fmt.Sprintf("## %s", question.Title),
		"",
		fmt.Sprintf("- Question: %s", question.Text),
		fmt.Sprintf("- Answer: %s — %s", option.Letter, option.Label),
	}
	if answer.Other != "" {
		lines = append(lines, fmt.Sprintf("- Detail: %s", answer.Other))
	}
	lines = append(lines, fmt.Sprintf("- Source: %s", source))
	if len(evidence) > 0 {
		lines = append(lines, "- Evidence:")
		for _, item := range evidence {
			lines = append(lines, "  - "+item)
		}
	}
	return strings.Join(lines, "\n")
}
