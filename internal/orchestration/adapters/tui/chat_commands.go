package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// isPlannerCommand reports whether the input is addressed to /planner.
//
// The command names a role and not a phase: the planner is the one that
// writes the plan, so asking for a plan is asking the planner. The method's
// phases are not commands (ADR 0013), and a role is.
//
// The command is a word and not a prefix: "/planning" is not "/planner".
func isPlannerCommand(input string) bool {
	cmd := strings.ToLower(strings.TrimSpace(input))
	return cmd == "/planner" || strings.HasPrefix(cmd, "/planner ")
}

// isRetiredPlanCommand reports whether the input is addressed to /plan.
//
// /plan was the name of a phase, and the phase is not something the person
// types. The command that asks for a plan is the one that names the role
// that writes it.
//
// The word boundary is what keeps "/planner" out of this one.
func isRetiredPlanCommand(input string) bool {
	cmd := strings.ToLower(strings.TrimSpace(input))
	return cmd == "/plan" || strings.HasPrefix(cmd, "/plan ")
}

// handleQuickCommand processes actions prefixed with ! or / (e.g. !clear, /modelos, /mcp, /detectar).
func (m Model) handleQuickCommand(input string) (bool, Model, tea.Cmd) {
	cmd := strings.ToLower(input)
	if isPlannerCommand(cmd) {
		// The planner is a role: asking for a plan is asking the planner,
		// and the decision about the plan that waits is about the same
		// plan.
		model, actionCmd := m.handlePlannerCommand(input)
		return true, model, actionCmd
	}
	if isRetiredPlanCommand(cmd) {
		m.Chat.StatusMsg = "«/plan» ya no es un comando: era el nombre de una fase. Pide el plan al planner con «/planner <tarea>» y decide el plan pendiente con «/planner approve|changes|reject»."
		return true, m, nil
	}

	// Clear action: !clear, /clear, clear, cls
	if cmd == "!clear" || cmd == "/clear" || cmd == "clear" || cmd == "cls" {
		m.Chat.Messages = nil
		m.Chat.Input.Reset()
		m.Chat.StatusMsg = "Historial limpiado."
		for i := range m.Chat.Steps {
			m.Chat.Steps[i].Status = "idle"
			m.Chat.Steps[i].Details = ""
		}
		return true, m, nil
	}

	// Fast jump to Providers / API Keys configuration
	if cmd == "!providers" || cmd == "!proveedores" || cmd == "/providers" || cmd == "/proveedores" || cmd == "/keys" {
		m.Chat.Input.Reset()
		m.Screen = ScreenProviders
		m.Previous = ScreenChat
		return true, m, nil
	}

	// Project Onboarding Wizard (the 8 architectural stages)
	if cmd == "!init" || cmd == "/init" || cmd == "/wizard" || cmd == "!wizard" {
		m.Chat.Input.Reset()
		m.Chat.Wizard.Active = true
		m.Chat.Wizard.Stage = 0
		m.Chat.Wizard.Cursor = 0
		m.Chat.Wizard.Answers = make(map[string]string)
		m.Chat.StatusMsg = "Selecciona una opción con ↑/↓ y presiona Enter para avanzar."
		return true, m, nil
	}

	// Fast jump to Models configuration
	if cmd == "!models" || cmd == "!modelos" || cmd == "/models" || cmd == "/modelos" || cmd == "/config" {
		m.Chat.Input.Reset()
		m.Screen = ScreenModels
		m.Previous = ScreenChat
		return true, m, m.modelsCmd()
	}

	// Fast jump to MCP servers
	if cmd == "!mcp" || cmd == "/mcp" {
		m.Chat.Input.Reset()
		m.Screen = ScreenMCPServers
		m.Previous = ScreenChat
		return true, m, m.mcpServersCmd()
	}

	// Fast jump to Skills
	if cmd == "!skills" || cmd == "/skills" {
		m.Chat.Input.Reset()
		m.Screen = ScreenSkills
		m.Previous = ScreenChat
		return true, m, m.skillsCmd()
	}

	// Fast jump to Detection
	if cmd == "!detect" || cmd == "/detect" || cmd == "/detectar" {
		m.Chat.Input.Reset()
		m.Screen = ScreenDetection
		m.Previous = ScreenChat
		m.Detection = Detection{Loading: true}
		return true, m, m.detectCmd()
	}

	return false, m, nil
}

