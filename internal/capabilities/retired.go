package capabilities

// RetiredMCPServers returns the MCP servers pandorx used to offer and does
// not offer anymore.
//
// The seed is additive: taking a capability out of the menu does not take it
// out of the catalog of the machines that already have it. The retirement is
// what does, and it needs to know what the capability looked like when
// pandorx offered it.
//
// A catalog that holds one of them **untouched** —the same record, field by
// field, that pandorx shipped— gets it retired: it was pandorx's, not the
// person's. A catalog that holds one of them **edited** keeps it: the moment
// the person changes it, it is hers, and the seed says so instead of
// deleting her work.
func RetiredMCPServers() []MCPServer {
	retired := []MCPServer{
		{
			ID:          "deepwiki",
			Version:     "1.0.0",
			Description: "A wiki generated from the code of a public repository: it navigates, it is not the authority.",
			Source:      "mcp.deepwiki.com",
			Transport:   MCPTransportHTTP,
			URL:         "https://mcp.deepwiki.com/mcp",
			Capabilities: []string{
				"read_wiki_structure",
				"read_wiki_contents",
				"ask_question",
			},
		},
	}
	for _, server := range knownMCPServers() {
		retired = append(retired, server)
		if server.ID == "pandorx" {
			continue // retired as shipped: Pandorx is CLI-only
		}
		switch server.ID {
		case "dbhub":
			legacy := server
			legacy.Recommended = false
			legacy.Binary = "dbhub"
			legacy.Dependencies = []string{"npm"}
			legacy.InstallCommand = "npm install -g @bytebase/dbhub"
			legacy.Command = []string{"pandorx", "mcp", "dbhub"}
			retired = append(retired, legacy)
			legacy.Command = []string{"dbhub"} // Before aadfdb6.
			retired = append(retired, legacy)
			server.Command = []string{"dbhub"}
		case "context7":
			server.Dependencies, server.InstallCommand, server.Command = nil, "", nil
			retired = append(retired, server)
			server.Recommended = false // Before 4f39189.
		default:
			// Provisioning evolved in 8625f5d, 07bb1c3, 717676c and 984ace5.
			switch server.ID {
			case "engram":
				server.Dependencies, server.InstallCommand = nil, ""
				retired = append(retired, server)
				server.InstallCommand = "npm install -g engram"
			case "codegraph":
				legacy := server
				legacy.Dependencies = []string{"npm"}
				legacy.InstallCommand = "npm install -g @colbymchenry/codegraph"
				retired = append(retired, legacy)
				server.InstallCommand = "npm install -g @codegraph/cli"
				retired = append(retired, server)
			}
			server.Dependencies = nil
			retired = append(retired, server)
			server.Binary, server.InstallCommand = "", ""
			retired = append(retired, server)
			server.Recommended = false
		}
		retired = append(retired, server)
	}
	return retired
}

// RetiredSkills returns the skills pandorx used to offer and does not offer
// anymore. The rule is the one of the retired MCP servers: untouched goes,
// edited stays.
func RetiredSkills() []Skill {
	return []Skill{}
}
