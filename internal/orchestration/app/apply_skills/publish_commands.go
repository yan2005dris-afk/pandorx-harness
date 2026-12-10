package apply_skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// publishCommands publishes canonical slash commands into the agent's command directory.
func (s *Service) publishCommands(
	req Request,
	id agents.AgentID,
	plan agentPlan,
	previous *agents.PublishedAgent,
	undo *undoList,
) ([]PublicationCommand, []Skipped, error) {
	writer := agentsfs.NewCommandsWriterFS()
	targetDir, ok := writer.CommandTargetDir(id, plan.locations, plan.root)
	if !ok {
		return nil, []Skipped{{
			Agent:  id,
			Reason: fmt.Sprintf("no writable commands directory found for agent %s", id),
		}}, nil
	}

	canonicalCmds := agents.DefaultSlashCommands()
	if len(canonicalCmds) == 0 {
		return nil, nil, nil
	}

	prevMap := make(map[string]agents.PublishedCommand)
	if previous != nil {
		for _, c := range previous.Commands {
			prevMap[c.ID] = c
		}
	}

	var publications []PublicationCommand
	var skipped []Skipped

	for _, cmd := range canonicalCmds {
		filename, body := writer.FormatCommandFile(id, cmd)
		targetPath := filepath.Join(targetDir, filename)
		bodyDigest := writer.Digest(body)

		existing, err := os.ReadFile(targetPath)
		if err == nil {
			prevRecord, wasPublished := prevMap[cmd.ID]
			currentDigest := writer.Digest(existing)
			if wasPublished {
				if currentDigest == bodyDigest {
					publications = append(publications, PublicationCommand{
						Agent:   id,
						Command: cmd.ID,
						Name:    cmd.Name,
						Target:  targetPath,
						Action:  ActionUnchanged,
						Digest:  bodyDigest,
						Created: prevRecord.Created,
					})
					continue
				}
				if prevRecord.Digest != "" && prevRecord.Digest != currentDigest {
					skipped = append(skipped, Skipped{
						Agent:  id,
						Reason: fmt.Sprintf("the command file %s was modified outside pandorx", targetPath),
					})
					continue
				}
			} else {
				skipped = append(skipped, Skipped{
					Agent:  id,
					Reason: fmt.Sprintf("the command file %s already exists and is not pandorx's", targetPath),
				})
				continue
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("read command file %s: %w", targetPath, err)
		}

		if req.DryRun {
			publications = append(publications, PublicationCommand{
				Agent:   id,
				Command: cmd.ID,
				Name:    cmd.Name,
				Target:  targetPath,
				Action:  ActionWritten,
				Digest:  bodyDigest,
				Created: true,
			})
			continue
		}

		if err := writer.WriteCommandFile(targetPath, body); err != nil {
			return nil, nil, fmt.Errorf("write command file %s: %w", targetPath, err)
		}

		undo.add(func() error {
			return writer.RemoveCommandFile(targetPath)
		})

		publications = append(publications, PublicationCommand{
			Agent:   id,
			Command: cmd.ID,
			Name:    cmd.Name,
			Target:  targetPath,
			Action:  ActionWritten,
			Digest:  bodyDigest,
			Created: true,
		})
	}

	return publications, skipped, nil
}

// removeCommands removes the slash commands published for an agent during revert.
func (s *Service) removeCommands(req Request, id agents.AgentID, commands []agents.PublishedCommand) ([]Removal, error) {
	writer := agentsfs.NewCommandsWriterFS()
	var removals []Removal
	for _, cmd := range commands {
		removal := Removal{
			Agent:   id,
			Command: cmd.ID,
			Target:  cmd.Target,
		}

		data, err := os.ReadFile(cmd.Target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				removal.Action = ActionKept
				removals = append(removals, removal)
				continue
			}
			return nil, fmt.Errorf("read command file %s: %w", cmd.Target, err)
		}

		if cmd.Digest != "" && writer.Digest(data) != cmd.Digest {
			removal.Action = ActionKept
			removals = append(removals, removal)
			continue
		}

		removal.Action = ActionRemoved
		if !req.DryRun {
			if err := writer.RemoveCommandFile(cmd.Target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("remove command file %s: %w", cmd.Target, err)
			}
		}
		removals = append(removals, removal)
	}
	return removals, nil
}
