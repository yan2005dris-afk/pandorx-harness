// This file owns `pandorx capability skill harvest|assign|unassign`: the CLI
// surface to centralize loose skills and to assign skills to single agents.
package main

import (
	"context"
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agentshost "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// skillHarvester centralizes loose skills. Tests swap it for a stub.
type skillHarvester interface {
	Harvest(ctx context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error)
}

// skillTargetsStore reads and records the choice of the person.
type skillTargetsStore interface {
	LoadTargets(ctx context.Context) (agents.ManifestTargets, error)
	SaveTargets(ctx context.Context, targets agents.ManifestTargets) error
}

// Builders of the real collaborators; tests replace them.
var (
	buildSkillHarvester = func() (skillHarvester, error) { return globalSkillHarvester{}, nil }
	buildSkillTargets   = func() (skillTargetsStore, error) { return agentsfs.NewManifestStoreFS(), nil }
	listCatalogSkillIDs = func(ctx context.Context) ([]string, error) {
		skills, err := orchsqlite.NewGlobalCatalogReader("").ListSkills(ctx)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(skills))
		for _, s := range skills {
			ids = append(ids, s.ID)
		}
		return ids, nil
	}
)

// globalSkillHarvester harvests against the machine catalog and home.
type globalSkillHarvester struct{}

func (globalSkillHarvester) Harvest(ctx context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	sink, err := orchsqlite.OpenGlobalCatalog("")
	if err != nil {
		return nil, err
	}
	defer sink.Close()
	service := apply_skills.NewService(
		agentsfs.NewManifestStoreFS(),
		orchsqlite.NewGlobalCatalogReader(""),
		agentshost.NewEnvironmentHost(),
		agents.Registry(),
	)
	return service.Harvest(ctx, sink, req)
}

// newSkillHarvestCmd returns `capability skill harvest [--dry-run]`.
func newSkillHarvestCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "harvest",
		Short: "Centralize loose skills into ~/.agents/skills and the global catalog",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			harvester, err := buildSkillHarvester()
			if err != nil {
				return err
			}
			report, err := harvester.Harvest(cmd.Context(), apply_skills.HarvestRequest{DryRun: dryRun})
			if err != nil {
				return err
			}
			if report == nil {
				report = &apply_skills.HarvestReport{DryRun: dryRun}
			}
			return writeJSON(cmd, report)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would happen without writing anything")
	return cmd
}

// newSkillAssignCmd returns `capability skill assign` or `unassign`.
func newSkillAssignCmd(assign bool) *cobra.Command {
	use, short := "unassign <skill-id>", "Remove a skill from one agent and sync"
	if assign {
		use, short = "assign <skill-id>", "Assign a skill to one agent and sync"
	}
	var agentID string
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillAssign(cmd, args[0], agents.AgentID(agentID), assign)
		},
	}
	cmd.Flags().StringVar(&agentID, "agent", "", "agent id (required)")
	_ = cmd.MarkFlagRequired("agent")
	return cmd
}

func runSkillAssign(cmd *cobra.Command, skillID string, agent agents.AgentID, assign bool) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if !knownAgent(agent) {
		return fmt.Errorf("unknown agent %q", agent)
	}
	if assign {
		ids, err := listCatalogSkillIDs(ctx)
		if err != nil {
			return fmt.Errorf("list the catalog skills: %w", err)
		}
		found := false
		for _, id := range ids {
			if id == skillID {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("skill %q is not in the global catalog; run `pandorx capability skill harvest` first", skillID)
		}
	}
	store, err := buildSkillTargets()
	if err != nil {
		return err
	}
	targets, err := store.LoadTargets(ctx)
	if err != nil {
		return fmt.Errorf("read the manifest: %w", err)
	}
	targets = applySkillAssignment(targets, skillID, agent, assign)
	if err := store.SaveTargets(ctx, targets); err != nil {
		return fmt.Errorf("save the manifest: %w", err)
	}
	service, err := buildSyncService()
	if err != nil {
		return err
	}
	report, err := service.Sync(ctx, apply_skills.Request{})
	if err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	return writeSyncReport(cmd.OutOrStdout(), report)
}

func knownAgent(id agents.AgentID) bool {
	for _, d := range agents.Registry() {
		if d.ID == id {
			return true
		}
	}
	return false
}

// applySkillAssignment returns targets with the skill assigned to, or removed
// from, one agent. The agent is added to Targets.Agents on assignment. An
// agent with no explicit list starts from the shared Targets.Skills so the
// first assignment does not silently drop what it already had.
func applySkillAssignment(t agents.ManifestTargets, skillID string, agent agents.AgentID, assign bool) agents.ManifestTargets {
	next := t
	next.AgentSkills = make(map[agents.AgentID][]string, len(t.AgentSkills)+1)
	for id, list := range t.AgentSkills {
		next.AgentSkills[id] = append([]string(nil), list...)
	}
	current, explicit := next.AgentSkills[agent]
	if !explicit {
		current = append([]string(nil), t.Skills...)
	}
	set := map[string]bool{}
	for _, s := range current {
		set[s] = true
	}
	set[skillID] = assign
	list := make([]string, 0, len(set))
	for s, on := range set {
		if on {
			list = append(list, s)
		}
	}
	sort.Strings(list)
	next.AgentSkills[agent] = list
	if assign {
		present := false
		for _, a := range t.Agents {
			if a == agent {
				present = true
			}
		}
		if !present {
			next.Agents = append(append([]agents.AgentID(nil), t.Agents...), agent)
		}
	}
	return next
}
