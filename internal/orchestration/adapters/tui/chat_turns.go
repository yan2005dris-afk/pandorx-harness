package tui

import (
	"context"
	"fmt"
)

// formalUserTurn is the turn the person wrote to start or decide a flow: the
// requirement or the explicit decision.
//
// It carries the identity the chat knows when the turn happens. A new
// requirement does not know its lineage yet: the lineage is born with the plan
// and is not invented here (ADR 0041 D3).
func formalUserTurn(request RequirementRequest) (ChatMessage, bool) {
	if request.UserMessage == "" {
		return ChatMessage{}, false
	}
	return ChatMessage{
		Role: "user", Content: request.UserMessage,
		TaskID: request.Task, LineageID: request.LineageID,
	}, true
}

// formalPlanTurn is the assistant turn that presents a plan waiting for a
// decision, with the identity of the checkpoint it belongs to.
func formalPlanTurn(msg flowCompletedMsg) ChatMessage {
	identity := checkpointIdentity(msg.LineageID, msg.Task, msg.PlanRevision)
	content := fmt.Sprintf("Plan (%s):\n\n%s", identity, msg.Plan)
	if msg.PlanReview != nil {
		content += renderPlanReviewFindings(msg.PlanReview)
	}
	content += "\n\nDecidí explícitamente: `/planner approve`, `/planner changes <comentarios>` o `/planner reject`."
	return ChatMessage{Role: "assistant", Content: content, TaskID: msg.Task, LineageID: msg.LineageID}
}

// formalResultTurn is the assistant turn that closes a finished flow.
func formalResultTurn(msg flowCompletedMsg) ChatMessage {
	return ChatMessage{Role: "assistant", Content: msg.Summary, TaskID: msg.Task, LineageID: msg.LineageID}
}

// formalErrorTurn is the assistant turn that reports a flow that did not
// finish. It is persisted like any other turn: a conversation that keeps the
// question and loses the failure is a conversation that lies.
func formalErrorTurn(msg flowCompletedMsg) ChatMessage {
	return ChatMessage{
		Role: "assistant", Content: "Error al ejecutar el flujo: " + msg.Err.Error(),
		TaskID: msg.Task, LineageID: msg.LineageID,
	}
}

// formalTurns returns the assistant turns a finished flow writes to its
// conversation, in order.
func formalTurns(msg flowCompletedMsg) []ChatMessage {
	switch {
	case msg.Err != nil:
		return []ChatMessage{formalErrorTurn(msg)}
	case msg.AwaitingPlanApproval:
		return []ChatMessage{formalPlanTurn(msg)}
	default:
		return []ChatMessage{formalResultTurn(msg)}
	}
}

// saveFormalTurns persists the turns of a formal flow in its conversation.
//
// The store is handed the identity each turn carries and never completes it:
// a turn without identity is a valid turn (ADR 0041 D3).
func saveFormalTurns(ctx context.Context, conversations Conversations, sessionID string, turns []ChatMessage) error {
	for _, turn := range turns {
		turn.Formal = true
		if err := conversations.SaveMessage(ctx, sessionID, turn, TurnProvenance{}); err != nil {
			return fmt.Errorf("no se pudo guardar el turno formal: %w", err)
		}
	}
	return nil
}
