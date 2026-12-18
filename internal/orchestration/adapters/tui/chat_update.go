package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// isRequirement checks whether the input explicitly requests executing a formal flow or cycle.
func isRequirement(text string) bool {
	lower := strings.ToLower(text)
	// The formal flow is requested with a requirement identifier. The phase
	// shortcuts are gone: the phase belongs to the orchestrator, and what the
	// human asks for is a requirement, not a phase.
	return strings.HasPrefix(lower, "req-")
}

// updateChat handles keyboard events and messages for the chat screen.
func (m Model) updateChat(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		// When the interactive wizard is active
		if m.Chat.Wizard.Active {
			q := m.Chat.Wizard.Questions[m.Chat.Wizard.Stage]
			switch msg.String() {
			case "esc":
				m.Chat.Wizard.Active = false
				m.Chat.StatusMsg = "Wizard cancelado."
				return m, nil
			case "up", "k":
				if m.Chat.Wizard.Cursor > 0 {
					m.Chat.Wizard.Cursor--
				}
				return m, nil
			case "down", "j":
				if m.Chat.Wizard.Cursor < len(q.Options)-1 {
					m.Chat.Wizard.Cursor++
				}
				return m, nil
			case "enter":
				selectedOpt := q.Options[m.Chat.Wizard.Cursor]
				m.Chat.Wizard.Answers[q.ID] = selectedOpt.Label
				m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
					Role:    "user",
					Content: fmt.Sprintf("[%s] %s", q.Title, selectedOpt.Label),
				})

				// Advance to next stage or finish
				m.Chat.Wizard.Stage++
				m.Chat.Wizard.Cursor = 0
				if m.Chat.Wizard.Stage >= len(m.Chat.Wizard.Questions) {
					m.Chat.Wizard.Active = false
					m.Chat.Running = true
					m.Chat.StatusMsg = "El Orquestador está sintetizando el perfil de arquitectura..."
					return m, m.summarizeWizardProfileCmd()
				}
				return m, nil
			}
			return m, nil
		}

		switch msg.String() {
		case "pgup", "ctrl+u":
			m.Chat.ScrollToBottom = false
			m.Chat.Scroll -= 10
			m.clampChatScroll()
			return m, nil
		case "pgdown", "ctrl+d":
			m.Chat.ScrollToBottom = false
			m.Chat.Scroll += 10
			m.clampChatScroll()
			return m, nil
		case "up":
			m.Chat.ScrollToBottom = false
			m.Chat.Scroll -= 3
			m.clampChatScroll()
			return m, nil
		case "down":
			m.Chat.ScrollToBottom = false
			m.Chat.Scroll += 3
			m.clampChatScroll()
			return m, nil
		case "tab":
			if m.Chat.SideTab == SidePanelKanban {
				m.Chat.SideTab = SidePanelLiveFeed
			} else {
				m.Chat.SideTab = SidePanelKanban
			}
			return m, nil
		case "esc":
			if !m.Chat.Running {
				m.popScreen()
				return m, nil
			}
		case "enter":
			if m.Chat.Running {
				return m, nil
			}
			val := strings.TrimSpace(m.Chat.Input.Value())
			if val == "" {
				return m, nil
			}

			// Handle special quick action / terminal commands (! or /)
			if handled, model, cmd := m.handleQuickCommand(val); handled {
				return model, cmd
			}

			// Check conversational vs requirement execution
			if !isRequirement(val) {
				// The history is taken before the new message joins the
				// conversation: the turn that answers it must not find
				// itself among the answers.
				history, truncated := m.conversationHistory()
				m.Chat.CurrentTask = val
				m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
					Role:    "user",
					Content: val,
				})
				m.Chat.Input.Reset()
				m.Chat.Running = true
				m.Chat.StatusMsg = "El Orquestador está respondiendo..."
				return m, m.runConversationalChatCmd(val, history, truncated)
			}

			return m.startRequirement(val)
		}

	case agentLiveLineMsg:
		if msg.Role != "" {
			m.Chat.LiveRole = msg.Role
		}
		clean := strings.TrimRight(msg.Line, "\r\n")
		if clean != "" {
			m.Chat.LiveLines = append(m.Chat.LiveLines, clean)
			if len(m.Chat.LiveLines) > 200 {
				m.Chat.LiveLines = m.Chat.LiveLines[len(m.Chat.LiveLines)-200:]
			}
		}
		return m, nil

	case stepProgressMsg:
		if msg.StepIndex >= 0 && msg.StepIndex < len(m.Chat.Steps) {
			m.Chat.Steps[msg.StepIndex].Status = msg.Status
			m.Chat.Steps[msg.StepIndex].Details = msg.Details
			if msg.Status == "completed" && msg.StepIndex+1 < len(m.Chat.Steps) {
				m.Chat.Steps[msg.StepIndex+1].Status = "running"
			}
		}
		return m, nil

	case flowCompletedMsg:
		m.Chat.Running = false
		if msg.Err != nil {
			m.Chat.StatusMsg = "Fallo en la ejecución: " + msg.Err.Error()
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:    "assistant",
				Content: "Error al ejecutar el flujo: " + msg.Err.Error(),
			})
			m.failRunningStep(flowFailedDetail)
		} else if msg.AwaitingPlanApproval {
			m.Chat.Conversation = ConversationScope{TaskID: msg.Task, LineageID: msg.LineageID}
			m.Chat.PendingPlan = &PendingPlan{LineageID: msg.LineageID, Revision: msg.PlanRevision, Task: msg.Task}
			m.Chat.Steps[0].Status = "awaiting"
			m.Chat.Steps[0].Details = fmt.Sprintf("Plan revisión %d; esperando aprobación", msg.PlanRevision)
			identity := checkpointIdentity(msg.LineageID, msg.Task, msg.PlanRevision)
			planContent := fmt.Sprintf("Plan (%s):\n\n%s", identity, msg.Plan)
			// S3: Render PlanReview findings alongside the plan when available.
			if msg.PlanReview != nil {
				planContent += renderPlanReviewFindings(msg.PlanReview)
			}
			planContent += "\n\nDecidí explícitamente: `/planner approve`, `/planner changes <comentarios>` o `/planner reject`."
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:      "assistant",
				Content:   planContent,
				LineageID: msg.LineageID,
			})
			artifactStatus := m.planArtifactStatus(flowCompletedMsg{Summary: msg.Plan, Task: msg.Task})
			m.Chat.StatusMsg = fmt.Sprintf("Esperando decisión sobre el plan · %s. %s", identity, artifactStatus)
		} else {
			m.Chat.PendingPlan = nil
			// The task is done: the chat returns to the general thread,
			// which keeps its own provider session.
			m.Chat.Conversation = ConversationScope{}
			m.Chat.ProviderSessionID = ""
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:    "assistant",
				Content: msg.Summary,
			})
			if msg.State == "invalidated" {
				m.Chat.Steps[0].Status = "completed"
				if msg.PlanDecision != "" {
					m.Chat.Steps[0].Details = planDecisionDetail(msg.PlanDecision)
				}
				for i := 1; i < len(m.Chat.Steps); i++ {
					m.Chat.Steps[i].Status = "idle"
				}
			} else {
				for i := range m.Chat.Steps {
					m.Chat.Steps[i].Status = "completed"
				}
			}
			if msg.State == "invalidated" {
				m.Chat.StatusMsg = msg.Summary
			} else {
				m.Chat.StatusMsg = m.planArtifactStatus(msg)
			}
		}
		m.Chat.ScrollToBottom = true
		return m, nil

	case conversationLoadedMsg:
		if msg.err != nil {
			m.Chat.StatusMsg = "No se pudo leer la conversación guardada: " + msg.err.Error()
			return m, nil
		}
		m.Chat.Conversation = msg.scope
		if msg.scope.TaskID != "" {
			// The provider session of another conversation must not leak
			// into the task thread: it is read from its own store.
			m.Chat.ProviderSessionID = ""
		}
		if len(msg.messages) > 0 {
			m.Chat.Messages = msg.messages
		}
		if msg.pendingErr != nil {
			// More than one proposal can wait in the same conversation:
			// choosing the last one would decide a plan nobody looked at.
			m.Chat.StatusMsg = "No se pudo recuperar el plan pendiente: " + msg.pendingErr.Error()
			return m, nil
		}
		if msg.pendingPlan != nil && m.Chat.PendingPlan == nil {
			m.Chat.PendingPlan = msg.pendingPlan
			m.Chat.Steps[0].Status = "awaiting"
			m.Chat.Steps[0].Details = fmt.Sprintf("revisión %d (reanudada)", msg.pendingPlan.Revision)
			for i := 1; i < len(m.Chat.Steps); i++ {
				m.Chat.Steps[i].Status = "idle"
			}
			identity := checkpointIdentity(msg.pendingPlan.LineageID, msg.pendingPlan.Task, msg.pendingPlan.Revision)
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:      "assistant",
				Content:   "Plan pendiente recuperado · " + identity + ". Decidí con `/planner approve`, `/planner changes <comentarios>` o `/planner reject`.",
				LineageID: msg.pendingPlan.LineageID,
			})
			m.Chat.StatusMsg = "Plan pendiente · " + identity
		}
		return m, nil

	case conversationalResponseMsg:
		m.Chat.Running = false
		if msg.Err != nil {
			failure := "Fallo del Orquestador: " + msg.Err.Error()
			if msg.SessionDropped {
				// The session that did not answer is dropped: the next turn
				// starts a new one instead of failing exactly the same way.
				m.Chat.ProviderSessionID = ""
				failure = "La sesión anterior no existe o no responde: abrí una nueva. " + msg.Err.Error()
			}
			m.Chat.StatusMsg = failure
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:    "assistant",
				Content: "Error del Orquestador: " + msg.Err.Error(),
			})
		} else {
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:    "assistant",
				Content: msg.Response,
			})
			if msg.Turn.Provider != "" {
				// A turn that names a provider owns the session state. The
				// wizard's answer does not, and must not close the session
				// of a conversation in progress.
				m.Chat.LastTurn = msg.Turn
				m.Chat.ProviderSessionID = msg.SessionID
				m.Chat.StatusMsg = orchestratorStatus(msg.Turn, msg.SessionID, msg.Truncated)
			}
			if msg.PersistErr != nil {
				m.Chat.StatusMsg += " · " + msg.PersistErr.Error()
			}
		}
		m.Chat.ScrollToBottom = true
		return m, nil
	}

	var cmd tea.Cmd
	m.Chat.Input, cmd = m.Chat.Input.Update(msg)
	return m, cmd
}

