package manage_capabilities

import (
	"context"
	"fmt"
	"sort"
	"sync"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// Service provides the small application facade used by TUI and desktop adapters.
type Service struct{ repository Repository }

func NewService(repository Repository) (*Service, error) {
	if repository == nil {
		return nil, fmt.Errorf("manage_capabilities: repository is required")
	}
	return &Service{repository: repository}, nil
}

func (s *Service) RegisterSkill(ctx context.Context, skill governance.Skill) error {
	if err := skill.Validate(); err != nil {
		return fmt.Errorf("register skill: %w", err)
	}
	return s.repository.RegisterSkill(ctx, skill)
}
func (s *Service) RegisterMCPServer(ctx context.Context, server governance.MCPServer) error {
	if err := server.Validate(); err != nil {
		return fmt.Errorf("register MCP server: %w", err)
	}
	return s.repository.RegisterMCPServer(ctx, server)
}
func (s *Service) RegisterAgentProfile(ctx context.Context, profile governance.AgentProfile) error {
	if err := profile.Validate(); err != nil {
		return fmt.Errorf("register agent profile: %w", err)
	}
	return s.repository.RegisterAgentProfile(ctx, profile)
}
func (s *Service) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	return s.repository.ListSkills(ctx)
}
func (s *Service) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	return s.repository.ListMCPServers(ctx)
}
func (s *Service) ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error) {
	return s.repository.ListAgentProfiles(ctx)
}
func (s *Service) GetSkill(ctx context.Context, id string) (governance.Skill, error) {
	return s.repository.GetSkill(ctx, id)
}
func (s *Service) GetMCPServer(ctx context.Context, id string) (governance.MCPServer, error) {
	return s.repository.GetMCPServer(ctx, id)
}
func (s *Service) GetAgentProfile(ctx context.Context, id string) (governance.AgentProfile, error) {
	return s.repository.GetAgentProfile(ctx, id)
}
func (s *Service) UpdateSkill(ctx context.Context, skill governance.Skill) error {
	if err := skill.Validate(); err != nil {
		return fmt.Errorf("update skill: %w", err)
	}
	return s.repository.UpdateSkill(ctx, skill)
}
func (s *Service) UpdateMCPServer(ctx context.Context, server governance.MCPServer) error {
	if err := server.Validate(); err != nil {
		return fmt.Errorf("update MCP server: %w", err)
	}
	return s.repository.UpdateMCPServer(ctx, server)
}
func (s *Service) UpdateAgentProfile(ctx context.Context, profile governance.AgentProfile) error {
	if err := profile.Validate(); err != nil {
		return fmt.Errorf("update agent profile: %w", err)
	}
	return s.repository.UpdateAgentProfile(ctx, profile)
}
func (s *Service) DeleteSkill(ctx context.Context, id string) error {
	return s.repository.DeleteSkill(ctx, id)
}
func (s *Service) DeleteMCPServer(ctx context.Context, id string) error {
	return s.repository.DeleteMCPServer(ctx, id)
}
func (s *Service) DeleteAgentProfile(ctx context.Context, id string) error {
	return s.repository.DeleteAgentProfile(ctx, id)
}

// ResolveProfile loads a profile and all referenced capabilities for provenance.
func (s *Service) ResolveProfile(ctx context.Context, id string) (governance.ResolvedCapabilities, error) {
	return resolveProfile(ctx, s.repository, id)
}

// resolveProfile loads a profile and every capability it references, from
// whatever catalog the reader exposes.
func resolveProfile(ctx context.Context, catalog CatalogReader, id string) (governance.ResolvedCapabilities, error) {
	p, err := catalog.GetAgentProfile(ctx, id)
	if err != nil {
		return governance.ResolvedCapabilities{}, fmt.Errorf("resolve profile: %w", err)
	}
	skills, err := catalog.ListSkills(ctx)
	if err != nil {
		return governance.ResolvedCapabilities{}, fmt.Errorf("resolve profile skills: %w", err)
	}
	servers, err := catalog.ListMCPServers(ctx)
	if err != nil {
		return governance.ResolvedCapabilities{}, fmt.Errorf("resolve profile MCP servers: %w", err)
	}
	r, err := p.Resolve(skills, servers)
	if err != nil {
		return governance.ResolvedCapabilities{}, fmt.Errorf("resolve profile: %w", err)
	}
	return r, nil
}

