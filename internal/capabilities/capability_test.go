package capabilities

import ()

import "testing"

func TestCapabilityValidation(t *testing.T) {
	tests := []struct {
		name       string
		capability interface{ Validate() error }
		wantErr    bool
	}{
		{"valid skill", Skill{ID: "code-review", Version: "1.0.0"}, false},
		{"unsafe skill id", Skill{ID: "Bad ID", Version: "1"}, true},
		{"missing version", Skill{ID: "skill", Version: ""}, true},
		{"skill with a body", Skill{ID: "code-review", Version: "1.0.0", Path: "~/.agents/skills/code-review/SKILL.md"}, false},
		{"skill body that is not a skill file", Skill{ID: "code-review", Version: "1.0.0", Path: "~/.agents/skills/code-review/README.md"}, true},
		{"skill body on a relative path", Skill{ID: "code-review", Version: "1.0.0", Path: "skills/code-review/SKILL.md"}, true},
		{"valid stdio", MCPServer{ID: "tools", Version: "1", Transport: MCPTransportStdio, Command: []string{"npx", "server"}, EnvRefs: map[string]string{"TOKEN": "env://TOKEN"}}, false},
		{"http requires URL", MCPServer{ID: "tools", Version: "1", Transport: MCPTransportHTTP}, true},
		{"unsupported transport", MCPServer{ID: "tools", Version: "1", Transport: "websocket"}, true},
		{"raw secret rejected", MCPServer{ID: "tools", Version: "1", Transport: MCPTransportHTTP, URL: "https://example.test", EnvRefs: map[string]string{"TOKEN": "sk-secret"}}, true},
		{"duplicate profile references", AgentProfile{ID: "default", Version: "1", SkillIDs: []string{"one", "one"}}, true},
		{"invalid tool", AgentProfile{ID: "default", Version: "1", ToolAllowlist: []string{"bad tool"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.capability.Validate(); (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error=%v, wantErr=%v", err, tt.wantErr)
			}
		})
	}
}

func TestAgentProfileResolve(t *testing.T) {
	p := AgentProfile{ID: "default", Version: "2", SkillIDs: []string{"review"}, MCPServerIDs: []string{"tools"}}
	r, err := p.Resolve([]Skill{{ID: "review", Version: "1.3"}}, []MCPServer{{ID: "tools", Version: "4", Transport: MCPTransportHTTP, URL: "https://example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.ProfileID != "default" || len(r.Skills) != 1 || r.Skills[0].Version != "1.3" || r.MCPServers[0].Kind != CapabilityKindMCPServer {
		t.Fatalf("unexpected resolution: %#v", r)
	}
}

func TestAgentProfileResolveCarriesToolAllowlist(t *testing.T) {
	p := AgentProfile{ID: "implementer", Version: "1.0.0", MCPServerIDs: []string{"pandorx"}, ToolAllowlist: []string{"search_memory", "remember_project"}}
	r, err := p.Resolve(nil, []MCPServer{{ID: "pandorx", Version: "0.1.0", Transport: MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"search_memory", "remember_project"}
	if len(r.ToolAllowlist) != len(want) {
		t.Fatalf("resolved allowlist = %v, want %v", r.ToolAllowlist, want)
	}
	for i, tool := range want {
		if r.ToolAllowlist[i] != tool {
			t.Fatalf("resolved allowlist = %v, want %v", r.ToolAllowlist, want)
		}
	}
}

func TestAgentProfileResolveEmptyAllowlistMeansUnrestricted(t *testing.T) {
	p := AgentProfile{ID: "orchestrator", Version: "1.0.0", MCPServerIDs: []string{"pandorx"}}
	r, err := p.Resolve(nil, []MCPServer{{ID: "pandorx", Version: "0.1.0", Transport: MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ToolAllowlist) != 0 {
		t.Fatalf("resolved allowlist = %v, want empty (unrestricted)", r.ToolAllowlist)
	}
}
