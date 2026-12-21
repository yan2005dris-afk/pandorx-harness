// Package capabilities holds the capability catalog of pandorx: the Skill,
// MCPServer and AgentProfile value objects, the catalog repository (in
// memory and on SQLite), the layered catalog, the capability service, the
// built-in and retired catalogs, and the provisioner that installs and
// checks the external tools the capabilities need.
//
// It depends on internal/config for the configuration value objects the
// catalog reads (the explanation scale, the shipped role defaults), never
// the other way around.
package capabilities
