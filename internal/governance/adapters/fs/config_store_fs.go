package fs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The store is the adapter of the configuration port. The assertion makes
// the ownership verifiable by the compiler: if the port changes and this
// adapter stops satisfying it, the build breaks here.
var _ manage_config.ConfigStore = (*ConfigStoreFS)(nil)

const (
	configFileName = "config.json"
)

// ConfigStoreFS implements configuration persistence in one scope.
//
// The scope is a path: the configuration of a project lives in the project,
// and the configuration of the machine lives in the home-scoped state of
// pandorx.
type ConfigStoreFS struct {
	path string
}

// NewConfigStoreFS creates a store bound to a workspace directory.
func NewConfigStoreFS(workspaceDir string) *ConfigStoreFS {
	return &ConfigStoreFS{path: filepath.Join(workspaceDir, ".pandorx", configFileName)}
}

// NewMachineConfigStoreFS creates a store bound to the configuration of the
// machine.
//
// A credential belongs to the machine: the key that pays for the tokens is
// the same in every project, and a key that travels with a repository is a
// key that leaks. The configuration of the machine lives next to the global
// capability catalog and the machine delegation policy.
func NewMachineConfigStoreFS(homeDir string) (*ConfigStoreFS, error) {
	home := homeDir
	if home == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("config: resolve home directory: %w", err)
		}
		home = resolved
	}
	return &ConfigStoreFS{path: filepath.Join(home, sdomain.HomeDirName, configFileName)}, nil
}

// Path reports the file the store reads and writes.
func (s *ConfigStoreFS) Path() string { return s.path }

func (s *ConfigStoreFS) configPath() string {
	return s.path
}

// Load reads the stored configuration or returns an empty one if not present.
func (s *ConfigStoreFS) Load() (*governance.Config, error) {
	cfg, wasLegacy, err := s.load()
	if err != nil {
		return nil, err
	}
	if wasLegacy {
		if err := s.persist(cfg); err != nil {
			return nil, fmt.Errorf("persist migrated config: %w", err)
		}
	}
	return cfg, nil
}

// LoadReadOnly reads and migrates configuration in memory without persisting it.
// It is intended for status and inspection commands that must not mutate a workspace.
func (s *ConfigStoreFS) LoadReadOnly() (*governance.Config, error) {
	cfg, _, err := s.load()
	return cfg, err
}

func (s *ConfigStoreFS) load() (*governance.Config, bool, error) {
	path := s.configPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return governance.NewConfig(), false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read config file: %w", err)
	}

	// Unmarshal into a zero-value Config so the absence of schema_version can
	// be detected by the MigrateLegacy path. NewConfig() pre-fills the current
	// schema version, which would mask legacy payloads.
	var cfg governance.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, false, fmt.Errorf("parse config file: %w", err)
	}

	// Migrate legacy payloads in memory. Load decides whether to persist the
	// upgraded representation; LoadReadOnly intentionally does not.
	wasLegacy := cfg.SchemaVersion == 0
	if err := cfg.MigrateLegacy(); err != nil {
		return nil, false, fmt.Errorf("migrate config: %w", err)
	}

	return &cfg, wasLegacy, nil
}

// persist writes cfg to disk with the canonical directory layout and 0600 perms,
// without re-running the migration logic. Used by Load to flush a freshly
// migrated configuration back to disk.
func (s *ConfigStoreFS) persist(cfg *governance.Config) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	path := s.configPath()
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}
	return nil
}

// Save persists the configuration to .pandorx/config.json with safe file permissions (0600).
func (s *ConfigStoreFS) Save(cfg *governance.Config) error {
	return s.persist(cfg)
}
