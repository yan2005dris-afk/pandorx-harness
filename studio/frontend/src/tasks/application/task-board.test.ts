import { describe, expect, it } from 'vitest'
import type { Task, TaskDraft } from '../domain/task'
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
}

function createMemoryRepository(initial: Task[]) {
  const tasks = initial.map(copy)
  const updates: { id: string; draft: TaskDraft }[] = []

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
  }

  return { repository, tasks, updates }
}

describe('createTaskBoard', () => {
  it('moves a task to another status keeping the rest of its fields', async () => {
    const { repository, tasks, updates } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    expect(board.readOnly).toBe(false)
    const moved = await board.move('task-1', 'done')

    expect(moved).toEqual({ ...baseTask, status: 'done' })
    expect(updates).toHaveLength(1)
    expect(updates[0]?.id).toBe('task-1')
    expect(updates[0]?.draft).toMatchObject({
      status: 'done',
      title: baseTask.title,
      summary: baseTask.summary,
      description: baseTask.description,
      criteria: baseTask.criteria,
    })
    expect(tasks[0]).toEqual({ ...baseTask, status: 'done' })
  })

  it('returns null for an unknown task id', async () => {
    const { repository, updates } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    await expect(board.move('missing', 'done')).resolves.toBeNull()
    expect(updates).toHaveLength(0)
  })

  it('does not update a task that already has the requested status', async () => {
    const { repository, updates } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository)

    const unchanged = await board.move('task-1', 'plan')

    expect(unchanged).toEqual(baseTask)
    expect(updates).toHaveLength(0)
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

  it('never writes on a read-only board', async () => {
    const { repository, updates } = createMemoryRepository([baseTask])
    const board = createTaskBoard(repository, { readOnly: true })

    expect(board.readOnly).toBe(true)
    await expect(board.move('task-1', 'done')).resolves.toBeNull()
    expect(updates).toHaveLength(0)
  })
})
