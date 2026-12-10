package cli

import (
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
)

// configService builds the configuration of a workspace.
//
// The machine holds the credentials and the project holds the overrides. A
// machine whose home cannot be resolved has no machine configuration: the
// credentials then come from the environment, which is the fallback the
// service already knows.
func configService(workspaceDir string) *manage_config.Service {
	var machine manage_config.ConfigStore
	if store, err := manageconfigfs.NewMachineConfigStoreFS(""); err == nil {
		machine = store
	}
	return manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspaceDir))
}
