package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	govsqlite "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/sqlite"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type learnedSkillInput struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Procedure   string `json:"procedure"`
	Rationale   string `json:"rationale"`
	Evidence    string `json:"evidence"`
	SourceURL   string `json:"source_url"`
	Replace     string `json:"replace_version,omitempty"`
	Draft       bool   `json:"draft,omitempty"`
}

func newSkillLearnCmd() *cobra.Command {
	var input, workspaceFlag string
	cmd := &cobra.Command{
		Use:   "learn",
		Short: "Record a reusable procedure and its evidence in the local project",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			global, _ := cmd.Flags().GetBool("global")
			if global || cmd.Flags().Changed("db") {
				return fmt.Errorf("skill learn uses the workspace catalog and memory; select it with --workspace")
			}
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			raw, err := readJSONInput(cmd, input)
			if err != nil {
				return err
			}
			var in learnedSkillInput
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.DisallowUnknownFields()
			if !json.Valid(raw) {
				return fmt.Errorf("skill learn requires one JSON document")
			}
			if err := decoder.Decode(&in); err != nil {
				return err
			}
			skill := governance.Skill{ID: in.ID, Version: in.Version, Description: in.Description, Source: in.SourceURL}
			if err := skill.Validate(); err != nil {
				return err
			}
			if strings.TrimSpace(in.Description) == "" || strings.TrimSpace(in.Rationale) == "" || strings.TrimSpace(in.SourceURL) == "" {
				return fmt.Errorf("description, rationale and source_url are required")
			}
			if !in.Draft && (strings.TrimSpace(in.Procedure) == "" || strings.TrimSpace(in.Evidence) == "") {
				return fmt.Errorf("procedure and observed evidence are required; use draft for an unverified candidate")
			}
			memory := knowledge.RememberProjectInput{
				Category: "convention", Title: "Skill " + skill.ID + " " + skill.Version,
				SourceURL: in.SourceURL, Content: in.Description + "\n\nMotivo: " + in.Rationale + "\n\nEvidencia: " + in.Evidence,
			}
			if in.Draft {
				memory.Category = "proposal"
				memory.Title = "Borrador de skill " + skill.ID + " " + skill.Version
				memory.Content += "\n\nProcedimiento propuesto:\n" + in.Procedure
				result, err := rememberProject(cmd, workspace, memory)
				if err != nil {
					return err
				}
				return writeJSON(cmd, result)
			}

			dbPath, err := storage.ProjectDBPath(workspace)
			if err != nil {
				return err
			}
			if err := cmd.Flags().Set("db", dbPath); err != nil {
				return err
			}
			sink, catalog, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()
			skills, err := catalog.ListSkills(cmd.Context())
			if err != nil {
				return err
			}
			body := fmt.Sprintf("---\nname: %q\ndescription: %q\n---\n\n%s\n", skill.ID, skill.Description, strings.TrimSpace(in.Procedure))
			skill.Path, err = filepath.Abs(filepath.Join(filepath.Dir(dbPath), "skills", skill.ID, governance.HashString(body), "SKILL.md"))
			if err != nil {
				return err
			}
			var existing *governance.Skill
			for i := range skills {
				entry := &skills[i]
				if entry.ID == skill.ID {
					existing = entry
				} else if strings.EqualFold(strings.TrimSpace(entry.Description), strings.TrimSpace(skill.Description)) {
					return fmt.Errorf("skill %q already covers this purpose; reuse it or update it with better evidence", entry.ID)
				}
			}
			if existing != nil && (existing.Version != skill.Version || existing.Path != skill.Path) {
				if in.Replace != existing.Version || in.Replace == skill.Version {
					return fmt.Errorf("skill %q already exists at version %s; use replace_version with that version and a new version", skill.ID, existing.Version)
				}
			}
			memory.Content += "\n\nSkill local: " + skill.Path
			if len(memory.Content) > knowledge.MaxContentSize {
				return fmt.Errorf("skill rationale and evidence exceed the project memory size limit (%d bytes)", knowledge.MaxContentSize)
			}
			if err := publishLearnedSkill(skill.Path, body); err != nil {
				return err
			}
			if existing == nil {
				err = catalog.RegisterSkill(cmd.Context(), skill)
			} else if existing.Version != skill.Version || existing.Path != skill.Path {
				err = govsqlite.NewCapabilityRepositorySQLite(sink.DB()).ReplaceSkillVersion(cmd.Context(), skill, existing.Version)
			}
			if err != nil {
				return err
			}
			entry, err := rememberProject(cmd, workspace, memory)
			if err != nil {
				return fmt.Errorf("skill %s indexed; retry the same input to finish recording its memory: %w", skill.ID, err)
			}
			return writeJSON(cmd, map[string]any{"skill": skill, "memory": entry})
		},
	}
	cmd.Flags().StringVar(&input, "from-json", "-", "learning record JSON file or - for stdin")
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	return cmd
}

func publishLearnedSkill(path, body string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".skill-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(body)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), path); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(current) != body {
			return fmt.Errorf("skill file %s already exists with different content", path)
		}
	}
	return nil
}