// handlePlannerCommand addresses the planner role.
//
// Two things are addressed to the planner: a task, which starts the formal
// flow —the plan the planner writes waits for the human— and the human's
// decision about the plan that is already waiting.
//
// A task is not a phase shortcut. The flow runs until its first gate, and
// what the implementer does with the plan is a decision the person takes
// there, not something this command decides.
func (m Model) handlePlannerCommand(input string) (Model, tea.Cmd) {
	trimmed := strings.TrimSpace(input)
	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		if m.Chat.PendingPlan != nil {
			m.Chat.StatusMsg = "Uso: /planner approve | /planner changes <comentarios> | /planner reject"
			return m, nil
		}
		m.Chat.StatusMsg = "No hay un plan pendiente de decisión. Pide un plan con /planner <tarea>."
		return m, nil
	}

	switch strings.ToLower(fields[1]) {
	case "approve", "reject", "changes", "request_changes":
		return m.handlePlanDecision(trimmed, fields)
	}

	// A task for the planner. A plan that waits has to be decided first:
	// two plans in the air are two plans nobody decided.
	task := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
	return m.startRequirement(task)
}

// checkpointIdentity names the proposal a decision applies to: its lineage,
// its task and its revision.
//
// The identity travels with every message of the mechanism: a decision taken
// from another conversation must be recognizable as such, and "Plan" alone
// does not say which plan was approved.
func checkpointIdentity(lineageID, task string, revision int) string {
	identity := fmt.Sprintf("lineage %s · revisión %d", lineageID, revision)
	if task = strings.TrimSpace(task); task != "" {
		identity += " · tarea " + task
	}
	return identity
}

// handlePlanDecision registers the human's decision about the pending plan.
//
// The decision is explicit and attributable: it answers "¿aprobó la
// persona?" about an artifact that was persisted, and the natural language
// is a bad witness for that (ADR 0013).
func (m Model) handlePlanDecision(trimmed string, fields []string) (Model, tea.Cmd) {
	if m.Chat.PendingPlan == nil {
		m.Chat.StatusMsg = "No hay un plan pendiente de decisión. Pide un plan con /planner <tarea>."
		return m, nil
	}
	if strings.TrimSpace(m.Chat.PendingPlan.Task) == "" {
		// A checkpoint without the task of the flow cannot be decided:
		// the runtime compares the task and would reject the decision
		// with a message about the flow and not about the plan.
		m.Chat.StatusMsg = "El plan pendiente no recuerda la tarea de la que vino, así que no se puede decidir. Pide un plan nuevo con /planner <tarea>."
		return m, nil
	}
	if m.Requirements == nil {
		m.Chat.StatusMsg = "No hay un ejecutor PDD configurado."
		return m, nil
	}
	decision := strings.ToLower(fields[1])
	feedback := ""
	if decision == "changes" || decision == "request_changes" {
		decision = "request_changes"
		if len(fields) < 3 {
			m.Chat.StatusMsg = "Para pedir cambios, agrega los comentarios: /planner changes <comentarios>"
			return m, nil
		}
		feedback = strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]+" "+fields[1]))
	} else if decision != "approve" && decision != "reject" {
		m.Chat.StatusMsg = "Acción de plan desconocida. Usa approve, changes o reject. Para pedir un flujo formal, escribe REQ-XX: <pedido>."
		return m, nil
	} else if len(fields) != 2 {
		m.Chat.StatusMsg = "La acción approve/reject no acepta argumentos adicionales."
		return m, nil
	}
	m.Chat.Messages = append(m.Chat.Messages, ChatMessage{Role: "user", Content: trimmed})
	m.Chat.Input.Reset()
	m.Chat.Running = true
	m.Chat.StatusMsg = "Registrando decisión humana sobre el plan..."
	m.decidePlanRow(decision, m.Chat.PendingPlan.Revision)
	return m, m.runRequirementCmd(RequirementRequest{
		Task: m.Chat.PendingPlan.Task, LineageID: m.Chat.PendingPlan.LineageID,
		UserMessage:  trimmed,
		PlanDecision: decision, PlanRevision: m.Chat.PendingPlan.Revision,
		PlanFeedback: feedback,
	})
}

