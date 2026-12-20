package runner

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/project"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// DefaultProfile is applied when nothing is detected and nothing is
// overridden. It reproduces the behavior pandorx had before profiles
// existed, so existing projects do not regress.
const DefaultProfile = "backend-go"

// ProfilesRequest describes what is known about a workspace. Override carries the
// explicit `profile:` names from a flow or project config; Signals and
// Dependencies come from internal/memory.
type ProfilesRequest struct {
	Override     []string
	Signals      []string
	Dependencies []string
}

// ProfilesService selects profiles.
type ProfilesService struct{ catalog Catalog }

// NewProfilesService builds a Service over a Catalog.
func NewProfilesService(c Catalog) *ProfilesService { return &ProfilesService{catalog: c} }

// Select returns the profiles that apply. An explicit override wins and keeps
// its order; otherwise every profile whose detect rules match is returned
// (several for a monorepo), in catalog order; with no match the default
// profile is returned.
func (s *ProfilesService) Select(ctx context.Context, req ProfilesRequest) ([]orchestration.Profile, error) {
	all, err := s.catalog.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("profiles: list: %w", err)
	}
	byName := make(map[string]orchestration.Profile, len(all))
	for _, p := range all {
		byName[p.Name] = p
	}
	if len(req.Override) > 0 {
		out := make([]orchestration.Profile, 0, len(req.Override))
		for _, n := range req.Override {
			p, ok := byName[n]
			if !ok {
				return nil, fmt.Errorf("profiles: unknown profile %q", n)
			}
			out = append(out, p)
		}
		return out, nil
	}
	var out []orchestration.Profile
	for _, p := range all {
		if p.Matches(req.Signals, req.Dependencies) {
			out = append(out, p)
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	p, ok := byName[DefaultProfile]
	if !ok {
		return nil, fmt.Errorf("profiles: default profile %q is not in the catalog", DefaultProfile)
	}
	return []orchestration.Profile{p}, nil
}

// FromInspection builds a Request from the result of a workspace inspection
// (internal/memory), so init can propose a profile from the same
// signals it already reads. A nil inspection yields only the override.
func FromInspection(in *project.Inspection, override []string) ProfilesRequest {
	req := ProfilesRequest{Override: override}
	if in == nil {
		return req
	}
	for _, s := range in.Signals {
		req.Signals = append(req.Signals, s.Name)
	}
	req.Dependencies = append(req.Dependencies, in.Dependencies...)
	return req
}
