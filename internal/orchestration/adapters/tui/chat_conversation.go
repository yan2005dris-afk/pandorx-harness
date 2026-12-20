package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// conversationalResponseMsg delivers the answer of the conversational
// orchestrator.
type conversationalResponseMsg struct {
	Response string
	Err      error
	// Turn is the provenance of the answer: who answered, and what it
	// cost.
	Turn TurnProvenance
	// SessionID is the orchestrator session the answer belongs to. It is
	// empty when the provider keeps no session.
	SessionID string
	// PersistErr is the failure of saving the conversation. The answer is
	// delivered anyway: a store that cannot be written does not un-say
	// what the orchestrator answered.
	PersistErr error
	// SessionDropped reports that the session that did not answer was
	// dropped: the next turn starts a new one instead of failing the same
	// way.
	SessionDropped bool
	// Truncated reports that the bound cut the history that was replayed.
	Truncated bool
}

// conversationalPrompt is what the orchestrator reads to answer the person.
//
// The instruction is the same in every turn: a provider that keeps no session
// of its own only sees the last turn, and the one that keeps one is told the
// same thing every time.
//
// What the provider can do is NOT said here: the chat does not know it, and
// the orchestrator adapter does. It appends the capability it knows, so the
// model is never told it can read the project when it cannot.
func conversationalPrompt(input string) string {
	return fmt.Sprintf("Eres el Orquestador de pandorx. Conversas con la persona y coordinas; el Planner prepara el plan, el Implementer ejecuta solo tras aprobación explícita y el Reviewer revisa. El Verifier de sandbox es una evaluación externa, no un rol del producto. Si el usuario plantea una idea, ayúdalo a madurarla y, cuando esté lista, pídele que la formalice como 'REQ-XX: <pedido>'.\n\nMensaje del usuario: %s", input)
}

// conversationHistory returns the prior turns of the conversation, bounded by
// tokens.
//
// A provider with a session of its own ignores the history and continues its
// own; one without it needs the history to keep the thread, and it must not
// cost more than the conversation is worth. Every turn keeps its persisted id,
// role and order: a system turn stays system and nothing is paraphrased (ADR
// 0045 D3).
//
// The second result reports that the bound cut the thread: the person is told,
// because a model that forgot answers wrong.
func (m Model) conversationHistory() ([]run_flow.Turn, bool) {
	messages := m.Chat.Messages
	turns := make([]run_flow.Turn, 0, len(messages))
	for _, msg := range messages {
		role := msg.Role
		if role == "" {
			role = "user"
		}
		turns = append(turns, run_flow.Turn{
			ID: msg.ID, Role: role, Content: msg.Content,
			Sequence: msg.Sequence, Formal: msg.Formal,
		})
	}
	bounded := run_flow.BoundHistory(turns, run_flow.DefaultHistoryBudgetTokens)
	return bounded, len(bounded) < len(turns)
}

// orchestratorStatus describes the turn that just happened: who answered,
// whether the thread survived, what the provider can do, and what it cost.
func orchestratorStatus(turn TurnProvenance, sessionID string, truncated bool) string {
	who := "orchestrator"
	if turn.Provider != "" {
		who = turn.Provider
	}
	if turn.Model != "" {
		who += " · " + turn.Model
	}
	session := "sesión: sin sesión (el hilo se reenvía)"
	switch {
	case turn.SessionResumed:
		session = "sesión: viva"
	case sessionID != "":
		session = "sesión: abierta"
	}
	workspace := "workspace: no"
	if turn.Workspace {
		workspace = "workspace: sí"
	}
	status := fmt.Sprintf("%s · %s · %s\n%d/%d tokens · $%.4f · %dms",
		who, session, workspace, turn.TokensIn, turn.TokensOut, turn.CostUSD, turn.DurationMs)
	if truncated {
		status += " · historial recortado"
	}
	return status
}

// activeScope is the conversation of the work the chat is in: a waiting plan
// or a running flow names its task; without one, the general thread is used.
func (m Model) activeScope() ConversationScope {
	if plan := m.Chat.PendingPlan; plan != nil && plan.Task != "" {
		return ConversationScope{TaskID: plan.Task, LineageID: plan.LineageID}
	}
	return m.Chat.Conversation
}

