package apply_skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	fsadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
)

// AssignAgentMCP edits the machine-scope MCP configuration of one agent and
// records the override only after the native configuration has been updated.
func (s *Service) AssignAgentMCP(ctx context.Context, id agents.AgentID, ids []string, req Request) error {
	manifestMutation.Lock()
	defer manifestMutation.Unlock()
	if !req.IsMultiProviderDelegationEnabled() {
		return errors.New("la delegación entre proveedores está desactivada")
	}
	manifest, _, err := s.manifest.Read(ctx)
	if err != nil {
		return err
	}
	home, err := s.env.HomeDir()
	if err != nil {
		return err
	}
	plan, err := s.planFor(id, home)
	if err != nil {
		return err
	}
	servers, err := s.catalog.ListMCPServers(ctx)
	if err != nil {
		return err
	}
	targets := &manifest.Global.Targets
	overrides := make(map[agents.AgentID][]string, len(targets.AgentMCPServers)+1)
	for key, list := range targets.AgentMCPServers {
		overrides[key] = list
	}
	overrides[id] = append([]string{}, ids...)
	targets.AgentMCPServers = overrides

	req.Scopes = []Scope{ScopeMachine}
	undo := &undoList{}
	record := manifest.Global.Published[id]
	record.MCPServers, err = s.reconcileAgentMCP(req, plan, servers, targets.MCPServersForAgent(id), record.MCPServers, &Report{}, undo)
	if err != nil {
		return undo.rollback(err)
	}
	if req.DryRun {
		return nil
	}
	published := make(map[agents.AgentID]agents.PublishedAgent, len(manifest.Global.Published)+1)
	for key, item := range manifest.Global.Published {
		published[key] = item
	}
	published[id] = record
	manifest.Global.Published = published
	if !slices.Contains(targets.Agents, id) {
		targets.Agents = append(slices.Clone(targets.Agents), id)
	}
	manifest.Version = 2
	if err := s.manifest.Write(ctx, manifest); err != nil {
		return undo.rollback(fmt.Errorf("guardar el manifiesto: %w", err))
	}
	return nil
}

