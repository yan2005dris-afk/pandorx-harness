package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type HealthProbeMCP struct{}

var _ provisioner.HealthProber = HealthProbeMCP{}

func (HealthProbeMCP) Probe(ctx context.Context, server governance.MCPServer, workspaceDir string) (int, string, error) {
	var transport sdk.Transport
	var stderr diagnosticBuffer
	var secrets []string
	switch server.Transport {
	case governance.MCPTransportStdio:
		command, values, err := probeCommand(ctx, server, workspaceDir)
		if err != nil {
			return 0, "", err
		}
		secrets = values
		command.Stderr = &stderr
		transport = &sdk.CommandTransport{Command: command, TerminateDuration: 100 * time.Millisecond}
	case governance.MCPTransportHTTP:
		transport = &sdk.StreamableClientTransport{Endpoint: server.URL, DisableStandaloneSSE: true, MaxRetries: -1}
	case governance.MCPTransportSSE:
		transport = &sdk.SSEClientTransport{Endpoint: server.URL}
	default:
		return 0, "", fmt.Errorf("unsupported MCP transport %q", server.Transport)
	}
	if endpoint, err := url.Parse(server.URL); err == nil && (endpoint.User != nil || endpoint.RawQuery != "") {
		secrets = append(secrets, server.URL)
	}

	count, err := countTools(ctx, transport)
	output := safeDiagnostic(stderr.String(), secrets)
	if err != nil {
		if ctx.Err() != nil {
			return 0, output, ctx.Err()
		}
		return 0, output, errors.New(safeDiagnostic(err.Error(), secrets))
	}
	return count, output, nil
}

func countTools(ctx context.Context, transport sdk.Transport) (int, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "pandorx-healthcheck", Version: "1"}, nil)
	session, err := client.Connect(ctx, transport, &sdk.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		return 0, fmt.Errorf("initialize: %w", err)
	}

	count := 0
	for _, err := range session.Tools(ctx, nil) {
		if err != nil {
			_ = session.Close()
			return 0, fmt.Errorf("tools/list: %w", err)
		}
		count++
	}
	if err := session.Close(); err != nil {
		return 0, fmt.Errorf("close MCP session: %w", err)
	}
	return count, nil
}

func probeCommand(ctx context.Context, server governance.MCPServer, workspaceDir string) (*exec.Cmd, []string, error) {
	if len(server.Command) == 0 || strings.TrimSpace(server.Command[0]) == "" {
		return nil, nil, errors.New("stdio MCP server has no command")
	}
	executable := server.Command[0]
	if !filepath.IsAbs(executable) && strings.ContainsRune(executable, filepath.Separator) && workspaceDir != "" {
		executable = filepath.Join(workspaceDir, executable)
	}
	for _, binary := range []string{server.Binary, executable} {
		if binary == "" {
			continue
		}
		if _, err := exec.LookPath(binary); err != nil {
			if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
				return nil, nil, fmt.Errorf("%w: %s", provisioner.ErrProbeBinaryMissing, binary)
			}
			return nil, nil, err
		}
	}
	cmd := exec.CommandContext(ctx, executable, server.Command[1:]...)
	cmd.Dir = workspaceDir
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Env = cmd.Environ()
	if workspaceDir != "" {
		cmd.Env = append(cmd.Env, "PANDORX_WORKSPACE="+workspaceDir)
	}

	var secrets []string
	for _, key := range []string{"DATABASE_URL", "POSTGRES_URL", "MYSQL_URL", "DB_PASSWORD"} {
		if value := os.Getenv(key); value != "" {
			secrets = append(secrets, value)
		}
	}
	for key, ref := range server.EnvRefs {
		if strings.Contains(ref, "://") && !strings.HasPrefix(ref, "env://") {
			return nil, nil, fmt.Errorf("unsupported credential reference for %s", key)
		}
		name := strings.TrimPrefix(ref, "env://")
		value, ok := os.LookupEnv(name)
		if !ok {
			return nil, nil, fmt.Errorf("missing environment variable %s", name)
		}
		cmd.Env = append(cmd.Env, key+"="+value)
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	return cmd, secrets, nil
}

type diagnosticBuffer struct{ bytes.Buffer }

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	const maxDiagnosticBytes = 4096
	if remaining := maxDiagnosticBytes - b.Len(); remaining > 0 {
		_, _ = b.Buffer.Write(p[:min(remaining, len(p))])
	}
	return len(p), nil
}

var urlUserInfo = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s@]+@`)

func safeDiagnostic(message string, secrets []string) string {
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, secret := range secrets {
		message = strings.ReplaceAll(message, secret, "[redacted]")
	}
	message = urlUserInfo.ReplaceAllStringFunc(message, func(match string) string {
		return match[:strings.Index(match, "://")+3] + "[redacted]@"
	})
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, message))
}
