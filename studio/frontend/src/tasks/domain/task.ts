import type { MessageKey } from '../../shared/i18n/messages'

export const taskStatuses = ['plan', 'progress', 'review', 'done'] as const

export type TaskStatus = (typeof taskStatuses)[number]

export const taskStatusLabelKeys: Record<TaskStatus, MessageKey> = {
  plan: 'tasks.status.plan',
  progress: 'tasks.status.progress',
  review: 'tasks.status.review',
  done: 'tasks.status.done',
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
  // revision is the version the broker returned with the task: a move sends
  // it back as the expected revision so a concurrent change is a conflict.
  revision?: number
}

export type TaskDraft = Omit<Task, 'id'> & { slug?: string }
