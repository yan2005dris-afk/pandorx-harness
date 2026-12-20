package apply_skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexTOMLMCPWriterWrite(t *testing.T) {
	cases := []struct {
		name          string
		initial       string
		id            string
		entries       map[string]string
		wantContains  []string
		wantNot       []string
		wantSectionN  int
		wantPrefix    string
		wantSuffix    string
		expectMissing bool
	}{
		{
			name: "appends a new section when absent",
			initial: "# Model configuration\n" +
				"model = \"sonnet\"\n" +
				"\n" +
				"[sandbox]\n" +
				"sandbox_type = \"docker\"\n",
			id: "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"[mcp_servers.pandorx]",
				`command = "pandorx"`,
				`args = ["mcp", "stdio"]`,
				"model = \"sonnet\"",
				"[sandbox]",
			},
			wantSectionN: 1,
		},
		{
			name: "replaces the same server section in place",
			initial: "model = \"sonnet\"\n" +
				"\n" +
				"[mcp_servers.pandorx]\n" +
				"command = \"old\"\n" +
				"\n" +
				"[sandbox]\n" +
				"sandbox_type = \"docker\"\n",
			id: "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"[mcp_servers.pandorx]",
				`command = "pandorx"`,
				"[sandbox]",
			},
			wantNot:      []string{"\"old\""},
			wantSectionN: 1,
		},
		{
			name: "preserves another MCP server section",
			initial: "model = \"sonnet\"\n" +
				"\n" +
				"[mcp_servers.other]\n" +
				"command = \"other-tool\"\n" +
				"\n" +
				"[sandbox]\n" +
				"sandbox_type = \"docker\"\n",
			id: "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"[mcp_servers.other]",
				`command = "other-tool"`,
				"[mcp_servers.pandorx]",
				"model = \"sonnet\"",
				"[sandbox]",
			},
			wantSectionN: 1,
		},
		{
			name: "next MCP section is a boundary and stays intact",
			initial: "[mcp_servers.pandorx]\n" +
				"command = \"old\"\n" +
				"[mcp_servers.other]\n" +
				"command = \"keep-me\"\n",
			id: "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"[mcp_servers.pandorx]",
				`command = "pandorx"`,
				"[mcp_servers.other]",
				`command = "keep-me"`,
			},
			wantSectionN: 1,
		},
		{
			name: "preserves comments and every other section",
			initial: "# Comment at the top\n" +
				"# Another comment\n" +
				"\n" +
				"model = \"sonnet\"\n" +
				"\n" +
				"# Comment before sandbox\n" +
				"[sandbox]\n" +
				"sandbox_type = \"docker\"\n" +
				"\n" +
				"# Comment after sandbox\n" +
				"[hooks]\n" +
				"state = \"enabled\"\n",
			id: "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"# Comment at the top",
				"# Another comment",
				"model = \"sonnet\"",
				"# Comment before sandbox",
				"[sandbox]",
				"# Comment after sandbox",
				"[hooks]",
				"state = \"enabled\"",
				"[mcp_servers.pandorx]",
			},
		},
		{
			name:    "creates the file when missing",
			initial: "",
			id:      "pandorx",
			entries: map[string]string{
				"command": "pandorx",
				"args":    `["mcp", "stdio"]`,
			},
			wantContains: []string{
				"[mcp_servers.pandorx]",
				`command = "pandorx"`,
			},
			expectMissing: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "config.toml")
			if !tc.expectMissing {
				if err := os.WriteFile(configPath, []byte(tc.initial), 0o600); err != nil {
					t.Fatalf("failed to write initial config: %v", err)
				}
			}
			writer := &CodexTOMLMCPWriter{}
			if err := writer.Write(configPath, tc.id, tc.entries); err != nil {
				t.Fatalf("failed to write MCP section: %v", err)
			}
			data, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatalf("failed to read config: %v", err)
			}
			content := string(data)
			for _, want := range tc.wantContains {
				if !strings.Contains(content, want) {
					t.Fatalf("expected %q in config:\n%s", want, content)
				}
			}
			for _, unwanted := range tc.wantNot {
				if strings.Contains(content, unwanted) {
					t.Fatalf("did not expect %q in config:\n%s", unwanted, content)
				}
			}
			if tc.wantSectionN > 0 {
				count := 0
				for _, line := range strings.Split(content, "\n") {
					if line == "[mcp_servers."+tc.id+"]" {
						count++
					}
				}
				if count != tc.wantSectionN {
					t.Fatalf("expected %d [mcp_servers.%s] sections, got %d:\n%s", tc.wantSectionN, tc.id, count, content)
				}
			}
			// Everything that is not the written block must survive.
			if !tc.expectMissing {
				for _, line := range strings.Split(tc.initial, "\n") {
					if strings.Contains(line, "old") || strings.Contains(line, "[mcp_servers.pandorx]") {
						continue
					}
					if strings.TrimSpace(line) == "" {
						continue
					}
					if !strings.Contains(content, line) {
						t.Fatalf("original line %q was lost:\n%s", line, content)
					}
				}
			}
		})
	}
}

