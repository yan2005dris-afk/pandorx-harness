import { describe, expect, it } from 'vitest'
import type { Task, TaskDraft, TaskStatus } from '../domain/task'
import type { TaskListResult, TaskRepository } from '../ports/task-repository'
import { createTaskBoard } from './task-board'

function copy(task: Task): Task {
  return { ...task, criteria: [...task.criteria] }
}

const baseTask: Task = {
  id: 'task-1',
  title: 'Preparar notas de entrega',
  summary: 'Reunir los puntos de la próxima versión.',
  description: 'Listar los cambios visibles para que el equipo los revise.',
  status: 'plan',
  criteria: ['Incluir cambios visibles', 'Mantener el texto breve'],
  revision: 3,
}

function createMemoryRepository(initial: Task[]) {
  const tasks = initial.map(copy)
  const updates: { id: string; draft: TaskDraft }[] = []
  const moves: { id: string; status: TaskStatus; expectedRevision?: number }[] = []

  const repository: TaskRepository = {
    async list(): Promise<TaskListResult> {
      return { kind: 'ready', tasks: tasks.map(copy) }
    },
    async get(id) {
      const task = tasks.find((item) => item.id === id)
      return task ? copy(task) : null
    },
    async create(draft) {
      const task = { ...draft, id: `task-${tasks.length + 1}`, criteria: [...draft.criteria] }
      tasks.push(task)
      return copy(task)
    },
    async update(id, draft) {
      updates.push({ id, draft })
      const index = tasks.findIndex((task) => task.id === id)
      if (index < 0) return null
      tasks[index] = { ...draft, id, criteria: [...draft.criteria] }
      return copy(tasks[index])
    },
    async move(id, status, expectedRevision) {
      moves.push({ id, status, expectedRevision })
      const index = tasks.findIndex((task) => task.id === id)
      if (index < 0) return null
      tasks[index] = { ...tasks[index], status }
      return copy(tasks[index])
    },
  }

  return { repository, tasks, updates, moves }
}

describe('createTaskBoard', () => {
  it('enables every capability by default', () => {
    const { repository } = createMemoryRepository([baseTask])

    expect(createTaskBoard(repository).capabilities).toEqual({ create: true, move: true, edit: true })
  })

  it('merges a partial capability override', () => {
    const { repository } = createMemoryRepository([baseTask])

    expect(createTaskBoard(repository, { capabilities: { edit: false } }).capabilities).toEqual({ create: true, move: true, edit: false })
  })

  it('moves a task through the repository with the revision it read', async () => {
    const { repository, tasks, updates, moves } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    const moved = await board.move('task-1', 'done')

    expect(moved).toEqual({ ...baseTask, status: 'done' })
    expect(updates).toHaveLength(0)
    expect(moves).toEqual([{ id: 'task-1', status: 'done', expectedRevision: 3 }])
    expect(tasks[0]).toEqual({ ...baseTask, status: 'done' })
  })

  it('returns null for an unknown task id', async () => {
    const { repository, moves } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    await expect(board.move('missing', 'done')).resolves.toBeNull()
    expect(moves).toHaveLength(0)
  })

  it('does not move a task that already has the requested status', async () => {
    const { repository, moves } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    const unchanged = await board.move('task-1', 'plan')

    expect(unchanged).toEqual(baseTask)
    expect(moves).toHaveLength(0)
  })

  it('keeps list() working after a move', async () => {
    const { repository } = createMemoryRepository([baseTask, { ...baseTask, id: 'task-2', title: 'Otra tarea' }])
    const board = createTaskBoard(repository)

    await board.move('task-1', 'progress')
    const listed = await board.list()

    expect(listed.kind).toBe('ready')
    if (listed.kind !== 'ready') return
    expect(listed.tasks).toHaveLength(2)
    expect(listed.tasks.find((task) => task.id === 'task-1')?.status).toBe('progress')
    expect(listed.tasks.find((task) => task.id === 'task-2')?.status).toBe('plan')
  })

  it('never moves without the move capability', async () => {
    const { repository, moves } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository, { capabilities: { move: false } })

    await expect(board.move('task-1', 'done')).resolves.toBeNull()
    expect(moves).toHaveLength(0)
  })

  it('creates tasks in the real board mode', async () => {
    const { repository, tasks } = createMemoryRepository([])
    const board = createTaskBoard(repository, { capabilities: { create: true, move: true, edit: false } })
    const draft: TaskDraft = { slug: 'nueva-tarea', title: 'Nueva tarea', summary: 'Resumen', description: '', status: 'plan', criteria: [] }

    const created = await board.create(draft)

    expect(created.title).toBe('Nueva tarea')
    expect(tasks).toHaveLength(1)
    expect(board.capabilities.edit).toBe(false)
  })
})
