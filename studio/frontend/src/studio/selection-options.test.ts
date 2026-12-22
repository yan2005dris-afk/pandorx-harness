import { describe, expect, it } from 'vitest'

import type { TaskView } from './binding'
import { conversationOption, jobOptions } from './selection-options'

// Test-local projection: the fixtures include job_id even though the minimal
// TaskView type does not declare it yet.
type TestSubtask = NonNullable<TaskView['subtasks']>[number] & { job_id?: string }
type TestTask = Omit<TaskView, 'subtasks'> & { subtasks?: TestSubtask[] }

const baseTask: TestTask = {
  schema: 'pandorx.studio.task/v1',
  id: 'task-1',
  slug: 'example',
  title: 'Example',
  status: 'progress',
  revision: 2,
}

function task(overrides: Partial<TestTask> = {}): TestTask {
  return { ...baseTask, ...overrides }
}

function subtask(overrides: Partial<TestSubtask> = {}): TestSubtask {
  return { id: 'st-1', seq: 1, title: 'Contrato', role: 'implementer', status: 'done', ...overrides }
}

describe('jobOptions', () => {
  it('returns no options when the task has no subtasks', () => {
    expect(jobOptions(task())).toEqual([])
    expect(jobOptions(task({ subtasks: [] }))).toEqual([])
  })

  it('returns no options when the single subtask has no job', () => {
    expect(jobOptions(task({ subtasks: [subtask()] }))).toEqual([])
  })

  it('labels a single job with seq, title, role and status', () => {
    const options = jobOptions(task({
      subtasks: [subtask({ seq: 3, title: 'Revisar', role: 'reviewer', status: 'running', job_id: 'job-1' })],
    }))
    expect(options).toEqual([{ id: 'job-1', label: '#3 · Revisar · reviewer · running' }])
  })

  it('keeps only subtasks with a job and preserves their order', () => {
    const options = jobOptions(task({
      subtasks: [
        subtask({ seq: 1, title: 'Uno', job_id: 'job-1' }),
        subtask({ id: 'st-2', seq: 2, title: 'Sin job' }),
        subtask({ id: 'st-3', seq: 3, title: 'Tres', role: 'reviewer', status: 'queued', job_id: 'job-3' }),
      ],
    }))
    expect(options.map((option) => option.id)).toEqual(['job-1', 'job-3'])
    expect(options[1].label).toBe('#3 · Tres · reviewer · queued')
  })
})

describe('conversationOption', () => {
  it('derives the conversation from the task chat session', () => {
    expect(conversationOption(task({ chat_session_id: 'cs-42' })))
      .toEqual({ id: 'cs-42', label: 'studio.conversationOption' })
  })

  it('returns null when the task has no conversation', () => {
    expect(conversationOption(task())).toBeNull()
    expect(conversationOption(task({ chat_session_id: '' }))).toBeNull()
  })
})
