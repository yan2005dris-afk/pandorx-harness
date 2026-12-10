package orchestrator

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/profile"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
)

// ProjectContext renders the context of the project for the agent.
//
// It is the project context's implementation of the orchestrator's project
// context port: the agent receives the architectural decisions of the
// project and where its work stands, so it knows the invariants of the
// project it works on and where it stopped, instead of rediscovering both
// by asking.
type ProjectContext struct {
	profile *profile.Service
	worklog *worklog.Service
}

// NewProjectContext wires the provider to the readers it needs.
//
// The constructor takes the ports, not the adapter that satisfies them:
// the memory of the project is a bbolt store today, but what this type
// needs is the ability to read the profile and the work log. Whoever
// wires it decides where the memory lives.
func NewProjectContext(reader profile.ProfileReader, repository worklog.Repository) *ProjectContext {
	return &ProjectContext{
		profile: profile.NewService(reader),
		worklog: worklog.NewService(repository),
	}
}

// ProjectContext returns the context of the project, rendered for the agent.
//
// A project that has decided nothing and worked on nothing yields an empty
// context rather than an error: there is nothing to say about it yet.
func (p *ProjectContext) ProjectContext(ctx context.Context) (string, error) {
	if p == nil || p.profile == nil {
		return "", nil
	}
	decisions, err := p.profile.AgentContext(ctx)
	if err != nil {
		return "", err
	}
	resume, err := p.worklog.Resume(ctx, "", 5)
	if err != nil {
		return "", err
	}
	work := resume.Context()

	switch {
	case decisions == "" && work == "":
		return "", nil
	case work == "":
		return decisions, nil
	case decisions == "":
		return work, nil
	default:
		return decisions + "\n\n" + work, nil
	}
}
