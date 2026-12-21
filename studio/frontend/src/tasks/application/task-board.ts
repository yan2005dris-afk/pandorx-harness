import type { Task, TaskDraft, TaskStatus } from '../domain/task'
import type { TaskListResult, TaskRepository } from '../ports/task-repository'

export type TaskBoardActions = {
  list(): Promise<TaskListResult>
  get(id: string): Promise<Task | null>
  create(task: TaskDraft): Promise<Task>
  update(id: string, task: TaskDraft): Promise<Task | null>
  move(id: string, status: TaskStatus): Promise<Task | null>
}

export function createTaskBoard(repository: TaskRepository): TaskBoardActions {
  return {
    list: () => repository.list(),
    get: (id) => repository.get(id),
    create: (task) => repository.create(task),
    update: (id, task) => repository.update(id, task),
    move: async (id, status) => {
      const task = await repository.get(id)
      if (!task) return null
      if (task.status === status) return task
      return repository.update(id, { ...task, status })
    },
  }
}

export type { Task }
