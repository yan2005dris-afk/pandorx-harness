export const taskStatuses = ['plan', 'progress', 'review', 'done'] as const

export type TaskStatus = (typeof taskStatuses)[number]

export const taskStatusLabels: Record<TaskStatus, string> = {
  plan: 'Plan',
  progress: 'En curso',
  review: 'Revisión',
  done: 'Hecho',
}

// toTaskStatus validates an external status against the four board states;
// an unknown value never invents a column.
export function toTaskStatus(value: string): TaskStatus {
  return (taskStatuses as readonly string[]).includes(value) ? (value as TaskStatus) : 'plan'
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
