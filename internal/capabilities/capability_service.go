package capabilities

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

// CapabilityService provides the small application facade used by TUI and desktop adapters.
type CapabilityService struct{ repository Repository }

func NewCapabilityService(repository Repository) (*CapabilityService, error) {
	if repository == nil {
		return nil, fmt.Errorf("manage_capabilities: repository is required")
	}
	return &CapabilityService{repository: repository}, nil
}

func (s *CapabilityService) RegisterSkill(ctx context.Context, skill Skill) error {
	if err := skill.Validate(); err != nil {
		return fmt.Errorf("register skill: %w", err)
	}
	return s.repository.RegisterSkill(ctx, skill)
}
func (s *CapabilityService) RegisterMCPServer(ctx context.Context, server MCPServer) error {
	if err := server.Validate(); err != nil {
		return fmt.Errorf("register MCP server: %w", err)
	}
	return s.repository.RegisterMCPServer(ctx, server)
}
func (s *CapabilityService) RegisterAgentProfile(ctx context.Context, profile AgentProfile) error {
	if err := profile.Validate(); err != nil {
		return fmt.Errorf("register agent profile: %w", err)
	}
	return s.repository.RegisterAgentProfile(ctx, profile)
}
func (s *CapabilityService) ListSkills(ctx context.Context) ([]Skill, error) {
	return s.repository.ListSkills(ctx)
}
func (s *CapabilityService) ListMCPServers(ctx context.Context) ([]MCPServer, error) {
	return s.repository.ListMCPServers(ctx)
}
func (s *CapabilityService) ListAgentProfiles(ctx context.Context) ([]AgentProfile, error) {
	return s.repository.ListAgentProfiles(ctx)
}
func (s *CapabilityService) GetSkill(ctx context.Context, id string) (Skill, error) {
	return s.repository.GetSkill(ctx, id)
}
func (s *CapabilityService) GetMCPServer(ctx context.Context, id string) (MCPServer, error) {
	return s.repository.GetMCPServer(ctx, id)
}
func (s *CapabilityService) GetAgentProfile(ctx context.Context, id string) (AgentProfile, error) {
	return s.repository.GetAgentProfile(ctx, id)
}
func (s *CapabilityService) UpdateSkill(ctx context.Context, skill Skill) error {
	if err := skill.Validate(); err != nil {
		return fmt.Errorf("update skill: %w", err)
	}
	return s.repository.UpdateSkill(ctx, skill)
}
func (s *CapabilityService) UpdateMCPServer(ctx context.Context, server MCPServer) error {
	if err := server.Validate(); err != nil {
		return fmt.Errorf("update MCP server: %w", err)
	}
	return s.repository.UpdateMCPServer(ctx, server)
}
func (s *CapabilityService) UpdateAgentProfile(ctx context.Context, profile AgentProfile) error {
	if err := profile.Validate(); err != nil {
		return fmt.Errorf("update agent profile: %w", err)
	}
	return s.repository.UpdateAgentProfile(ctx, profile)
}
func (s *CapabilityService) DeleteSkill(ctx context.Context, id string) error {
	return s.repository.DeleteSkill(ctx, id)
}
func (s *CapabilityService) DeleteMCPServer(ctx context.Context, id string) error {
	return s.repository.DeleteMCPServer(ctx, id)
}
func (s *CapabilityService) DeleteAgentProfile(ctx context.Context, id string) error {
	return s.repository.DeleteAgentProfile(ctx, id)
}

// ResolveProfile loads a profile and all referenced capabilities for provenance.
func (s *CapabilityService) ResolveProfile(ctx context.Context, id string) (ResolvedCapabilities, error) {
	return resolveProfile(ctx, s.repository, id)
}

// resolveProfile loads a profile and every capability it references, from
// whatever catalog the reader exposes.
func resolveProfile(ctx context.Context, catalog CatalogReader, id string) (ResolvedCapabilities, error) {
	p, err := catalog.GetAgentProfile(ctx, id)
	if err != nil {
		return ResolvedCapabilities{}, fmt.Errorf("resolve profile: %w", err)
	}
	skills, err := catalog.ListSkills(ctx)
	if err != nil {
		return ResolvedCapabilities{}, fmt.Errorf("resolve profile skills: %w", err)
	}
	servers, err := catalog.ListMCPServers(ctx)
	if err != nil {
		return ResolvedCapabilities{}, fmt.Errorf("resolve profile MCP servers: %w", err)
	}
	r, err := p.Resolve(skills, servers)
	if err != nil {
		return ResolvedCapabilities{}, fmt.Errorf("resolve profile: %w", err)
	}
	return r, nil
}

// MemoryRepository is a concurrency-safe catalog useful for local use and tests.
type MemoryRepository struct {
	mu       sync.RWMutex
	skills   map[string]Skill
	servers  map[string]MCPServer
	profiles map[string]AgentProfile
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{skills: map[string]Skill{}, servers: map[string]MCPServer{}, profiles: map[string]AgentProfile{}}
}
func (r *MemoryRepository) RegisterSkill(_ context.Context, v Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.skills[v.ID]; ok {
		return fmt.Errorf("skill %q already exists", v.ID)
	}
	r.skills[v.ID] = v
	return nil
}
func (r *MemoryRepository) RegisterMCPServer(_ context.Context, v MCPServer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[v.ID]; ok {
		return fmt.Errorf("MCP server %q already exists", v.ID)
	}
	r.servers[v.ID] = v
	return nil
}
func (r *MemoryRepository) RegisterAgentProfile(_ context.Context, v AgentProfile) error {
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

func (r *MemoryRepository) UpdateSkill(_ context.Context, v Skill) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.skills[v.ID]; !ok {
		return fmt.Errorf("skill %q not found", v.ID)
	}
	r.skills[v.ID] = v
	return nil
}
func (r *MemoryRepository) UpdateMCPServer(_ context.Context, v MCPServer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[v.ID]; !ok {
		return fmt.Errorf("MCP server %q not found", v.ID)
	}
	r.servers[v.ID] = v
	return nil
}
func (r *MemoryRepository) UpdateAgentProfile(_ context.Context, v AgentProfile) error {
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
				return fmt.Errorf("%w: %q by agent profile %q", ErrMCPServerReferenced, id, p.ID)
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
func (r *MemoryRepository) checkProfileReferences(p AgentProfile) error {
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
func (r *MemoryRepository) ListSkills(_ context.Context) ([]Skill, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Skill, 0, len(r.skills))
	for _, v := range r.skills {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) ListMCPServers(_ context.Context) ([]MCPServer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]MCPServer, 0, len(r.servers))
	for _, v := range r.servers {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) ListAgentProfiles(_ context.Context) ([]AgentProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]AgentProfile, 0, len(r.profiles))
	for _, v := range r.profiles {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *MemoryRepository) GetSkill(_ context.Context, id string) (Skill, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.skills[id]
	if !ok {
		return Skill{}, fmt.Errorf("skill %q not found", id)
	}
	return v, nil
}
func (r *MemoryRepository) GetMCPServer(_ context.Context, id string) (MCPServer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.servers[id]
	if !ok {
		return MCPServer{}, fmt.Errorf("MCP server %q not found", id)
	}
	return v, nil
}
func (r *MemoryRepository) GetAgentProfile(_ context.Context, id string) (AgentProfile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.profiles[id]
	if !ok {
		return AgentProfile{}, fmt.Errorf("agent profile %q not found", id)
	}
	return v, nil
}