func TestCodexTOMLMCPWriterIdempotent(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	initial := "# Model configuration\nmodel = \"sonnet\"\n"
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	entries := map[string]string{
		"command": "pandorx",
		"args":    `["mcp", "stdio"]`,
	}
	writer := &CodexTOMLMCPWriter{}
	if err := writer.Write(configPath, "pandorx", entries); err != nil {
		t.Fatalf("first write failed: %v", err)
	}
	first, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	if err := writer.Write(configPath, "pandorx", entries); err != nil {
		t.Fatalf("second write failed: %v", err)
	}
	second, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("second write changed the file:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
	count := 0
	for _, line := range strings.Split(string(second), "\n") {
		if line == "[mcp_servers.pandorx]" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 [mcp_servers.pandorx] section, got %d", count)
	}
	if !strings.Contains(string(second), "model = \"sonnet\"") {
		t.Fatalf("original 'model' key was lost")
	}
}

func TestCodexTOMLMCPWriterCollapsesDuplicates(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	initial := "model = \"sonnet\"\n\n[mcp_servers.pandorx]\ncommand = \"first\"\n\n[mcp_servers.other]\ncommand = \"keep\"\n\n[mcp_servers.pandorx]\ncommand = \"second\"\n"
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	writer := &CodexTOMLMCPWriter{}
	if err := writer.Write(configPath, "pandorx", map[string]string{
		"command": "pandorx",
		"args":    `["mcp", "stdio"]`,
	}); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	content := string(data)
	count := 0
	for _, line := range strings.Split(content, "\n") {
		if line == "[mcp_servers.pandorx]" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 [mcp_servers.pandorx] section, got %d:\n%s", count, content)
	}
	if !strings.Contains(content, "[mcp_servers.other]") || !strings.Contains(content, `command = "keep"`) {
		t.Fatalf("other server was lost:\n%s", content)
	}
}

func TestCodexTOMLMCPWriterRemove(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		id      string
		wantIns []string
		wantOut []string
	}{
		{
			name:    "removes only the matching section",
			initial: "model = \"sonnet\"\n\n[mcp_servers.pandorx]\ncommand = \"pandorx\"\n\n[mcp_servers.other]\ncommand = \"keep\"\n\n[sandbox]\n",
			id:      "pandorx",
			wantIns: []string{"model = \"sonnet\"", "[mcp_servers.other]", `command = "keep"`, "[sandbox]"},
			wantOut: []string{"[mcp_servers.pandorx]"},
		},
		{
			name:    "missing section is a no-op",
			initial: "model = \"sonnet\"\n",
			id:      "pandorx",
			wantIns: []string{"model = \"sonnet\""},
		},
		{
			name:    "quoted header is removed too",
			initial: "model = \"sonnet\"\n\n[mcp_servers.\"pandorx\"]\ncommand = \"pandorx\"\n",
			id:      "pandorx",
			wantIns: []string{"model = \"sonnet\""},
			wantOut: []string{"pandorx]"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(configPath, []byte(tc.initial), 0o600); err != nil {
				t.Fatalf("failed to write initial config: %v", err)
			}
			writer := &CodexTOMLMCPWriter{}
			if err := writer.Remove(configPath, tc.id); err != nil {
				t.Fatalf("remove failed: %v", err)
			}
			data, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatalf("failed to read config: %v", err)
			}
			content := string(data)
			for _, want := range tc.wantIns {
				if !strings.Contains(content, want) {
					t.Fatalf("expected %q to survive:\n%s", want, content)
				}
			}
			for _, unwanted := range tc.wantOut {
				if strings.Contains(content, unwanted) {
					t.Fatalf("did not expect %q after remove:\n%s", unwanted, content)
				}
			}
		})
	}
}