// MemoryRepository is a concurrency-safe catalog useful for local use and tests.
type MemoryRepository struct {
	mu       sync.RWMutex
	skills   map[string]governance.Skill
	servers  map[string]governance.MCPServer
	profiles map[string]governance.AgentProfile
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{skills: map[string]governance.Skill{}, servers: map[string]governance.MCPServer{}, profiles: map[string]governance.AgentProfile{}}
}
func (r *MemoryRepository) RegisterSkill(_ context.Context, v governance.Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.skills[v.ID]; ok {
		return fmt.Errorf("skill %q already exists", v.ID)
	}
	r.skills[v.ID] = v
	return nil
}
func (r *MemoryRepository) RegisterMCPServer(_ context.Context, v governance.MCPServer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[v.ID]; ok {
		return fmt.Errorf("MCP server %q already exists", v.ID)
	}
	r.servers[v.ID] = v
	return nil
}
func (r *MemoryRepository) RegisterAgentProfile(_ context.Context, v governance.AgentProfile) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.profiles[v.ID]; ok {
		return fmt.Errorf("agent profile %q already exists", v.ID)
	}
	if err := r.checkProfileReferences(v); err != nil {
		return err
	}
	r.profiles[v.ID] = v
	return nil
}

func (r *MemoryRepository) UpdateSkill(_ context.Context, v governance.Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.skills[v.ID]; !ok {
		return fmt.Errorf("skill %q not found", v.ID)
	}
	r.skills[v.ID] = v
	return nil
}
func (r *MemoryRepository) UpdateMCPServer(_ context.Context, v governance.MCPServer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[v.ID]; !ok {
		return fmt.Errorf("MCP server %q not found", v.ID)
	}
	r.servers[v.ID] = v
	return nil
}
func (r *MemoryRepository) UpdateAgentProfile(_ context.Context, v governance.AgentProfile) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.profiles[v.ID]; !ok {
		return fmt.Errorf("agent profile %q not found", v.ID)
	}
	if err := r.checkProfileReferences(v); err != nil {
		return err
	}
	r.profiles[v.ID] = v
	return nil
}
func (r *MemoryRepository) DeleteSkill(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.skills[id]; !ok {
		return fmt.Errorf("skill %q not found", id)
	}
	for _, p := range r.profiles {
		for _, ref := range p.SkillIDs {
			if ref == id {
				return fmt.Errorf("skill %q is referenced by agent profile %q", id, p.ID)
			}
		}
	}
	delete(r.skills, id)
	return nil
}
func (r *MemoryRepository) DeleteMCPServer(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[id]; !ok {
		return fmt.Errorf("MCP server %q not found", id)
	}
	for _, p := range r.profiles {
		for _, ref := range p.MCPServerIDs {
			if ref == id {
				return fmt.Errorf("%w: %q by agent profile %q", governance.ErrMCPServerReferenced, id, p.ID)
			}
		}
	}
	delete(r.servers, id)
	return nil
}
func (r *MemoryRepository) DeleteAgentProfile(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.profiles[id]; !ok {
		return fmt.Errorf("agent profile %q not found", id)
	}
	delete(r.profiles, id)
	return nil
}
func (r *MemoryRepository) checkProfileReferences(p governance.AgentProfile) error {
	for _, id := range p.SkillIDs {
		if _, ok := r.skills[id]; !ok {
			return fmt.Errorf("agent profile %q: skill %q not found", p.ID, id)
		}
	}
	for _, id := range p.MCPServerIDs {
		if _, ok := r.servers[id]; !ok {
			return fmt.Errorf("agent profile %q: MCP server %q not found", p.ID, id)
		}
	}
	return nil
}
func (r *MemoryRepository) ListSkills(_ context.Context) ([]governance.Skill, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]governance.Skill, 0, len(r.skills))
	for _, v := range r.skills {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) ListMCPServers(_ context.Context) ([]governance.MCPServer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]governance.MCPServer, 0, len(r.servers))
	for _, v := range r.servers {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) ListAgentProfiles(_ context.Context) ([]governance.AgentProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]governance.AgentProfile, 0, len(r.profiles))
	for _, v := range r.profiles {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) GetSkill(_ context.Context, id string) (governance.Skill, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.skills[id]
	if !ok {
		return governance.Skill{}, fmt.Errorf("skill %q not found", id)
	}
	return v, nil
}
func (r *MemoryRepository) GetMCPServer(_ context.Context, id string) (governance.MCPServer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.servers[id]
	if !ok {
		return governance.MCPServer{}, fmt.Errorf("MCP server %q not found", id)
	}
	return v, nil
}
func (r *MemoryRepository) GetAgentProfile(_ context.Context, id string) (governance.AgentProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.profiles[id]
	if !ok {
		return governance.AgentProfile{}, fmt.Errorf("agent profile %q not found", id)
	}
	return v, nil
}
