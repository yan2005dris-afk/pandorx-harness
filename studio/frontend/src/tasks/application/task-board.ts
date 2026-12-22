import type { Task, TaskDraft, TaskStatus } from '../domain/task'
import type { TaskListResult, TaskRepository } from '../ports/task-repository'

// TaskCapabilities is what the board offers: create tasks, move them between
// columns and edit them in full. The real project board allows create and move
// but not the full edit; the demo allows everything.
export type TaskCapabilities = { create: boolean; move: boolean; edit: boolean }

export type TaskBoardActions = {
  capabilities: TaskCapabilities
  list(): Promise<TaskListResult>
  get(id: string): Promise<Task | null>
  create(task: TaskDraft): Promise<Task>
  update(id: string, task: TaskDraft): Promise<Task | null>
  move(id: string, status: TaskStatus): Promise<Task | null>
}

// createTaskBoard composes the board use cases over one repository. A board
// without the move capability never writes from move(): it returns null.
export function createTaskBoard(repository: TaskRepository, options: { capabilities?: Partial<TaskCapabilities> } = {}): TaskBoardActions {
  const capabilities: TaskCapabilities = { create: true, move: true, edit: true, ...options.capabilities }
  return {
    capabilities,
    list: () => repository.list(),
    get: (id) => repository.get(id),
    create: (task) => repository.create(task),
    update: (id, task) => repository.update(id, task),
    move: async (id, status) => {
      if (!capabilities.move) return null
      const task = await repository.get(id)
      if (!task) return null
      if (task.status === status) return task
      return repository.move(id, status, task.revision)
    },
  }
}

export type { Task }
