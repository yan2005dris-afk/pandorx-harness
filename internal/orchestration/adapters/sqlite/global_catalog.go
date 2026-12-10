package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

const (
	// GlobalCatalogDirName is the directory that holds the home-scoped state
	// of pandorx, next to the manifest of the managed agents.
	GlobalCatalogDirName = sdomain.HomeDirName

	// GlobalCatalogFileName is the file that holds the home-scoped
	// capability catalog.
	GlobalCatalogFileName = "capabilities.db"
)

// GlobalCatalogPath returns the path of the home-scoped capability catalog.
// An empty homeDir resolves to the home directory of the user.
func GlobalCatalogPath(homeDir string) (string, error) {
	if homeDir == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("global catalog: resolve home directory: %w", err)
		}
		homeDir = resolved
	}
	if homeDir == "" {
		return "", fmt.Errorf("global catalog: home directory is required")
	}
	return filepath.Join(homeDir, GlobalCatalogDirName, GlobalCatalogFileName), nil
}

// OpenGlobalCatalog opens the home-scoped capability catalog, creating the
// file and its buckets when they are missing.
//
// The catalog holds the capabilities that belong to the machine rather than to
// one workspace: the role definitions, the transversal skills and the MCP
// servers. It is a separate file from the workspace catalog, so both can be
// open at the same time. The same file must never be opened twice, because
// SQLite concurrent access is serialized per workspace.
//
// The catalog has no lineage bucket and no chat bucket: a lineage is the
// record of one run inside one workspace, and it never lives here.
func OpenGlobalCatalog(homeDir string) (*BoltSink, error) {
	path, err := GlobalCatalogPath(homeDir)
	if err != nil {
		return nil, err
	}
	// The home directory of pandorx holds the manifest of the managed agents
	// and this catalog. It is created with the same mode as the workspace
	// directory, not with the mode a shared directory would use.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("global catalog: mkdir %s: %w", filepath.Dir(path), err)
	}
	sink, err := OpenCapabilityCatalog(path)
	if err != nil {
		return nil, err
	}
	return sink, nil
}

// GlobalCatalogReader reads the global capability catalog, opening it per
// call.
//
// Opening the SQLite catalog per call avoids holding a long-lived handle open
// the lock is released when the handle closes. A catalog held open for the
// life of a process is a catalog that no other pandorx process can open:
// the MCP server lives for hours, and while it lives the setup and
// `pandorx capability --global` die with a timeout. The catalog is read on
// every delegation, and opening it per call takes the lock and releases it
// right away.
type GlobalCatalogReader struct {
	homeDir string
}

// NewGlobalCatalogReader binds a reader to the home of the machine.
func NewGlobalCatalogReader(homeDir string) *GlobalCatalogReader {
	return &GlobalCatalogReader{homeDir: homeDir}
}

// withCatalog runs the function with the catalog open, and closes it.
func (r *GlobalCatalogReader) withCatalog(fn func(*BoltSink) error) error {
	sink, err := OpenGlobalCatalog(r.homeDir)
	if err != nil {
		return err
	}
	defer sink.Close()
	return fn(sink)
}

// ListAgentProfiles returns the roles the catalog holds.
func (r *GlobalCatalogReader) ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error) {
	var out []governance.AgentProfile
	err := r.withCatalog(func(sink *BoltSink) error {
		profiles, err := sink.ListAgentProfiles(ctx)
		out = profiles
		return err
	})
	return out, err
}

// ListSkills returns the skills the catalog holds.
func (r *GlobalCatalogReader) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	var out []governance.Skill
	err := r.withCatalog(func(sink *BoltSink) error {
		skills, err := sink.ListSkills(ctx)
		out = skills
		return err
	})
	return out, err
}

// ListMCPServers returns the MCP servers the catalog holds.
func (r *GlobalCatalogReader) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	var out []governance.MCPServer
	err := r.withCatalog(func(sink *BoltSink) error {
		servers, err := sink.ListMCPServers(ctx)
		out = servers
		return err
	})
	return out, err
}

// GetAgentProfile returns one role of the catalog.
func (r *GlobalCatalogReader) GetAgentProfile(ctx context.Context, id string) (governance.AgentProfile, error) {
	var out governance.AgentProfile
	err := r.withCatalog(func(sink *BoltSink) error {
		profile, err := sink.GetAgentProfile(ctx, id)
		out = profile
		return err
	})
	return out, err
}
