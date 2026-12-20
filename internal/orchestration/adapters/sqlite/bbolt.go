package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	govsqlite "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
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
	root     string
	lineages *LineageStoreSQLite
	caps     *govsqlite.CapabilityRepositorySQLite
}

var (
	_ manage_capabilities.Repository = (*BoltSink)(nil)
	_ run_flow.LineageSink           = (*BoltSink)(nil)
	_ run_flow.ContextManifestStore  = (*BoltSink)(nil)
	_ sdomain.ArtifactResolver       = (*BoltSink)(nil)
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
		root:     ContextManifestRoot(path),
		lineages: NewLineageStoreSQLite(db),
		caps:     govsqlite.NewCapabilityRepositorySQLite(db),
	}
	// The lineage payloads bound large content by reference; a store without a
	// durable root (in-memory database) keeps every payload inline.
	if sink.root != "" {
		store, err := sink.lineageArtifactStore()
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		sink.lineages.WithArtifacts(store)
	}
	return sink, nil
}

// ContextManifestRoot is where the manifests of a lineage database live: next
// to it, so a reference outlives the workspace. An in-memory database has no
// durable root.
func ContextManifestRoot(dbPath string) string {
	if dbPath == "" || dbPath == ":memory:" {
		return ""
	}
	return filepath.Join(filepath.Dir(dbPath), "artifacts")
}

// contextManifestStore opens the content-addressed store of the manifests.
func (s *BoltSink) contextManifestStore() (*storage.ArtifactStore, error) {
	if s == nil || s.root == "" {
		return nil, fmt.Errorf("storage: no artifact root for context manifests")
	}
	return storage.NewArtifactStore(s.root, run_flow.ContextManifestOwner)
}

// SaveContextManifest persists the frozen manifest of one provider call and
// returns its opaque reference. It stores metadata, never block content.
func (s *BoltSink) SaveContextManifest(ctx context.Context, pkg *run_flow.ContextPackage) (sdomain.ArtifactRef, error) {
	if err := ctx.Err(); err != nil {
		return sdomain.ArtifactRef{}, err
	}
	if pkg == nil {
		return sdomain.ArtifactRef{}, fmt.Errorf("storage: context manifest is nil")
	}
	store, err := s.contextManifestStore()
	if err != nil {
		return sdomain.ArtifactRef{}, err
	}
	raw, err := json.Marshal(pkg)
	if err != nil {
		return sdomain.ArtifactRef{}, fmt.Errorf("storage: marshal context manifest %s: %w", pkg.PackageID, err)
	}
	ref, err := store.Write(run_flow.ContextManifestMediaType, raw)
	if err != nil {
		return sdomain.ArtifactRef{}, fmt.Errorf("storage: store context manifest %s: %w", pkg.PackageID, err)
	}
	return ref, nil
}

// lineageArtifactStore opens the content-addressed store of the lineage
// payloads: step outputs and review baselines.
func (s *BoltSink) lineageArtifactStore() (*storage.ArtifactStore, error) {
	if s == nil || s.root == "" {
		return nil, fmt.Errorf("storage: no artifact root for lineage payloads")
	}
	return storage.NewArtifactStore(s.root, LineageArtifactOwner)
}

// Resolve serves the references of this sink's stores, routing by owner
// (ADR 0047 D2). An unregistered owner is a typed error, never a path.
func (s *BoltSink) Resolve(ctx context.Context, ref sdomain.ArtifactRef) ([]byte, error) {
	var (
		store *storage.ArtifactStore
		err   error
	)
	switch ref.Owner {
	case run_flow.ContextManifestOwner:
		store, err = s.contextManifestStore()
	case LineageArtifactOwner:
		store, err = s.lineageArtifactStore()
	default:
		return nil, fmt.Errorf("%w: %q", sdomain.ErrArtifactOwnerUnknown, ref.Owner)
	}
	if err != nil {
		return nil, err
	}
	return store.Resolve(ctx, ref)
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

// Lineages exposes the workspace lineage store, already configured with the
// artifact store of the database, so a maintenance command closes provider
// sessions without dropping the bounded content of a payload.
func (s *BoltSink) Lineages() *LineageStoreSQLite {
	if s == nil {
		return nil
	}
	return s.lineages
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
