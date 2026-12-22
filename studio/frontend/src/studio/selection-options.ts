import type { MessageKey } from '../shared/i18n/messages'
import type { TaskView } from './binding'

// SelectionOption is one entry of a derived select: the id the IPC call needs
// and the human label shown next to it.
export type SelectionOption = { id: string; label: string }

// ConversationOption carries a message key: its label is fixed UI text, not
// user data like the Job labels.
export type ConversationOption = { id: string; label: MessageKey }

// jobOptions derives the Jobs of a task from its subtasks: a Job is born from
// a subtask, never typed by hand.
export function jobOptions(task: TaskView): SelectionOption[] {
  const options: SelectionOption[] = []
  for (const subtask of task.subtasks ?? []) {
    if (!subtask.job_id) continue
    options.push({
      id: subtask.job_id,
      label: `#${subtask.seq} · ${subtask.title} · ${subtask.role} · ${subtask.status}`,
    })
  }
  return options
}

// conversationOption derives the task conversation from its chat session.
export function conversationOption(task: TaskView): ConversationOption | null {
  if (!task.chat_session_id) return null
  return { id: task.chat_session_id, label: 'studio.conversationOption' }
}
