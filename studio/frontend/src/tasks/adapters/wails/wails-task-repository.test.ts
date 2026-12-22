import { describe, expect, it } from 'vitest'
import type { TaskMutationRequest, TaskView } from '../../../studio/binding'
import type { WorkspaceActions } from '../../../studio/wails-studio'
import { createWailsTaskRepository, mapTaskView, slugify } from './wails-task-repository'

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
  it('maps the read DTO onto the board model keeping the revision', () => {
    expect(mapTaskView(baseView)).toEqual({
      id: 'example',
      title: 'Preparar el tablero real',
      summary: 'Revisión 4',
      description: '# Plan: Preparar el tablero real\n',
      status: 'review',
      criteria: ['Contrato de lectura (implementer)', 'Revisar la UI (reviewer)'],
      revision: 4,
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

describe('slugify', () => {
  it('builds a lowercase slug', () => {
    expect(slugify('Preparar el Tablero Real')).toBe('preparar-el-tablero-real')
  })

  it('drops accents', () => {
    expect(slugify('Revisión de métricas y años')).toBe('revision-de-metricas-y-anos')
  })

  it('collapses separators and never leaves empty segments', () => {
    expect(slugify('  Hola   mundo!! ')).toBe('hola-mundo')
    expect(slugify('¿Qué?')).toBe('que')
    expect(slugify('---')).toBe('')
  })
})

function createWorkspace() {
  const created: TaskMutationRequest[] = []
  const moved: TaskMutationRequest[] = []
  const workspace: WorkspaceActions = {
    open: async () => ({ workspace: '', dbPath: '', socketPath: '', broker: '', initialized: false }),
    close: async () => {},
    tasks: async () => ({ schema: 'pandorx.studio.task_list/v1', tasks: [baseView] }),
    task: async (slug: string) => (slug === baseView.slug ? baseView : undefined as unknown as TaskView),
    createTask: async (request) => {
      created.push(request)
      return baseView
    },
    moveTask: async (request) => {
      moved.push(request)
      return baseView
    },
    conversation: async (id: string) => ({ schema: 'pandorx.studio.conversation/v1', id, message_count: 0, messages: [] }),
    conversations: async () => ({ schema: 'pandorx.studio.conversation_list/v1', conversations: [] }),
    chatSend: async () => ({ conversation_id: '', message: '' }),
    chatCancel: async () => {},
    runShell: async () => ({ exitCode: 0, output: '', truncated: false, durationMs: 0 }),
  }
  return { workspace, created, moved }
}

const draft = { title: 'Preparar el tablero real', summary: '', description: '', status: 'plan' as const, criteria: [] }

describe('createWailsTaskRepository', () => {
  it('lists and reads tasks over the workspace actions', async () => {
    const { workspace } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await expect(repository.list()).resolves.toEqual({ kind: 'ready', tasks: [mapTaskView(baseView)] })
    await expect(repository.get('example')).resolves.toEqual(mapTaskView(baseView))
    await expect(repository.get('missing')).resolves.toBeNull()
  })

  it('creates a task with a slug derived from its title', async () => {
    const { workspace, created } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await expect(repository.create(draft)).resolves.toEqual(mapTaskView(baseView))
    expect(created).toEqual([{ slug: 'preparar-el-tablero-real', title: draft.title, status: 'plan' }])
  })

  it('creates a task with the slug of the draft when it carries one', async () => {
    const { workspace, created } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await repository.create({ ...draft, slug: 'slug-elegido' })

    expect(created[0]?.slug).toBe('slug-elegido')
  })

  it('moves a task with the revision it read', async () => {
    const { workspace, moved } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await expect(repository.move('example', 'done', 4)).resolves.toEqual(mapTaskView(baseView))
    expect(moved).toEqual([{ slug: 'example', status: 'done', expected_revision: 4 }])
  })

  it('moves without a revision as 0 (no precondition)', async () => {
    const { workspace, moved } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await repository.move('example', 'progress')

    expect(moved[0]?.expected_revision).toBe(0)
  })

  it('refuses the full edit: it is not available in the real project', async () => {
    const { workspace } = createWorkspace()
    const repository = createWailsTaskRepository(workspace)

    await expect(repository.update('example', draft)).rejects.toThrow('la edición completa no está disponible en el proyecto real')
  })
})
