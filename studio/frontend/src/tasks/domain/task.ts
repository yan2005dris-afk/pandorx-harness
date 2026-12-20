export const taskStatuses = ['planned', 'inProgress', 'done'] as const

export type TaskStatus = (typeof taskStatuses)[number]

export const taskStatusLabels: Record<TaskStatus, string> = {
  planned: 'Pendiente',
  inProgress: 'En curso',
  done: 'Completada',
}

export type Task = {
  id: string
  title: string
  summary: string
  description: string
  status: TaskStatus
  criteria: string[]
}

export type TaskDraft = Omit<Task, 'id'>