// startRequirement begins the formal flow for a task.
//
// The request is shown, the monitor resets, and the flow runs until its
// first gate: the plan the planner wrote waits for the human.
//
// A plan that waits is decided first: a second flow would leave two plans in
// the air and nobody would know which one a decision answers.
func (m Model) startRequirement(task string) (Model, tea.Cmd) {
	if m.Chat.PendingPlan != nil {
		pending := m.Chat.PendingPlan
		message := "Hay un plan pendiente de decisión · " +
			checkpointIdentity(pending.LineageID, pending.Task, pending.Revision) +
			": /planner approve | /planner changes <comentarios> | /planner reject"
		m.Chat.Messages = append(m.Chat.Messages, ChatMessage{Role: "assistant", Content: message, LineageID: pending.LineageID})
		m.Chat.StatusMsg = message
		return m, nil
	}
	m.Chat.CurrentTask = task
	m.Chat.Conversation = ConversationScope{TaskID: task}
	m.Chat.ProviderSessionID = ""
	m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
		Role:    "user",
		Content: task,
	})
	m.Chat.Input.Reset()

	// A role that cannot run is said before the flow starts: a flow that
	// stops halfway leaves the person with a lineage and no answer.
	if blocks := m.roleBlocks(); len(blocks) > 0 {
		for _, block := range blocks {
			m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
				Role:    "assistant",
				Content: blockMessage(block),
			})
		}
		m.Chat.StatusMsg = blockStatus(blocks[0])
		return m, nil
	}

	if m.Requirements == nil {
		m.Chat.Messages = append(m.Chat.Messages, ChatMessage{Role: "assistant", Content: "No hay un ejecutor PDD configurado; no se simuló la ejecución."})
		m.Chat.StatusMsg = "Flujo PDD no configurado."
		return m, nil
	}
	m.Chat.Running = true
	m.Chat.StatusMsg = "Ejecutando flujo PDD..."

	// Reset and start first step
	for i := range m.Chat.Steps {
		m.Chat.Steps[i].Status = "idle"
		m.Chat.Steps[i].Details = ""
	}
	m.Chat.Steps[0].Status = "running"
	m.Chat.Steps[0].Details = "Coordinando el requerimiento..."

	return m, m.runRequirementCmd(RequirementRequest{Task: task})
}

// renderPlanReviewFindings formats PlanReview findings for display alongside
// the plan in the TUI checkpoint. It shows a clean badge when there are no
// findings, or a numbered list when there are.
func renderPlanReviewFindings(pr *orchestration.PlanReviewResult) string {
	if pr == nil || !pr.Valid {
		return ""
	}
	if len(pr.Findings) == 0 {
		return "\n\n✅ Revisión temprana: sin hallazgos."
	}
	var b strings.Builder
	b.WriteString("\n\n⚠️ Hallazgos de la revisión temprana del plan:\n")
	for i, f := range pr.Findings {
		b.WriteString(fmt.Sprintf("  %d. [%s] %s\n     Resultado esperado: %s\n", i+1, f.SpecRef, f.MissingScenario, f.ExpectedResult))
	}
	return b.String()
}
