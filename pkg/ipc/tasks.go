package ipc

import (
	"context"
	"fmt"
)

// Tasks lists the tasks of the workspace, optionally filtered by status.
func (c *jobSubscriptionClient) Tasks(ctx context.Context, status string) (TaskList, error) {
	raw, _, err := c.request(ctx, "tasks/list", "tasks_list", ProtocolParams{Status: status})
	if err != nil {
		return TaskList{}, err
	}
	var list TaskList
	if err := decodeResult(raw, &list); err != nil {
		return TaskList{}, err
	}
	if list.Schema != TaskListSchema {
		return TaskList{}, fmt.Errorf("ipc: unexpected task list schema %q", list.Schema)
	}
	return list, nil
}

// Task reads one task by slug with its plan and subtasks.
func (c *jobSubscriptionClient) Task(ctx context.Context, slug string) (TaskDetail, error) {
	raw, _, err := c.request(ctx, "tasks/show", "tasks_show", ProtocolParams{TaskSlug: slug})
	if err != nil {
		return TaskDetail{}, err
	}
	var detail TaskDetail
	if err := decodeResult(raw, &detail); err != nil {
		return TaskDetail{}, err
	}
	if detail.Schema != TaskDetailSchema {
		return TaskDetail{}, fmt.Errorf("ipc: unexpected task schema %q", detail.Schema)
	}
	return detail, nil
}

// Tasks lists the tasks of the workspace, optionally filtered by status.
func (s *Session) Tasks(ctx context.Context, status string) (TaskList, error) {
	return s.client.Tasks(ctx, status)
}

// Task reads one task by slug.
func (s *Session) Task(ctx context.Context, slug string) (TaskDetail, error) {
	return s.client.Task(ctx, slug)
}
