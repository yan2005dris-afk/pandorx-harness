package provisioner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// Service is the tool provisioner application service.
//
// It checks whether MCP servers and skills are installed on the system and
// installs missing ones through their declared install commands.
type Service struct {
	runner CommandRunner
}

// NewService creates a tool provisioner with the given command runner.
func NewService(runner CommandRunner) *Service {
	return &Service{runner: runner}
}

// CheckStatus returns the installation status of every MCP server and skill.
//
// Remote MCP servers (HTTP/SSE) are reported as StatusRemote since they
// require no local binary. Stdio MCP servers are checked with exec.LookPath
// against their Binary field. Skills are checked by the existence of their
// body file at Path.
func (s *Service) CheckStatus(ctx context.Context, servers []governance.MCPServer, skills []governance.Skill) []ToolStatus {
	out := make([]ToolStatus, 0, len(servers)+len(skills))

	for _, m := range servers {
		switch m.Transport {
		case governance.MCPTransportHTTP, governance.MCPTransportSSE:
			out = append(out, ToolStatus{
				ID:             m.ID,
				Kind:           "mcp_server",
				Status:         StatusRemote,
				Binary:         m.Binary,
				InstallCommand: m.InstallCommand,
				Dependencies:   m.Dependencies,
			})
		case governance.MCPTransportStdio:
			st := StatusMissing
			if m.Binary != "" {
				if _, err := lookPath(m.Binary); err == nil {
					st = StatusInstalled
				}
			}
			out = append(out, ToolStatus{
				ID:             m.ID,
				Kind:           "mcp_server",
				Status:         st,
				Binary:         m.Binary,
				InstallCommand: m.InstallCommand,
				Dependencies:   m.Dependencies,
			})
		}
	}

	for _, sk := range skills {
		st := StatusMissing
		if sk.ID == "rtk" && sk.Source == "builtin:rtk" {
			st = StatusInstalled
		} else if sk.Path != "" {
			if _, err := stat(expandHome(sk.Path)); err == nil {
				st = StatusInstalled
			}
		}
		installCmd := ""
		if sk.ProviderMetadata != nil {
			installCmd = sk.ProviderMetadata["install"]
		}
		out = append(out, ToolStatus{
			ID:             sk.ID,
			Kind:           "skill",
			Status:         st,
			InstallCommand: installCmd,
			Dependencies:   sk.Dependencies,
		})
	}

	return out
}

// InstallTool installs the tool with the given id.
//
// It looks up the id among MCP servers and skills, then executes the
// declared install command through the command runner. A remote server
// (HTTP/SSE) cannot be installed locally and returns an error.
//
// The command runs with a 60-second timeout so a hung installer (npm,
// npx, go install) cannot block the TUI forever.
func (s *Service) InstallTool(ctx context.Context, id string, servers []governance.MCPServer, skills []governance.Skill) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	for _, m := range servers {
		if m.ID != id {
			continue
		}
		if m.Transport == governance.MCPTransportHTTP || m.Transport == governance.MCPTransportSSE {
			return errors.New("cannot install remote MCP server " + id + ": no local binary")
		}
		if m.InstallCommand == "" {
			return errors.New("no install command for MCP server " + id)
		}
		if err := s.checkDependencies(m.Dependencies); err != nil {
			return err
		}
		return s.runCommand(timeoutCtx, m.InstallCommand)
	}

	for _, sk := range skills {
		if sk.ID != id {
			continue
		}
		if sk.ProviderMetadata == nil {
			return errors.New("no install command for skill " + id)
		}
		cmd, ok := sk.ProviderMetadata["install"]
		if !ok || cmd == "" {
			return errors.New("no install command for skill " + id)
		}
		if err := s.checkDependencies(sk.Dependencies); err != nil {
			return err
		}
		return s.runCommand(timeoutCtx, cmd)
	}

	return errors.New("tool not found: " + id)
}

// checkDependencies verifies every declared runtime dependency is on PATH
// before the install command runs, so a missing npm/npx/go fails with a
// clear message instead of a cryptic exec error.
func (s *Service) checkDependencies(deps []string) error {
	for _, dep := range deps {
		if dep == "" {
			continue
		}
		if _, err := lookPath(dep); err != nil {
			return errors.New("missing dependency " + dep + " on PATH")
		}
	}
	return nil
}

// runCommand splits an install command into name and args and runs it.
func (s *Service) runCommand(ctx context.Context, cmd string) error {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return errors.New("empty install command")
	}
	return s.runner.Run(ctx, fields[0], fields[1:]...)
}

// expandHome expands a leading "~" to the user's home directory so os.Stat
// can find skill body files stored under the home. Paths without a leading
// "~" are returned unchanged.
func expandHome(path string) string {
	if path == "~" {
		if home, ok := os.LookupEnv("HOME"); ok {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") {
		if home, ok := os.LookupEnv("HOME"); ok {
			return home + path[1:]
		}
	}
	return path
}

// Check that exec.LookPath and os.Stat are used as expected by tests that
// stub the filesystem/PATH. These are package-level so tests can replace
// them if needed.
var lookPath = exec.LookPath
var stat = os.Stat
