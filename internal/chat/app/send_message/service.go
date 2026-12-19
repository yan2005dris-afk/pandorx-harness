package send_message

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
)

const defaultRecallBudgetTokens = 1200

// memoryRecall is the shared project-memory retrieval port used by chat.
type memoryRecall interface {
	Recall(context.Context, string, int, recall.Options) (recall.Result, error)
	RecordUsed(context.Context, []recall.Used) error
}

// Service coordinates dispatching conversational turns to run_flow and capturing responses.
type Service struct {
	repo      ChatRepository
	runner    FlowRunner
	recall    memoryRecall
	compactor *compact_context.CompactService
}

// NewService wires the application service to its persistence port and
// the flow runner. A nil runner means the service runs in persistence-only mode.
func NewService(repo ChatRepository, runner FlowRunner, memory ...memoryRecall) *Service {
	svc := &Service{
		repo:      repo,
		runner:    runner,
		compactor: compact_context.NewCompactService(nil),
	}
	if len(memory) > 0 {
		svc.recall = memory[0]
	}
	return svc
}

func appendRecallToTask(task string, result recall.Result, recallErr error) string {
	var blocks []string
	if contextBlock := run_flow.FormatRetrievedContext(result.Context); contextBlock != "" {
		blocks = append(blocks, contextBlock)
	}
	notice := strings.TrimSpace(result.Notice)
	if recallErr != nil {
		notice = "Project memory recall is unavailable: " + recallErr.Error()
	}
	if notice != "" {
		blocks = append(blocks, "[Aviso de memoria]: "+notice)
	}
	if len(blocks) == 0 {
		return task
	}
	return strings.TrimSpace(task) + "\n\n" + strings.Join(blocks, "\n\n")
}

func recordRecallLineage(lineage *orchestration.Lineage, result recall.Result, recallErr error) {
	if lineage == nil {
		return
	}
	if len(result.Used) > 0 {
		used := make([]orchestration.MemoryRecall, 0, len(result.Used))
		for _, item := range result.Used {
			used = append(used, orchestration.MemoryRecall{ID: item.ID, Score: item.Score})
		}
		lineage.RecordMemoryRecall(used)
	}
	notice := strings.TrimSpace(result.Notice)
	if recallErr != nil {
		notice = "Project memory recall is unavailable: " + recallErr.Error()
	}
	if notice != "" {
		lineage.RecordMemoryRecallFailure(notice)
	}
}

// SaveMessage persists a chat message, including optional provider provenance.
func (s *Service) SaveMessage(ctx context.Context, msg *chat.ChatMessage) error {
	if msg == nil {
		return fmt.Errorf("chat send_message: message is nil")
	}
	if err := s.repo.SaveMessage(ctx, msg); err != nil {
		return fmt.Errorf("chat send_message: persist message: %w", err)
	}
	return nil
}

// ListMessages returns messages for a session in created_at ascending
// order. limit <= 0 returns every message.
func (s *Service) ListMessages(ctx context.Context, sessionID string, limit int) ([]chat.ChatMessage, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("chat send_message: sessionID is required")
	}
	return s.repo.ListMessages(ctx, sessionID, limit)
}

// SendRequest bundles the inputs needed to dispatch a conversational turn through run_flow.
type SendRequest struct {
	SessionID string
	Content   string
	// TaskID is the optional board task this turn belongs to. It is
	// persisted on the messages when the caller knows it, and stays empty
	// otherwise: the chat never invents a task identity.
	TaskID          string
	FlowPath        string
	RoleAssignments governance.RoleAssignments
	WorkspaceDir    string
	Providers       []run_flow.Provider
	Sink            run_flow.LineageSink
	StorePath       string
	// MaxContextTokens overrides the model window used for compaction
	// budget. Zero resolves from the catalog for the orchestrator model.
	MaxContextTokens int
	// ModelContextWindows maps a model id to its context window, so each
	// role of the dispatched flow is bounded by its own model (ADR 0045 D5).
	ModelContextWindows map[string]int
	// CompactionThresholdRatio overrides the trigger ratio. Zero uses
	// governance.DefaultCompactionThresholdRatio.
	CompactionThresholdRatio float64
	// OnCompaction, when non-nil, receives the compaction event/result.
	OnCompaction func(compact_context.CompactionResult)
}