// runConversationalChatCmd asks the orchestrator to answer the person, in the
// session the conversation shares, and persists what the turn produced.
//
// The session is read from the store when the chat does not hold one yet:
// that is how a reopened chat resumes the thread it left.
func (m Model) runConversationalChatCmd(input string, history []run_flow.Turn, truncated bool) tea.Cmd {
	orchestrator := m.Orchestrator
	conversations := m.Conversations
	scope := m.activeScope()
	session := m.Chat.ProviderSessionID
	return func() tea.Msg {
		if orchestrator == nil {
			return conversationalResponseMsg{Err: fmt.Errorf("no hay un orquestador conversacional configurado")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		var persistErr error
		var stored *orchestration.ProviderSession
		chatSessionID := ""
		if conversations != nil {
			id, err := conversations.SessionID(ctx, scope)
			if err != nil {
				return conversationalResponseMsg{Err: fmt.Errorf("la conversación del workspace: %w", err)}
			}
			chatSessionID = id
			stored, err = conversations.ProviderSession(ctx, chatSessionID)
			if err != nil {
				return conversationalResponseMsg{Err: fmt.Errorf("la sesión del orquestador: %w", err)}
			}
			if session == "" && stored != nil {
				session = stored.ID
			}
			if err := conversations.SaveMessage(ctx, chatSessionID, ChatMessage{
				Role: "user", Content: input,
				TaskID: scope.TaskID, LineageID: scope.LineageID,
			}, TurnProvenance{}); err != nil {
				persistErr = fmt.Errorf("no se pudo guardar el mensaje: %w", err)
			}
		}

		// The adapter verifies the stored handle against its owner, provider
		// and model before sending it: another one is a typed refusal, never
		// a silent new session (ADR 0048 D4). A legacy handle has no metadata
		// to verify; it is adopted after a successful turn (D3).
		turn, err := orchestrator.Complete(ctx, run_flow.ProviderRequest{
			Prompt:        conversationalPrompt(input),
			SessionID:     session,
			SessionOwner:  orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: chatSessionID},
			StoredSession: stored,
			History:       history,
		})
		if err != nil {
			// Only a session the provider no longer knows (or one already
			// closed) is retired: a transient failure keeps it, and a foreign
			// one stays for when the role returns to its provider and model
			// (ADR 0048 D7).
			retired := orchestration.RetireProviderSession(err)
			if retired {
				retireProviderSession(ctx, conversations, chatSessionID, err, &persistErr)
			}
			return conversationalResponseMsg{Err: err, PersistErr: persistErr, SessionDropped: retired}
		}

		provenance := TurnProvenance{
			Provider: turn.Provider, Model: turn.Model,
			TokensIn: turn.Response.TokensIn, TokensOut: turn.Response.TokensOut,
			CostUSD: turn.Response.CostUSD, DurationMs: turn.Response.DurationMs,
			SessionResumed: turn.Response.SessionResumed,
			Workspace:      turn.Workspace,
		}
		// A provider that keeps no session answers without one: the thread
		// is kept by replaying the history.
		sessionID := turn.Response.SessionID

		// Only a successful turn with an answer id adopts or keeps an
		// identity; a resume never rewrites it (ADR 0048 D2-D3). A turn that
		// answers with another id replaces the stored one explicitly: the old
		// handle is closed before the new identity is stored, so two never
		// stay active for one owner (D5).
		if stored != nil && stored.ID != sessionID && conversations != nil && chatSessionID != "" {
			if err := conversations.CloseProviderSession(ctx, chatSessionID, orchestration.SessionCloseReplaced); err != nil {
				persistErr = fmt.Errorf("no se pudo cerrar la sesión anterior: %w", err)
			} else {
				// The old handle is closed: the turn's answer is the only
				// identity left to adopt.
				stored, session = nil, ""
			}
		}
		identity := stored
		if sessionID == "" {
			identity = nil
		} else if chatSessionID != "" && (stored == nil || stored.ID == sessionID) {
			adopted, adoptErr := orchestration.AdoptProviderSession(stored, session, sessionID,
				orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: chatSessionID},
				turn.Provider, turn.Model, time.Now().UTC())
			if adoptErr != nil {
				persistErr = fmt.Errorf("no se pudo adoptar la sesión: %w", adoptErr)
			} else {
				identity = adopted
			}
		}

		if conversations != nil && chatSessionID != "" && identity != stored {
			if err := conversations.SetProviderSession(ctx, chatSessionID, identity); err != nil {
				persistErr = fmt.Errorf("no se pudo guardar la sesión: %w", err)
			}
		}
		if conversations != nil && chatSessionID != "" {
			if err := conversations.SaveMessage(ctx, chatSessionID, ChatMessage{
				Role: "assistant", Content: turn.Response.Output,
				TaskID: scope.TaskID, LineageID: scope.LineageID,
			}, provenance); err != nil {
				persistErr = fmt.Errorf("no se pudo guardar la respuesta: %w", err)
			}
		}

		return conversationalResponseMsg{
			Response:   turn.Response.Output,
			Turn:       provenance,
			SessionID:  sessionID,
			PersistErr: persistErr,
			Truncated:  truncated,
		}
	}
}

