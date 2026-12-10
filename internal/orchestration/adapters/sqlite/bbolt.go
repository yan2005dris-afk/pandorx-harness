package sqlite

import (
	"context"
	"fmt"

	govsqlite "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// Capability schema identifiers.
const (
	SkillSchema        = "pandorx.skill/v1"
	MCPServerSchema    = "pandorx.mcp_server/v1"
	AgentProfileSchema = "pandorx.agent_profile/v1"
)

// BoltSink is the SQLite-backed workspace and capability store implementing
// both run_flow.LineageSink and manage_capabilities.Repository.
type BoltSink struct {
	db       *platsqlite.DB
	lineages *LineageStoreSQLite
	caps     *govsqlite.CapabilityRepositorySQLite
}

var (
	_ manage_capabilities.Repository = (*BoltSink)(nil)
	_ run_flow.LineageSink           = (*BoltSink)(nil)
)

// Open opens (or creates) a SQLite database at path and returns a BoltSink.
func Open(path string) (*BoltSink, error) {
	if path == "" {
		return nil, fmt.Errorf("storage: path is required")
	}
	db, err := platsqlite.Open(path)
	if err != nil {
		return nil, err
	}
	sink := &BoltSink{
		db:       db,
		lineages: NewLineageStoreSQLite(db),
		caps:     govsqlite.NewCapabilityRepositorySQLite(db),
	}
	return sink, nil
}

// OpenCapabilityCatalog opens (or creates) a SQLite database at path.
func OpenCapabilityCatalog(path string) (*BoltSink, error) {
	return Open(path)
}

// Close releases the underlying database handle idempotently.
func (s *BoltSink) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

// DB exposes the underlying SQLite database so peer repositories can share it.
func (s *BoltSink) DB() *platsqlite.DB {
	if s == nil {
		return nil
	}
	return s.db
}

func (s *BoltSink) Save(ctx context.Context, l *orchestration.Lineage) error {
	return s.lineages.Save(ctx, l)
}

func (s *BoltSink) Load(ctx context.Context, id string) (*orchestration.Lineage, error) {
	return s.lineages.Load(ctx, id)
}

func (s *BoltSink) List(ctx context.Context) ([]string, error) {
	return s.lineages.List(ctx)
}

func (s *BoltSink) RegisterSkill(ctx context.Context, v governance.Skill) error {
	return s.caps.RegisterSkill(ctx, v)
}

func (s *BoltSink) RegisterMCPServer(ctx context.Context, v governance.MCPServer) error {
	return s.caps.RegisterMCPServer(ctx, v)
}

func (s *BoltSink) RegisterAgentProfile(ctx context.Context, v governance.AgentProfile) error {
	return s.caps.RegisterAgentProfile(ctx, v)
}

func (s *BoltSink) UpdateSkill(ctx context.Context, v governance.Skill) error {
	return s.caps.UpdateSkill(ctx, v)
}

func (s *BoltSink) UpdateMCPServer(ctx context.Context, v governance.MCPServer) error {
	return s.caps.UpdateMCPServer(ctx, v)
}

func (s *BoltSink) UpdateAgentProfile(ctx context.Context, v governance.AgentProfile) error {
	return s.caps.UpdateAgentProfile(ctx, v)
}

func (s *BoltSink) DeleteSkill(ctx context.Context, id string) error {
	return s.caps.DeleteSkill(ctx, id)
}

func (s *BoltSink) DeleteMCPServer(ctx context.Context, id string) error {
	return s.caps.DeleteMCPServer(ctx, id)
}

func (s *BoltSink) DeleteAgentProfile(ctx context.Context, id string) error {
	return s.caps.DeleteAgentProfile(ctx, id)
}

func (s *BoltSink) GetSkill(ctx context.Context, id string) (governance.Skill, error) {
	return s.caps.GetSkill(ctx, id)
}

func (s *BoltSink) GetMCPServer(ctx context.Context, id string) (governance.MCPServer, error) {
	return s.caps.GetMCPServer(ctx, id)
}

func (s *BoltSink) GetAgentProfile(ctx context.Context, id string) (governance.AgentProfile, error) {
	return s.caps.GetAgentProfile(ctx, id)
}

func (s *BoltSink) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	return s.caps.ListSkills(ctx)
}

func (s *BoltSink) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	return s.caps.ListMCPServers(ctx)
}

func (s *BoltSink) ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error) {
	return s.caps.ListAgentProfiles(ctx)
}
