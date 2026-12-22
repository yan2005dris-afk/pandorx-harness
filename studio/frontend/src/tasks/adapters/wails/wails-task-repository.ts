import type { TaskView } from '../../../studio/binding'
import type { WorkspaceActions } from '../../../studio/wails-studio'
import { toTaskStatus, type Task, type TaskDraft } from '../../domain/task'
import type { TaskListResult, TaskRepository } from '../../ports/task-repository'

// slugify builds the task slug from its title: lowercase ASCII, accents
// dropped, and every run of separators collapsed into one hyphen.
export function slugify(title: string): string {
  return title
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
}

// mapTaskView projects the A46 read DTO onto the board model. The board id is
// the task slug: the detail read is by slug. The revision is kept so a move can
// send it back as its precondition.
export function mapTaskView(view: TaskView): Task {
  return {
    id: view.slug,
    title: view.title,
    summary: `Revisión ${view.revision}`,
    description: view.plan_markdown ?? '',
    status: toTaskStatus(view.status),
    criteria: view.subtasks?.map((subtask) => `${subtask.title} (${subtask.role})`) ?? [],
    revision: view.revision,
  }
}

// createWailsTaskRepository reads and writes the real project board over IPC:
// the broker owns the database, so Studio only sends slug, title and status.
export function createWailsTaskRepository(workspace: WorkspaceActions): TaskRepository {
  return {
    async list(): Promise<TaskListResult> {
      const list = await workspace.tasks('')
      return { kind: 'ready', tasks: list.tasks.map(mapTaskView) }
    },
    async get(id) {
      const view = await workspace.task(id)
      return view ? mapTaskView(view) : null
    },
    async create(draft: TaskDraft) {
      const view = await workspace.createTask({
        slug: draft.slug ?? slugify(draft.title),
        title: draft.title,
        status: draft.status,
      })
      return mapTaskView(view)
    },
    async update() {
      throw new Error('la edición completa no está disponible en el proyecto real')
    },
    async move(id, status, expectedRevision) {
      const view = await workspace.moveTask({ slug: id, status, expected_revision: expectedRevision ?? 0 })
      return mapTaskView(view)
    },
  }
}