// SendResult is the user/assistant pair returned by Send.
type SendResult struct {
	User      chat.ChatMessage
	Assistant chat.ChatMessage
	Lineage   *orchestration.Lineage // nil when the service has no runner wired
	// Compacted reports whether compaction ran before dispatch.
	Compacted bool
	// Compaction holds the details when Compacted is true.
	Compaction *compact_context.CompactionResult
}

// resolveMaxContextTokens returns the override when set, otherwise the
// catalog window for modelID, otherwise a conservative 128k default.
func resolveMaxContextTokens(modelID string, override int) int {
	if override > 0 {
		return override
	}
	for _, e := range governance.DefaultModelCatalog() {
		if e.ID == modelID && e.MaxContextTokens > 0 {
			return e.MaxContextTokens
		}
	}
	return 128000
}

// maybeCompact runs the compactor when the incoming message is /compact or
// the session budget crosses the threshold. It sees the replay view, not the
// raw store, and persists the artifact that replaces its range (ADR 0045 D4).
func (s *Service) maybeCompact(ctx context.Context, req SendRequest) (*compact_context.CompactionResult, bool, error) {
	ratio := req.CompactionThresholdRatio
	if ratio <= 0 {
		ratio = governance.DefaultCompactionThresholdRatio
	}
	maxTokens := resolveMaxContextTokens(req.RoleAssignments.OrchestratorModel, req.MaxContextTokens)
	manual := compact_context.IsCompactCommand(req.Content)
	history, err := s.repo.ListMessages(ctx, req.SessionID, 0)
	if err != nil {
		return nil, manual, fmt.Errorf("chat send_message: list history for compaction: %w", err)
	}
	compactor := s.compactor
	if compactor == nil {
		compactor = compact_context.NewCompactService(nil)
	}
	var res compact_context.CompactionResult
	if manual {
		res = compactor.ManualCompact(compact_context.EffectiveMessages(history), maxTokens, ratio)
	} else {
		res = compactor.Compact(compact_context.EffectiveMessages(history), maxTokens, ratio)
	}
	if !res.Triggered {
		if manual {
			// The command is answered even when there is nothing to
			// summarize, so the person gets the reason.
			return &res, manual, nil
		}
		return nil, manual, nil
	}
	if res.Artifact == nil || res.Artifact.Compaction == nil {
		return nil, manual, fmt.Errorf("chat send_message: compaction produced no artifact")
	}
	if err := s.repo.ReplaceRange(ctx, res.Artifact); err != nil {
		return nil, manual, fmt.Errorf("chat send_message: persist compaction artifact: %w", err)
	}
	if req.OnCompaction != nil {
		req.OnCompaction(res)
	}
	return &res, manual, nil
}

