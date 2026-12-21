import type { TaskView } from '../../../studio/binding'
import type { WorkspaceActions } from '../../../studio/wails-studio'
import { toTaskStatus, type Task, type TaskDraft } from '../../domain/task'
import type { TaskListResult, TaskRepository } from '../../ports/task-repository'

// mapTaskView projects the A46 read DTO onto the board model. The board id is
// the task slug: the detail read is by slug.
export function mapTaskView(view: TaskView): Task {
  return {
    id: view.slug,
    title: view.title,
    summary: `Revisión ${view.revision}`,
    description: view.plan_markdown ?? '',
    status: toTaskStatus(view.status),
    criteria: view.subtasks?.map((subtask) => `${subtask.title} (${subtask.role})`) ?? [],
  }
}

const readOnlyError = () => new Error('el tablero del proyecto es de solo lectura')

// createWailsTaskRepository reads the real project board over IPC. It is
// read-only: the demo repository keeps the only writable board.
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
    async create(_task: TaskDraft) {
      throw readOnlyError()
    },
    async update() {
      throw readOnlyError()
    },
  }
}
