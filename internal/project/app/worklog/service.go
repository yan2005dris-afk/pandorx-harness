// Package worklog records the work done in a project and tells a later
// session where it stopped.
//
// The log is append-only. An entry is never rewritten and never deleted, so
// the history of a project survives every session, and the newest entry is
// the first one found.
//
// The resume is the point of the log. A session that comes back reads the
// open work and continues from it, instead of re-reading the repository to
// find out what was already done.
package worklog

import (
	"context"
	"fmt"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Service records the work of a project.
type Service struct {
	repository Repository
}

// NewService wires the service to a repository.
func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

// Record appends an entry to the work log and moves the project state
// forward.
//
// The state points at the entry, so a later session knows where the log
// stands without scanning it, and it lists the work that is still open, so
// the resume does not have to search for it.
func (s *Service) Record(ctx context.Context, entry *project.WorkLogEntry) (*project.WorkLogEntry, error) {
	if s == nil || s.repository == nil {
		return nil, fmt.Errorf("worklog: repository is required")
	}
	if entry == nil {
		return nil, fmt.Errorf("worklog: entry is required")
	}
	stored, err := s.repository.AppendWorkEntry(ctx, entry)
	if err != nil {
		return nil, fmt.Errorf("worklog: append: %w", err)
	}
	if err := s.updateState(ctx, stored); err != nil {
		return nil, err
	}
	return stored, nil
}

// updateState moves the project state to the entry that was just recorded.
func (s *Service) updateState(ctx context.Context, entry *project.WorkLogEntry) error {
	state, err := s.repository.GetState(ctx)
	if err != nil {
		return fmt.Errorf("worklog: read state: %w", err)
	}
	if state == nil {
		state = &project.ProjectState{}
	}
	state.LastWorkSeq = entry.Seq
	if err := state.Validate(); err != nil {
		return fmt.Errorf("worklog: %w", err)
	}
	if err := s.repository.PutState(ctx, state); err != nil {
		return fmt.Errorf("worklog: store state: %w", err)
	}
	return nil
}

// Latest returns the most recent entries of the log, newest first.
func (s *Service) Latest(ctx context.Context, kind project.WorkKind, limit int) ([]project.WorkLogEntry, error) {
	if s == nil || s.repository == nil {
		return nil, fmt.Errorf("worklog: repository is required")
	}
	entries, err := s.repository.LatestWorkEntries(ctx, kind, limit)
	if err != nil {
		return nil, fmt.Errorf("worklog: read entries: %w", err)
	}
	return entries, nil
}

// Resume is what a session needs to continue where the last one stopped.
type Resume struct {
	// Open is the entry that is still open, when there is one.
	Open *project.WorkLogEntry `json:"open,omitempty"`

	// Recent holds the last entries of the log, newest first.
	Recent []project.WorkLogEntry `json:"recent"`

	// State is the project state.
	State *project.ProjectState `json:"state,omitempty"`
}

// Resume returns where the project stands.
func (s *Service) Resume(ctx context.Context, kind project.WorkKind, recent int) (*Resume, error) {
	if s == nil || s.repository == nil {
		return nil, fmt.Errorf("worklog: repository is required")
	}
	if recent <= 0 {
		recent = 5
	}
	open, err := s.repository.LatestOpenEntry(ctx, kind)
	if err != nil {
		return nil, fmt.Errorf("worklog: read open entry: %w", err)
	}
	entries, err := s.repository.LatestWorkEntries(ctx, kind, recent)
	if err != nil {
		return nil, fmt.Errorf("worklog: read entries: %w", err)
	}
	state, err := s.repository.GetState(ctx)
	if err != nil {
		return nil, fmt.Errorf("worklog: read state: %w", err)
	}
	return &Resume{Open: open, Recent: entries, State: state}, nil
}

// Context renders the resume for the agent.
//
// The open work comes first: it is the thing to continue. The recent
// entries follow, so the agent sees what happened around it.
func (r *Resume) Context() string {
	if r == nil {
		return ""
	}
	lines := []string{}
	if r.Open != nil {
		lines = append(lines,
			"# Where the work stands",
			"",
			"This work is still open. Continue it before starting something else.",
			"",
			fmt.Sprintf("- Work: %s", r.Open.Title),
		)
		if r.Open.Body != "" {
			lines = append(lines, "- Detail: "+r.Open.Body)
		}
		if len(r.Open.Files) > 0 {
			lines = append(lines, "- Files: "+strings.Join(r.Open.Files, ", "))
		}
		if len(r.Open.Tags) > 0 {
			lines = append(lines, "- Tags: "+strings.Join(r.Open.Tags, ", "))
		}
		lines = append(lines, "")
	}
	if len(r.Recent) > 0 {
		lines = append(lines, "## What was done recently", "")
		for _, entry := range r.Recent {
			line := fmt.Sprintf("- %s (%s)", entry.Title, entry.Status)
			if entry.Body != "" {
				line += ": " + entry.Body
			}
			lines = append(lines, line)
		}
		lines = append(lines, "")
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}