// Send persists a user message in the given session, invokes the flow
// runtime, and persists an assistant message that summarizes the lineage.
func (s *Service) Send(ctx context.Context, req SendRequest) (*SendResult, error) {
	if req.SessionID == "" {
		return nil, fmt.Errorf("chat send_message: sessionID is required")
	}
	if req.Content == "" {
		return nil, fmt.Errorf("chat send_message: content is required")
	}

	// Automatic/manual compaction trigger (S4), before dispatch.
	compaction, manual, err := s.maybeCompact(ctx, req)
	if err != nil {
		return nil, err
	}
	if manual {
		// Manual /compact: answer the command without dispatching a flow;
		// a compaction that could not reduce the context says why.
		userID, err := chat.NewChatMessageID()
		if err != nil {
			return nil, fmt.Errorf("chat send_message: new user id: %w", err)
		}
		userMsg := &chat.ChatMessage{
			SessionID: req.SessionID,
			ID:        userID,
			Role:      chat.ChatRoleUser,
			Content:   req.Content,
			TaskID:    req.TaskID,
			CreatedAt: time.Now().UTC(),
			Schema:    chat.ChatSchema,
		}
		if err := s.repo.SaveMessage(ctx, userMsg); err != nil {
			return nil, fmt.Errorf("chat send_message: persist user: %w", err)
		}
		assistantID, _ := chat.NewChatMessageID()
		ack := &chat.ChatMessage{
			SessionID: req.SessionID,
			ID:        assistantID,
			Role:      chat.ChatRoleAssistant,
			TaskID:    req.TaskID,
			CreatedAt: time.Now().UTC(),
			Schema:    chat.ChatSchema,
		}
		compacted := compaction != nil && compaction.Triggered
		if compacted {
			ack.Content = fmt.Sprintf("Contexto compactado: %d turno(s) reemplazados por %s.",
				len(compaction.Artifact.Compaction.Replaces), compaction.Artifact.ID)
		} else {
			reason := "no hay nada que resumir"
			if compaction != nil && compaction.Reason != "" {
				reason = compaction.Reason
			}
			ack.Content = "No se compactó: " + reason
		}
		if err := s.repo.SaveMessage(ctx, ack); err != nil {
			return nil, fmt.Errorf("chat send_message: persist assistant: %w", err)
		}
		return &SendResult{User: *userMsg, Assistant: *ack, Compacted: compacted, Compaction: compaction}, nil
	}

	userID, err := chat.NewChatMessageID()
	if err != nil {
		return nil, fmt.Errorf("chat send_message: new user id: %w", err)
	}
	userMsg := &chat.ChatMessage{
		SessionID: req.SessionID,
		ID:        userID,
		Role:      chat.ChatRoleUser,
		Content:   req.Content,
		TaskID:    req.TaskID,
		CreatedAt: time.Now().UTC(),
		Schema:    chat.ChatSchema,
	}
	if err := s.repo.SaveMessage(ctx, userMsg); err != nil {
		return nil, fmt.Errorf("chat send_message: persist user: %w", err)
	}

	workspaceDir := req.WorkspaceDir
	if workspaceDir == "" {
		if sess, _ := s.repo.GetSession(ctx, req.SessionID); sess != nil {
			workspaceDir = sess.WorkspaceDir
		}
	}

	if s.runner == nil || req.FlowPath == "" {
		assistantID, _ := chat.NewChatMessageID()
		ack := &chat.ChatMessage{
			SessionID: req.SessionID,
			ID:        assistantID,
			Role:      chat.ChatRoleAssistant,
			Content:   "Recibido. Configurá un flow path en Orquestación para habilitar la respuesta del agente.",
			TaskID:    req.TaskID,
			CreatedAt: time.Now().UTC(),
			Schema:    chat.ChatSchema,
		}
		_ = s.repo.SaveMessage(ctx, ack)
		return &SendResult{User: *userMsg, Assistant: *ack, Compacted: compaction != nil, Compaction: compaction}, nil
	}

	spec, err := orchestration.LoadFlowSpec(req.FlowPath)
	if err != nil {
		return nil, fmt.Errorf("chat send_message: load flow: %w", err)
	}

	if req.Sink == nil {
		return nil, fmt.Errorf("chat send_message: sink is required")
	}

	task, intent, err := s.resolvePlanningAnswer(ctx, req.SessionID, userID, req.Content)
	if err != nil {
		return nil, err
	}
	flowReq := run_flow.RunFlowRequest{
		WorkspaceDir:        workspaceDir,
		FlowSpec:            spec,
		Task:                task,
		IntentText:          intent,
		Providers:           req.Providers,
		Sink:                req.Sink,
		StorePath:           req.StorePath,
		ModelContextWindows: req.ModelContextWindows,
		DirectFulfillment:   req.RoleAssignments.DirectFulfillment,
	}
	var recalled recall.Result
	var recallErr error
	if s.recall != nil {
		recalled, recallErr = s.recall.Recall(ctx, req.Content, defaultRecallBudgetTokens, recall.Options{})
		flowReq.Task = appendRecallToTask(flowReq.Task, recalled, recallErr)
	}

	result, flowErr := s.runner.Run(ctx, flowReq)
	if s.recall != nil && result != nil && result.Lineage != nil {
		recordRecallLineage(result.Lineage, recalled, recallErr)
		// run_flow persists before returning; save again so chat's pre-dispatch
		// recall event is durable in the same lineage record.
		_ = req.Sink.Save(context.WithoutCancel(ctx), result.Lineage)
	}
	if s.recall != nil {
		// Usage ranking is best effort and must not turn an agent response into
		// a failed chat turn.
		if err := s.recall.RecordUsed(ctx, recalled.Used); err != nil && result != nil && result.Lineage != nil {
			result.Lineage.RecordMemoryAccessFailure(err.Error())
			_ = req.Sink.Save(context.WithoutCancel(ctx), result.Lineage)
		}
	}

	assistantID, _ := chat.NewChatMessageID()
	now := time.Now().UTC()
	ack := &chat.ChatMessage{
		SessionID: req.SessionID,
		ID:        assistantID,
		Role:      chat.ChatRoleAssistant,
		TaskID:    req.TaskID,
		CreatedAt: now,
		Schema:    chat.ChatSchema,
	}

	if flowErr == nil && result != nil && result.PlanningQuestion != "" {
		ack.Content = result.PlanningQuestion + " " + result.PlanningReason + "."
	} else if flowErr != nil || result == nil || result.Lineage == nil {
		ack.Content = "El flow falló: " + errorMessage(flowErr)
	} else {
		ack.LineageID = result.Lineage.ID
		ack.Content = summarizeLineage(result)
	}

	if err := s.repo.SaveMessage(ctx, ack); err != nil {
		return nil, fmt.Errorf("chat send_message: persist assistant: %w", err)
	}

	if flowErr != nil {
		var lineage *orchestration.Lineage
		if result != nil {
			lineage = result.Lineage
		}
		return &SendResult{User: *userMsg, Assistant: *ack, Lineage: lineage, Compacted: compaction != nil, Compaction: compaction}, flowErr
	}
	return &SendResult{User: *userMsg, Assistant: *ack, Lineage: result.Lineage, Compacted: compaction != nil, Compaction: compaction}, nil
}