func (s *Service) reconcileAgentMCP(req Request, plan agentPlan, servers []governance.MCPServer, ids []string, previous []agents.PublishedMCPServer, report *Report, undo *undoList) ([]agents.PublishedMCPServer, error) {
	targets, skipped := s.mcpTargets(req, plan)
	if len(targets) == 0 && len(skipped) != 0 {
		return nil, errors.New(skipped[0].Reason)
	}
	report.Skipped = append(report.Skipped, skipped...)
	for _, id := range ids {
		if !slices.ContainsFunc(servers, func(server governance.MCPServer) bool { return server.ID == id }) {
			return nil, fmt.Errorf("servidor MCP %q ausente del catálogo", id)
		}
	}

	var records []agents.PublishedMCPServer
	activeServers := make(map[string]bool, len(servers))
	for _, server := range servers {
		activeServers[server.ID] = true
	}
	for _, old := range previous {
		if !activeServers[old.ID] || !slices.ContainsFunc(targets, func(target mcpTarget) bool { return target.Path == old.Target }) {
			records = append(records, old)
		}
	}
	for _, target := range targets {
		if err := s.assertWritableMCP(plan, target); err != nil {
			return nil, err
		}
		original, err := os.ReadFile(target.Path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		oldByID := map[string]agents.PublishedMCPServer{}
		for _, old := range previous {
			if old.Target == target.Path {
				oldByID[old.ID] = old
			}
		}
		inspect, err := inspectMCPEntries(target.Format, original)
		if err != nil {
			return nil, fmt.Errorf("leer %s: %w", target.Path, err)
		}
		for _, id := range ids {
			if current, exists := inspect(id); exists && (oldByID[id].Digest == "" || oldByID[id].Digest != current) {
				return nil, fmt.Errorf("el servidor %q en %s tiene configuración ajena o modificada", id, target.Path)
			}
		}

		var stale []agents.PublishedMCPServer
		for _, old := range previous {
			if old.Target != target.Path || slices.Contains(ids, old.ID) || !activeServers[old.ID] {
				continue
			}
			current, exists := inspect(old.ID)
			if exists && old.Digest != "" && current == old.Digest {
				stale = append(stale, old)
			}
		}
		if len(stale) != 0 {
			removed, skipped, err := s.removeMCPServersFrom(req, plan.id, target.Format, target.Path, stale, undo)
			if err != nil {
				return nil, err
			}
			report.Removed = append(report.Removed, removed...)
			report.Skipped = append(report.Skipped, skipped...)
		}
		if len(ids) != 0 {
			pubs, err := s.publishMCPServersIn(req, plan.id, plan, target, servers, slices.Clone(ids), undo)
			if err != nil {
				return nil, err
			}
			records = append(records, recordMCPPublications(report, pubs)...)
		}
	}
	return records, nil
}

func unavailableRetiredMCPServerIDs(servers []governance.MCPServer) map[string]bool {
	active := make(map[string]bool, len(servers))
	for _, server := range servers {
		active[server.ID] = true
	}
	retired := make(map[string]bool)
	for _, server := range governance.RetiredMCPServers() {
		if !active[server.ID] {
			retired[server.ID] = true
		}
	}
	return retired
}

func mergeMCPServerRecords(previous, published []agents.PublishedMCPServer) []agents.PublishedMCPServer {
	records := slices.Clone(previous)
	for _, next := range published {
		replaced := false
		for i, old := range records {
			if old.ID == next.ID && old.Target == next.Target {
				records[i] = next
				replaced = true
				break
			}
		}
		if !replaced {
			records = append(records, next)
		}
	}
	return records
}

func (s *Service) preserveRetiredMCP(
	req Request,
	plan agentPlan,
	servers []governance.MCPServer,
	selected []string,
	previous []agents.PublishedMCPServer,
	report *Report,
) []agents.PublishedMCPServer {
	unavailable := unavailableRetiredMCPServerIDs(servers)
	if len(unavailable) == 0 || len(previous) == 0 {
		return previous
	}
	targets, _ := s.mcpTargets(req, plan)
	targetByPath := make(map[string]bool, len(targets))
	for _, target := range targets {
		targetByPath[target.Path] = true
	}
	for _, record := range previous {
		if !unavailable[record.ID] || !targetByPath[record.Target] {
			continue
		}
		if record.ID == ownMCPServerID && slices.ContainsFunc(report.Skipped, func(item Skipped) bool {
			return item.Agent == plan.id && item.Skill == record.ID
		}) {
			continue
		}
		reason := "the retired MCP server has an ambiguous historical selection; ownership was retained without changing or restoring its native entry"
		if slices.Contains(selected, record.ID) {
			reason = "the selected MCP server is no longer in the catalog; ownership was retained without changing its native entry, and missing entries will not be restored automatically"
		}
		report.Skipped = append(report.Skipped, Skipped{Agent: plan.id, Skill: record.ID, Reason: reason})
	}
	return previous
}

func recordMCPPublications(report *Report, pubs []PublicationMCP) []agents.PublishedMCPServer {
	report.PublishedMCP = append(report.PublishedMCP, pubs...)
	var records []agents.PublishedMCPServer
	for _, pub := range pubs {
		records = append(records, agents.PublishedMCPServer{ID: pub.Server, Target: pub.Target,
			Scope: string(pub.Scope), Digest: pub.Digest, Created: pub.Created})
	}
	return records
}

func inspectMCPEntries(format mcpFormat, contents []byte) (func(string) (string, bool), error) {
	if format == mcpFormatCodexTOML {
		return func(id string) (string, bool) {
			current, _ := entryDigestFromCodexTOML(contents, id)
			return current, fsadapter.ExtractBlock(contents, id) != nil
		}, nil
	}
	var document map[string]any
	if len(contents) != 0 {
		if err := json.Unmarshal(contents, &document); err != nil {
			return nil, err
		}
	}
	section, ok := document[string(format)].(map[string]any)
	if _, exists := document[string(format)]; exists && !ok {
		return nil, fmt.Errorf("sección %q inválida", format)
	}
	return func(id string) (string, bool) {
		raw, exists := section[id]
		if format == mcpFormatJSONMCP {
			current, _ := entryDigestFromJSONMCP(document, id)
			return current, exists
		}
		if fields, ok := raw.(map[string]any); ok {
			for key := range fields {
				switch key {
				case "command", "args", "url", "type", "env":
				default:
					return "", exists
				}
			}
		}
		current, _ := entryDigestFromJSONServers(document, id)
		return current, exists
	}, nil
}

// ownMCPServerID is the MCP server Pandorx used to publish for itself.
const ownMCPServerID = "pandorx"

// retireOwnMCPServer takes Pandorx's own MCP server out of the agent's MCP
// files: Pandorx is driven through its CLI now, and an entry that launches
// `pandorx mcp stdio` would fail once that command is gone. Only an entry
// that is still the one Pandorx published goes; an entry the person edited
// stays and is reported. Every other server is left as it is.
func (s *Service) retireOwnMCPServer(req Request, id agents.AgentID, previous []agents.PublishedMCPServer, report *Report, undo *undoList) ([]agents.PublishedMCPServer, error) {
	mech, ok := mechanisms[id]
	if !ok || mech.mcpConfigFile == "" {
		return previous, nil
	}
	byTarget := map[string][]agents.PublishedMCPServer{}
	var targets []string
	var kept []agents.PublishedMCPServer
	for _, record := range previous {
		if record.ID != ownMCPServerID {
			continue
		}
		if _, seen := byTarget[record.Target]; !seen {
			targets = append(targets, record.Target)
		}
		byTarget[record.Target] = append(byTarget[record.Target], record)
	}
	if len(targets) == 0 {
		return previous, nil
	}
	stays := map[string]bool{} // targets whose own entry was edited
	for _, target := range targets {
		removals, skipped, err := s.removeMCPServersFrom(req, id, mech.mcpFormat, target, byTarget[target], undo)
		if err != nil {
			return nil, err
		}
		report.Removed = append(report.Removed, removals...)
		report.Skipped = append(report.Skipped, skipped...)
		for _, removal := range removals {
			if removal.Action == ActionKept {
				stays[removal.Target] = true
			}
		}
	}
	for _, record := range previous {
		if record.ID != ownMCPServerID || stays[record.Target] {
			kept = append(kept, record)
		}
	}
	return kept, nil
}
