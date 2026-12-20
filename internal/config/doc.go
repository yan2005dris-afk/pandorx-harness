// Package config holds the configuration context of pandorx: the Config
// value object (roles, presets, provider modes, scheduling and delegation
// limits), the model catalog, and the capabilities catalog (skills, MCP
// servers and agent profiles).
//
// It also carries the credential and delegation-policy layering between the
// machine and the workspace, the provisioner that installs and checks the
// external tools, and the filesystem and SQLite adapters that persist all of
// it.
package config