func (s *Service) resolvePlanningAnswer(ctx context.Context, sessionID, currentID, content string) (task string, intent string, err error) {
	var accepted bool
	switch strings.ToLower(strings.TrimSpace(content)) {
	case "sí", "si", "yes", "sí, planifica", "solo planificación":
		accepted = true
	case "no":
	default:
		return content, content, nil
	}
	messages, err := s.repo.ListMessages(ctx, sessionID, 0)
	if err != nil {
		return "", "", err
	}
	for i := len(messages) - 1; i >= 2; i-- {
		if messages[i].ID != currentID {
			continue
		}
		previous, question := messages[i-2], messages[i-1]
		if previous.Role != chat.ChatRoleUser || question.Role != chat.ChatRoleAssistant ||
			!strings.HasPrefix(question.Content, run_flow.PlanningClarification) {
			break
		}
		if accepted {
			return previous.Content, "solo planificación", nil
		}
		return previous.Content, "continuar la tarea existente", nil
	}
	return content, content, nil
}

func summarizeLineage(res *run_flow.RunFlowResult) string {
	if res == nil || res.Lineage == nil {
		return "(sin lineage)"
	}
	var b strings.Builder
	if res.PlanningReason != "" {
		fmt.Fprintf(&b, "Fase de planificación: %s. Diseño para aprobación en %s.\n\n", res.PlanningReason, res.Lineage.ReviewWorktree)
	}
	fmt.Fprintf(&b, "Linaje %s — estado %s, %d pasos, costo $%.4f.",
		res.Lineage.ID, res.TerminalState, res.StepsExecuted, totalCost(res))
	if last := res.Lineage.Last(); last != nil {
		snippet := strings.TrimSpace(last.Output)
		if len(snippet) > 280 {
			snippet = snippet[:280] + "…"
		}
		if snippet != "" {
			fmt.Fprintf(&b, "\n\nÚltimo step (%s):\n%s", last.Kind, snippet)
		}
	}
	return b.String()
}

func totalCost(res *run_flow.RunFlowResult) float64 {
	if res == nil || res.Lineage == nil {
		return 0
	}
	var c float64
	for _, s := range res.Lineage.StepsList() {
		c += s.CostUSD
	}
	return c
}

func errorMessage(err error) string {
	if err == nil {
		return "error desconocido"
	}
	return err.Error()
}