// flowFailedDetail is the short detail the monitor shows on the row that was
// running when the flow failed.
//
// The whole error lives in the status line and in the conversation. The row
// has three lines at most, and the badge already says "FALLO".
const flowFailedDetail = "El flujo falló"

// planRejectedDetail is the detail the monitor shows on the planner row when
// the person rejected the plan.
const planRejectedDetail = "Plan rechazado por la persona"

// planApprovedDetail is the detail the monitor shows on the planner row when
// the person approved the plan.
const planApprovedDetail = "Plan aprobado por la persona"

// decidePlanRow writes the human's decision on the orchestrator row.
//
// The plan does not wait and work at the same time: once the person
// decided, the orchestrator row is no longer "ESPERANDO". An approved plan is
// done, a rejected plan is done, and a plan with requested changes is being
// written again.
func (m *Model) decidePlanRow(decision string, revision int) {
	if len(m.Chat.Steps) == 0 {
		return
	}
	switch decision {
	case "approve":
		m.Chat.Steps[0].Status = "completed"
		m.Chat.Steps[0].Details = planApprovedDetail
		if len(m.Chat.Steps) > 1 {
			m.Chat.Steps[1].Status = "running"
		}
	case "request_changes":
		m.Chat.Steps[0].Status = "running"
		m.Chat.Steps[0].Details = fmt.Sprintf("Plan revisión %d; cambios solicitados", revision)
	case "reject":
		m.Chat.Steps[0].Status = "completed"
		m.Chat.Steps[0].Details = planRejectedDetail
	}
}

// failRunningStep marks the row that was running as failed.
//
// The row that was running is the one that failed: the flow executes the
// roles one at a time, so at most one row is ever running. When no row was
// running —the failure happened before any role started— no row is marked.
// Marking the first one would be a lie in the other direction.
func (m *Model) failRunningStep(detail string) {
	for i := range m.Chat.Steps {
		if m.Chat.Steps[i].Status == "running" {
			m.Chat.Steps[i].Status = "failed"
			m.Chat.Steps[i].Details = detail
			return
		}
	}
}

// planDecisionDetail says what the person decided about the plan.
//
// The terminal state does not say it: "invalidated" is also the state of a
// run that failed to seal or ran out of budget, and a rejected plan is not
// the same thing as a flow that stopped for another reason. Only the
// decision says it, and when there was none the row keeps no detail.
func planDecisionDetail(decision string) string {
	if decision == "reject" {
		return planRejectedDetail
	}
	return ""
}

// planArtifactStatus writes the context of the run as the plan of the work
// item and returns the status line the screen shows.
//
// The artifact is a trace and not a gate: a tree that cannot be written is
// reported in the status line, and the run that already finished is not
// undone by it.
func (m Model) planArtifactStatus(msg flowCompletedMsg) string {
	const done = "Flujo completado exitosamente."
	if m.Reports == nil || strings.TrimSpace(msg.Task) == "" {
		return done
	}
	body := msg.Plan
	if strings.TrimSpace(body) == "" {
		body = msg.Summary
	}
	path, err := m.Reports.Save(context.Background(), orchdomain.Artifact{
		WorkItem: msg.Task,
		Stage:    orchdomain.ArtifactStagePlan,
		Title:    "Planificación",
		Body:     body,
		Meta:     flowMeta(msg),
	})
	if err != nil {
		return "Flujo completado, pero el artefacto no se pudo escribir: " + err.Error()
	}
	return "Flujo completado. Artefacto: " + path
}

// flowMeta is the provenance of the run: what answered, with what model
// and at what cost.
func flowMeta(msg flowCompletedMsg) []orchdomain.ArtifactMeta {
	var meta []orchdomain.ArtifactMeta
	if msg.Provider != "" {
		meta = append(meta, orchdomain.ArtifactMeta{Key: "provider", Value: msg.Provider})
	}
	if msg.Model != "" {
		meta = append(meta, orchdomain.ArtifactMeta{Key: "model", Value: msg.Model})
	}
	meta = append(meta,
		orchdomain.ArtifactMeta{Key: "tokens_in", Value: strconv.Itoa(msg.TokensIn)},
		orchdomain.ArtifactMeta{Key: "tokens_out", Value: strconv.Itoa(msg.TokensOut)},
		orchdomain.ArtifactMeta{Key: "cost_usd", Value: strconv.FormatFloat(msg.CostUSD, 'f', 6, 64)},
	)
	return meta
}
