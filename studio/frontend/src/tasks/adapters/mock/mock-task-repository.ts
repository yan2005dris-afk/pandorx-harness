import type { Task, TaskDraft } from '../../domain/task'
import type { TaskRepository, TaskScenario } from '../../ports/task-repository'

const sampleTasks: Task[] = [
  { id: 'demo-1', title: 'Revisar el flujo de bienvenida', summary: 'Acordar los primeros pasos del espacio.', description: 'Definir una secuencia breve para que una persona entienda cómo orientarse en Studio.', status: 'plan', criteria: ['Pasos legibles', 'Sin conexiones externas'] },
  { id: 'demo-2', title: 'Preparar notas de lanzamiento', summary: 'Reunir los puntos de la próxima entrega.', description: 'Crear una lista de temas que el equipo pueda revisar antes de publicar una versión.', status: 'plan', criteria: ['Incluir cambios visibles', 'Mantener el texto conciso'] },
  { id: 'demo-3', title: 'Ordenar los nombres de navegación', summary: 'Usar etiquetas consistentes en el prototipo.', description: 'Comprobar que los nombres de las secciones coincidan con el lenguaje del producto.', status: 'progress', criteria: ['Etiquetas claras', 'Revisión en ancho estrecho'] },
  { id: 'demo-4', title: 'Revisar contraste del tema oscuro', summary: 'Validar la paleta antes de publicar.', description: 'Comprobar los pares de texto y fondo del tema oscuro contra WCAG AA.', status: 'review', criteria: ['Contraste ≥ 4.5', 'Foco visible en todos los controles'] },
  { id: 'demo-5', title: 'Anotar decisiones de la demo', summary: 'Dejar contexto para una próxima revisión.', description: 'Guardar los acuerdos de esta muestra como notas locales del ejemplo.', status: 'done', criteria: ['Notas completas'] },
]

function copyTask(task: Task): Task {
  return { ...task, criteria: [...task.criteria] }
}

export function createMockTaskRepository(scenario: TaskScenario = 'sample'): TaskRepository {
  const tasks = sampleTasks.map(copyTask)
  let nextId = tasks.length + 1

  return {
    async list() {
      if (scenario !== 'sample') return { kind: scenario }
      return { kind: 'ready', tasks: tasks.map(copyTask) }
    },
    async get(id) {
      const task = tasks.find((item) => item.id === id)
      return task ? copyTask(task) : null
    },
    async create(draft: TaskDraft) {
      const task = { ...draft, id: `demo-${nextId++}`, criteria: [...draft.criteria] }
      tasks.unshift(task)
      return copyTask(task)
    },
    async update(id, draft) {
      const index = tasks.findIndex((task) => task.id === id)
      if (index < 0) return null
      tasks[index] = { ...draft, id, criteria: [...draft.criteria] }
      return copyTask(tasks[index])
    },
    async move(id, status) {
      const index = tasks.findIndex((task) => task.id === id)
      if (index < 0) return null
      tasks[index] = { ...tasks[index], status }
      return copyTask(tasks[index])
    },
  }
}
