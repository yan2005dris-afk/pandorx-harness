package manage_capabilities

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// MCPRegistration is the portable input shared by CLI and setup.
type MCPRegistration struct {
	ID, Transport, Command, URL, Install, Description string
}

func (s *Service) AddMCPServer(ctx context.Context, input MCPRegistration) (governance.MCPServer, error) {
	server := governance.MCPServer{
		ID: strings.TrimSpace(input.ID), Version: "1.0.0", Transport: governance.MCPTransport(strings.TrimSpace(input.Transport)),
		URL: strings.TrimSpace(input.URL), Description: strings.TrimSpace(input.Description), InstallCommand: strings.TrimSpace(input.Install),
	}
	switch server.Transport {
	case governance.MCPTransportStdio:
		if server.URL != "" {
			return governance.MCPServer{}, fmt.Errorf("stdio accepts a command, not a URL")
		}
		var err error
		server.Command, err = splitMCPCommand(input.Command)
		if err != nil {
			return governance.MCPServer{}, err
		}
		if len(server.Command) > 0 {
			server.Binary = server.Command[0]
		}
	case governance.MCPTransportHTTP, governance.MCPTransportSSE:
		if strings.TrimSpace(input.Command) != "" {
			return governance.MCPServer{}, fmt.Errorf("%s accepts a URL, not a command", server.Transport)
		}
		endpoint, err := url.Parse(server.URL)
		if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
			endpoint.User != nil || endpoint.Fragment != "" {
			return governance.MCPServer{}, fmt.Errorf("expected an HTTP(S) URL without credentials or a fragment")
		}
	}
	if err := s.RegisterMCPServer(ctx, server); err != nil {
		return governance.MCPServer{}, err
	}
	return server, nil
}

// splitMCPCommand handles quotes and escaped separators. It never expands
// variables or interprets operators because the result is an argument vector.
func splitMCPCommand(command string) ([]string, error) {
	args := []string{}
	var current strings.Builder
	var quote rune
	started := false
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && quote != '\'' && i+1 < len(runes) &&
			(unicode.IsSpace(runes[i+1]) || runes[i+1] == '"' || runes[i+1] == '\''):
			i++
			current.WriteRune(runes[i])
			started = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				args = append(args, current.String())
				current.Reset()
				started = false
			}
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("command has an unclosed quote")
	}
	if started {
		args = append(args, current.String())
	}
	return args, nil
}