// retireProviderSession closes the stored handle only when the failure
// retires it (expired or closed), never on a transient or foreign one: the
// closure leaves a tombstone instead of dropping it in silence (ADR 0048 D5,
// D7).
func retireProviderSession(ctx context.Context, conversations Conversations, chatSessionID string, err error, persistErr *error) {
	if !orchestration.RetireProviderSession(err) || conversations == nil || chatSessionID == "" {
		return
	}
	cause := orchestration.SessionCloseExpired
	if errors.Is(err, orchestration.ErrSessionClosed) {
		cause = orchestration.SessionCloseRequested
	}
	if dropErr := conversations.CloseProviderSession(ctx, chatSessionID, cause); dropErr != nil {
		*persistErr = fmt.Errorf("no se pudo cerrar la sesión: %w", dropErr)
	}
}

// conversationLoadedMsg carries the conversation the chat shows when it
// opens.
type conversationLoadedMsg struct {
	messages []ChatMessage
	// scope is the conversation the messages belong to.
	scope ConversationScope
	// pendingPlan is the proposal of this conversation that waits for a
	// decision.
	pendingPlan *PendingPlan
	// pendingErr reports that the pending proposal could not be recovered,
	// for example because more than one waits in the same conversation.
	pendingErr error
	err        error
}

// loadConversationCmd reads the persisted conversation the chat opens, so a
// chat that was closed and reopened shows the thread it left.
//
// The general thread is the entry point and is never rewritten: its proposal
// is recovered first. Otherwise the task conversations are asked for a
// waiting plan, most recently updated first, and the one that has it becomes
// active.
func (m Model) loadConversationCmd() tea.Cmd {
	conversations := m.Conversations
	if conversations == nil || len(m.Chat.Messages) > 0 {
		return nil
	}
	requirements := m.Requirements
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		scopes := []StoredConversation{{}}
		if requirements != nil {
			stored, err := conversations.Scopes(ctx)
			if err != nil {
				return conversationLoadedMsg{err: err}
			}
			scopes = append(scopes, stored...)
		}

		active := ConversationScope{}
		sessionID := ""
		var pending *PendingPlan
		var pendingErr error
		for _, stored := range scopes {
			scope := stored.Scope
			id := stored.SessionID
			if id == "" {
				resolved, err := conversations.SessionID(ctx, scope)
				if err != nil {
					return conversationLoadedMsg{err: err}
				}
				id = resolved
			}
			if sessionID == "" {
				active, sessionID = scope, id
			}
			if requirements == nil {
				continue
			}
			plan, err := requirements.PendingCheckpoint(ctx, PendingScope{ChatSessionID: id})
			if err != nil {
				if pendingErr == nil {
					pendingErr = err
					active, sessionID = scope, id
				}
				continue
			}
			if plan != nil {
				pending, active, sessionID = plan, scope, id
				break
			}
		}
		if pending != nil {
			pendingErr = nil
		}

		messages, err := conversations.Messages(ctx, sessionID)
		if err != nil {
			return conversationLoadedMsg{err: err}
		}
		return conversationLoadedMsg{messages: messages, scope: active, pendingPlan: pending, pendingErr: pendingErr}
	}
}

