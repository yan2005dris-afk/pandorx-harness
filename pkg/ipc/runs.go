package ipc

import (
	"context"
	"fmt"
)

// Run reads one ExecutionRun by id.
func (c *jobSubscriptionClient) ReadRun(ctx context.Context, id string) (Run, error) {
	raw, _, err := c.request(ctx, "runs/show", "runs_show", ProtocolParams{RunID: id})
	if err != nil {
		return Run{}, err
	}
	var run Run
	if err := decodeResult(raw, &run); err != nil {
		return Run{}, err
	}
	if run.Schema != RunSchema {
		return Run{}, fmt.Errorf("ipc: unexpected run schema %q", run.Schema)
	}
	return run, nil
}

// AuthorizeRun asks the broker to authorize and dispatch one run of a task
// revision. The broker resolves the frozen task, the durable approval and the
// delegation policy; the returned Run is its A46 projection.
func (c *jobSubscriptionClient) AuthorizeRun(ctx context.Context, request RunAuthorizationRequest) (Run, error) {
	raw, _, err := c.request(ctx, "runs/authorize", "runs_authorize", ProtocolParams{
		TaskSlug: request.TaskSlug, Role: request.Role, Task: request.Task, CommandID: request.CommandID,
	})
	if err != nil {
		return Run{}, err
	}
	var run Run
	if err := decodeResult(raw, &run); err != nil {
		return Run{}, err
	}
	if run.Schema != RunSchema {
		return Run{}, fmt.Errorf("ipc: unexpected run schema %q", run.Schema)
	}
	return run, nil
}

// Conversation reads one conversation with its newest messages.
func (c *jobSubscriptionClient) ReadConversation(ctx context.Context, id string) (Conversation, error) {
	raw, _, err := c.request(ctx, "conversation/show", "conversation_show", ProtocolParams{ConversationID: id})
	if err != nil {
		return Conversation{}, err
	}
	var conversation Conversation
	if err := decodeResult(raw, &conversation); err != nil {
		return Conversation{}, err
	}
	if conversation.Schema != ConversationSchema {
		return Conversation{}, fmt.Errorf("ipc: unexpected conversation schema %q", conversation.Schema)
	}
	return conversation, nil
}

// Run reads one ExecutionRun by id.
func (s *Session) ReadRun(ctx context.Context, id string) (Run, error) {
	return s.client.ReadRun(ctx, id)
}

// AuthorizeRun asks the broker to authorize and dispatch one run of a task
// revision and returns its A46 projection.
func (s *Session) AuthorizeRun(ctx context.Context, request RunAuthorizationRequest) (Run, error) {
	return s.client.AuthorizeRun(ctx, request)
}

// Conversation reads one conversation with its newest messages.
func (s *Session) ReadConversation(ctx context.Context, id string) (Conversation, error) {
	return s.client.ReadConversation(ctx, id)
}
