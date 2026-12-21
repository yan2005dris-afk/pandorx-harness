package capabilities

import (
	"strings"
	"testing"
)

// TestTheBuiltinMCPServersAreValid keeps the menu registrable: a server that
// fails its own validation could never be seeded, and a menu that cannot be
// seeded is a menu that lies.
func TestTheBuiltinMCPServersAreValid(t *testing.T) {
	servers := RetiredMCPServers()
	if len(servers) == 0 {
		t.Fatal("there are no retired MCP server definitions")
	}
	for _, server := range servers {
		if err := server.Validate(); err != nil {
			t.Errorf("the server %q is not valid: %v", server.ID, err)
		}
	}
}

// TestTheBuiltinMCPServersSayHowTheyAreReached pins what the installer needs:
// the command of a local server or the URL of a remote one. A server that
// says neither cannot be installed anywhere.
func TestTheBuiltinMCPServersSayHowTheyAreReached(t *testing.T) {
	for _, server := range RetiredMCPServers() {
		switch server.Transport {
		case MCPTransportStdio:
			if len(server.Command) == 0 || strings.TrimSpace(server.Command[0]) == "" {
				t.Errorf("the server %q is local and has no command", server.ID)
			}
		case MCPTransportHTTP, MCPTransportSSE:
			if strings.TrimSpace(server.URL) == "" {
				t.Errorf("the server %q is remote and has no URL", server.ID)
			}
		default:
			t.Errorf("the server %q has the transport %q", server.ID, server.Transport)
		}
	}
}

// TestTheBuiltinMCPServersHoldNoSecret keeps the catalog free of credentials:
// a server that needs one asks for it through an environment reference.
func TestTheBuiltinMCPServersHoldNoSecret(t *testing.T) {
	for _, server := range RetiredMCPServers() {
		for name, ref := range server.EnvRefs {
			if !strings.HasPrefix(ref, "env://") {
				t.Errorf("the server %q holds the reference %q of %q, and it is not an environment one",
					server.ID, ref, name)
			}
		}
	}
}

// TestTheBuiltinMCPServersSayWhatTheyAreFor pins the pitch of every server:
// a menu entry nobody understands is an entry nobody chooses.
func TestTheBuiltinMCPServersSayWhatTheyAreFor(t *testing.T) {
	for _, server := range RetiredMCPServers() {
		if strings.TrimSpace(server.Description) == "" {
			t.Errorf("the server %q does not say what it is for", server.ID)
		}
	}
}

// TestTheBuiltinSkillsAreValid keeps the skills registrable.
func TestTheBuiltinSkillsAreValid(t *testing.T) {
	skills := BuiltinSkills()
	if len(skills) == 0 {
		t.Fatal("the catalog offers no skill")
	}
	for _, skill := range skills {
		if err := skill.Validate(); err != nil {
			t.Errorf("the skill %q is not valid: %v", skill.ID, err)
		}
	}
}

// TestTheBuiltinSkillsSayWhatTheyAreFor pins the brief explanation of every
// skill: the person chooses a skill knowing what it does.
func TestTheBuiltinSkillsSayWhatTheyAreFor(t *testing.T) {
	for _, skill := range BuiltinSkills() {
		if strings.TrimSpace(skill.Description) == "" {
			t.Errorf("the skill %q does not say what it is for", skill.ID)
		}
		if strings.TrimSpace(skill.Source) == "" {
			t.Errorf("the skill %q does not say where it comes from", skill.ID)
		}
	}
}
