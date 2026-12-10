package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/spf13/cobra"
	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	gitadapter "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/git"
)

func newCapabilitySkillAddCmd() *cobra.Command {
	var sync bool
	cmd := &cobra.Command{
		Use: "add <source>", Short: "Import a skill from GitHub or a local SKILL.md", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			global, err := cmd.Flags().GetBool("global")
			if err != nil {
				return err
			}
			if sync && !global {
				return fmt.Errorf("--sync requires --global because setup publishes from the machine catalog")
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			skill, err := service.ImportSkill(cmd.Context(), args[0], home, gitadapter.SkillFetcherGit{})
			closeErr := sink.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(skill); err != nil {
				return err
			}
			if !sync {
				return nil
			}
			manifest := agentsfs.NewManifestStoreFS()
			targets, err := manifest.LoadTargets(cmd.Context())
			if err == nil && !slices.Contains(targets.Skills, skill.ID) {
				targets.Skills = append(targets.Skills, skill.ID)
				err = manifest.SaveTargets(cmd.Context(), targets)
			}
			if err == nil {
				err = runSync(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), false)
			}
			if err != nil {
				return fmt.Errorf("skill %q imported; sync failed: %w", skill.ID, err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&sync, "sync", false, "select and publish the imported skill for installed agents (requires --global)")
	return cmd
}
