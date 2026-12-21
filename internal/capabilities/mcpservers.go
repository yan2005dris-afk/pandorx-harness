package capabilities

// RecommendedMCPServers returns the curated external MCP servers Pandorx
// recommends for interactive installation (context7, codegraph, dbhub).
func RecommendedMCPServers() []MCPServer {
	var out []MCPServer
	for _, s := range knownMCPServers() {
		if s.Recommended && s.ID != "pandorx" {
			out = append(out, s)
		}
	}
	return out
}

// knownMCPServers returns the current and historical builtin definitions.
//
// Historical entries remain here so migration can identify records Pandorx
// managed before external MCP catalog support is removed.
func knownMCPServers() []MCPServer {
	return []MCPServer{
		{
			ID:             "context7",
			Version:        "4.4.4",
			Description:    "The documentation of the libraries, versioned: the example is the one of the version you use.",
			Source:         "npm:@upstash/context7-mcp",
			Recommended:    true,
			Transport:      MCPTransportHTTP,
			URL:            "https://mcp.context7.com/mcp",
			Dependencies:   []string{"npx"},
			InstallCommand: "npx ctx7@latest setup",
			Command:        []string{"npx", "-y", "@upstash/context7-mcp"},
			Capabilities: []string{
				"resolve-library-id",
				"query-docs",
			},
		},
		{
			ID:          "engram",
			Version:     "3.4.0",
			Description: "The memory that survives the sessions: what the agent learned yesterday, it knows today.",
			Source:      "engram",
			Recommended: false,
			Transport:   MCPTransportStdio,
			Binary:      "engram",
			// Engram is a Go binary from the Gentleman-Programming ecosystem.
			// The official install path uses `go install` on the v3 module line.
			Dependencies:   []string{"go"},
			InstallCommand: "go install github.com/Gentleman-Programming/engram/v3/cmd/engram@latest",
			Command:        []string{"engram", "mcp", "--tools=agent"},
			Capabilities: []string{
				"mem_save",
				"mem_search",
				"mem_context",
			},
		},
		{
			ID:          "pandorx",
			Version:     "0.1.0",
			Description: "Ours: the server that lets an agent delegate the work to another agent.",
			Source:      "pandorx",
			Recommended: true,
			Transport:   MCPTransportStdio,
			Binary:      "pandorx",
			// InstallCommand left empty: pandorx is the binary that is
			// already running. Installing it from inside itself makes no
			// sense; the person installs it from its own release channel.
			InstallCommand: "",
			Command:        []string{"pandorx", "mcp", "stdio"},
			Capabilities: []string{
				"next_task",
				"delegate",
			},
		},
		{
			ID:          "codegraph",
			Version:     "1.6.2",
			Description: "The index of your code: the symbols, who calls them and what they touch.",
			Source:      "codegraph",
			Recommended: true,
			Transport:   MCPTransportStdio,
			Binary:      "codegraph",
			// CodeGraph bundles its own Node runtime — nothing to compile,
			// no native build, works the same everywhere. The installer puts
			// `codegraph` on PATH; open a new terminal before the next step.
			// See: https://github.com/colbymchenry/codegraph
			Dependencies:   []string{"npm"},
			InstallCommand: "npm install -g @colbymchenry/codegraph",
			Command:        []string{"codegraph", "serve", "--mcp"},
			Capabilities: []string{
				"codegraph_explore",
			},
		},
		{
			ID:          "codebase-memory",
			Version:     "0.12.1",
			Description: "Another index of your code, as a knowledge graph: the same questions, another way.",
			Source:      "codebase-memory-mcp",
			Recommended: false,
			Transport:   MCPTransportStdio,
			Binary:      "codebase-memory-mcp",
			// WARNING: InstallCommand not verified against the official npm
			// registry. "codebase-memory-mcp" may not be the correct package
			// name. Confirm against https://npmjs.com before using in
			// production.
			Dependencies:   []string{"npm"},
			InstallCommand: "npm install -g codebase-memory-mcp",
			Command:        []string{"codebase-memory-mcp"},
			Capabilities: []string{
				"search_graph",
				"trace_path",
				"get_code_snippet",
				"query_graph",
			},
		},
		{
			ID:             "dbhub",
			Version:        "0.1.0",
			Description:    "Database queries for relational databases: PostgreSQL, MySQL, SQLite.",
			Source:         "@bytebase/dbhub",
			Recommended:    true,
			Transport:      MCPTransportStdio,
			Binary:         "npx",
			Dependencies:   []string{"npx"},
			InstallCommand: "npx -y @bytebase/dbhub@latest --transport stdio",
			Command:        []string{"npx", "-y", "@bytebase/dbhub@latest", "--transport", "stdio"},
			Capabilities: []string{
				"dbhub_query",
				"dbhub_tables",
			},
		},
	}
}