// runRequirementCmd delegates formal requirements and plan decisions to the
// configured PDD flow runner. It never fabricates a successful execution.
//
// The active conversation is resolved before the flow runs, so the lineage is
// bound to the conversation that opened the plan (ADR 0041 D2).
//
// This is the only writer of formal turns: the person's turn is stored before
// the flow and the assistant's turn when it finishes, in the same conversation
// and in order. The update handler only displays what this command stored; it
// never writes the same turn again.
func (m Model) runRequirementCmd(request RequirementRequest) tea.Cmd {
	runner := m.Requirements
	conversations := m.Conversations
	scope := m.activeScope()
	return func() tea.Msg {
		if runner == nil {
			return flowCompletedMsg{Err: fmt.Errorf("PDD flow runner is not configured"), Task: request.Task, LineageID: request.LineageID}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		sessionID := ""
		var persistErr error
		if conversations != nil {
			id, err := conversations.SessionID(ctx, scope)
			if err != nil {
				return flowCompletedMsg{Err: fmt.Errorf("la conversación de la tarea: %w", err), Task: request.Task, LineageID: request.LineageID}
			}
			sessionID = id
			request.ChatSessionID = id
			if turn, ok := formalUserTurn(request); ok {
				if err := saveFormalTurns(ctx, conversations, sessionID, []ChatMessage{turn}); err != nil {
					persistErr = err
				}
			}
		}

		result, err := runner.RunRequirement(ctx, request)
		lineageID := result.LineageID
		if lineageID == "" {
			lineageID = request.LineageID
		}
		completed := flowCompletedMsg{
			Err: err, Summary: result.Summary, LineageID: lineageID, State: result.State,
			Plan: result.Plan, PlanRevision: result.PlanRevision,
			AwaitingPlanApproval: result.AwaitingPlanApproval,
			PlanReview:           result.PlanReview,
			Task:                 request.Task,
			PlanDecision:         request.PlanDecision,
			PersistErr:           persistErr,
		}
		if conversations != nil && sessionID != "" {
			if saveErr := saveFormalTurns(ctx, conversations, sessionID, formalTurns(completed)); saveErr != nil && completed.PersistErr == nil {
				completed.PersistErr = saveErr
			}
		}
		return completed
	}
}

// summarizeWizardProfileCmd sends the complete 8-stage profile to MiniMax/LLM to produce the refined plan.
func (m Model) summarizeWizardProfileCmd() tea.Cmd {
	config := m.Config
	answers := m.Chat.Wizard.Answers
	return func() tea.Msg {
		var minimaxKey string
		if config != nil {
			minimaxKey, _ = config.GetAPIKey(context.Background(), "minimax")
		}

		profileText := "Perfil de Onboarding de las 8 Etapas recolectadas:\n"
		for k, v := range answers {
			profileText += fmt.Sprintf("- %s: %s\n", k, v)
		}

		if minimaxKey != "" {
			provider := minimax.NewProvider(minimaxKey)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			prompt := fmt.Sprintf("Eres el Orquestador y Arquitecto Senior de pandorx. El usuario completó el Wizard de Onboarding de 8 etapas. Analiza sus respuestas y genera un reporte ejecutivo de afinamiento de arquitectura, destacando: 1. Entidades de Dominio Core, 2. Bounded Contexts y límites del sistema, 3. El primer ciclo vertical prioritario a implementar con pandorx.\n\n%s", profileText)
			resp, err := provider.Complete(ctx, run_flow.ProviderRequest{
				Model:  wizardSummaryModel(ctx, config),
				Prompt: prompt,
			})
			if err != nil {
				return conversationalResponseMsg{
					Err: fmt.Errorf("minimax wizard summary: %w", err),
				}
			}
			return conversationalResponseMsg{
				Response: resp.Output,
			}
		}

		return conversationalResponseMsg{
			Response: "Perfil de arquitectura consolidado:\n" + profileText + "\nListo para formalizar el primer ciclo con REQ-XX: <pedido>.",
		}
	}
}

// wizardSummaryModel is the model the summary of the wizard runs on.
//
// The wizard talks to MiniMax, so the model has to be one MiniMax serves.
// The model of the orchestrator is used when it is one of them, and the
// adapter decides otherwise: the id that was written here was retired by
// the provider, and the failure arrived at the API with a message nobody
// could act on.
func wizardSummaryModel(ctx context.Context, config Configurator) string {
	if config == nil {
		return ""
	}
	assignments, err := config.GetRoleAssignments(ctx)
	if err != nil {
		return ""
	}
	catalog, err := config.GetCombinedCatalog(ctx)
	if err != nil {
		return ""
	}
	for _, entry := range catalog {
		if entry.ID == assignments.OrchestratorModel && entry.Provider == governance.ProviderMiniMax {
			return entry.ID
		}
	}
	return ""
}
