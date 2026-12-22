import type { Task, TaskDraft, TaskStatus } from '../domain/task'

export type TaskScenario = 'sample' | 'loading' | 'empty' | 'error'

export type TaskListResult =
  | { kind: 'ready'; tasks: Task[] }
  | { kind: 'loading' }
  | { kind: 'empty' }
  | { kind: 'error' }

export interface TaskRepository {
  list(): Promise<TaskListResult>
  get(id: string): Promise<Task | null>
  create(task: TaskDraft): Promise<Task>
  update(id: string, task: TaskDraft): Promise<Task | null>
  // move changes only the column of a task; expectedRevision is the revision
  // the client read before writing (absent means no precondition).
  move(id: string, status: TaskStatus, expectedRevision?: number): Promise<Task | null>
}
