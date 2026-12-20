package cli

import (
	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// configService builds the configuration of a workspace.
//
// The machine holds the credentials and the project holds the overrides. A
// machine whose home cannot be resolved has no machine configuration: the
// credentials then come from the environment, which is the fallback the
// service already knows.
func configService(workspaceDir string) *config.ConfigService {
	var machine config.ConfigStore
	if store, err := config.NewMachineConfigStoreFS(""); err == nil {
		machine = store
	}
	return config.NewConfigService(machine, config.NewConfigStoreFS(workspaceDir))
}
