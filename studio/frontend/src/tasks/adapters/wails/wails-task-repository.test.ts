import { describe, expect, it } from 'vitest'
import type { TaskView } from '../../../studio/binding'
import { createWailsTaskRepository, mapTaskView } from './wails-task-repository'

const baseView: TaskView = {
  schema: 'pandorx.studio.task/v1',
  id: 'task-example',
  slug: 'example',
  title: 'Preparar el tablero real',
  status: 'review',
  revision: 4,
  plan_markdown: '# Plan: Preparar el tablero real\n',
  subtasks: [
    { id: 'sub-1', seq: 1, title: 'Contrato de lectura', role: 'implementer', status: 'done' },
    { id: 'sub-2', seq: 2, title: 'Revisar la UI', role: 'reviewer', status: 'pending' },
  ],
}

describe('mapTaskView', () => {
  it('maps the read DTO onto the board model', () => {
    expect(mapTaskView(baseView)).toEqual({
      id: 'example',
      title: 'Preparar el tablero real',
      summary: 'Revisión 4',
      description: '# Plan: Preparar el tablero real\n',
      status: 'review',
      criteria: ['Contrato de lectura (implementer)', 'Revisar la UI (reviewer)'],
    })
  })

  it('keeps the four canonical states', () => {
    for (const status of ['plan', 'progress', 'review', 'done']) {
      expect(mapTaskView({ ...baseView, status }).status).toBe(status)
    }
  })

  it('falls back to plan for an unknown state', () => {
    expect(mapTaskView({ ...baseView, status: 'archive' }).status).toBe('plan')
  })

  it('defaults optional fields', () => {
    const mapped = mapTaskView({ ...baseView, plan_markdown: undefined, subtasks: undefined })
    expect(mapped.description).toBe('')
    expect(mapped.criteria).toEqual([])
  })
})

describe('createWailsTaskRepository', () => {
  const workspace = {
    open: async () => ({ workspace: '', dbPath: '', socketPath: '', broker: '', initialized: false }),
    close: async () => {},
    tasks: async () => ({ schema: 'pandorx.studio.task_list/v1', tasks: [baseView] }),
    task: async (slug: string) => (slug === baseView.slug ? baseView : undefined as unknown as TaskView),
    createTask: async () => baseView,
    moveTask: async () => baseView,
    conversation: async (id: string) => ({ schema: 'pandorx.studio.conversation/v1', id, message_count: 0, messages: [] }),
    conversations: async () => ({ schema: 'pandorx.studio.conversation_list/v1', conversations: [] }),
    chatSend: async () => ({ conversation_id: '', message: '' }),
    chatCancel: async () => {},
    runShell: async () => ({ exitCode: 0, output: '', truncated: false, durationMs: 0 }),
  }

  it('lists and reads tasks over the workspace actions', async () => {
    const repository = createWailsTaskRepository(workspace)

    await expect(repository.list()).resolves.toEqual({ kind: 'ready', tasks: [mapTaskView(baseView)] })
    await expect(repository.get('example')).resolves.toEqual(mapTaskView(baseView))
    await expect(repository.get('missing')).resolves.toBeNull()
  })

  it('refuses writes: the real board is read-only', async () => {
    const repository = createWailsTaskRepository(workspace)
    const draft = { title: 'x', summary: 'y', description: '', status: 'plan' as const, criteria: [] }

    await expect(repository.create(draft)).rejects.toThrow('el tablero del proyecto es de solo lectura')
    await expect(repository.update('example', draft)).rejects.toThrow('el tablero del proyecto es de solo lectura')
  })
})
