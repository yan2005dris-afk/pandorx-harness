import { useEffect, useRef, useState, type DragEvent } from 'react'
import { Button, Surface } from '../../shared/ui/components'
import { taskStatuses, taskStatusLabels, type Task, type TaskDraft, type TaskStatus } from '../domain/task'
import type { TaskBoardActions } from '../application/task-board'
import type { TaskListResult, TaskScenario } from '../ports/task-repository'
import { TaskDetail } from './TaskDetail'
import { TaskEditor } from './TaskEditor'
import './tasks.css'

const scenarios: { id: TaskScenario; label: string }[] = [
  { id: 'sample', label: 'Tablero con datos' },
  { id: 'loading', label: 'Carga' },
  { id: 'empty', label: 'Vacío' },
  { id: 'error', label: 'Error' },
]

type TaskBoardProps = {
  board: TaskBoardActions
  scenario: TaskScenario
  onScenarioChange: (scenario: TaskScenario) => void
}

export function TaskBoard({ board, scenario, onScenarioChange }: TaskBoardProps) {
  const readOnly = board.readOnly
  const [result, setResult] = useState<TaskListResult>({ kind: 'loading' })
  const [selectedTask, setSelectedTask] = useState<Task | null>(null)
  const [editor, setEditor] = useState<'create' | 'edit' | null>(null)
  const [revision, setRevision] = useState(0)
  const [saveError, setSaveError] = useState(false)
  const [announcement, setAnnouncement] = useState('')
  const [draggingTaskId, setDraggingTaskId] = useState<string | null>(null)
  const [dropStatus, setDropStatus] = useState<TaskStatus | null>(null)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const detailHeadingRef = useRef<HTMLHeadingElement>(null)
  const returnTaskId = useRef<string | null>(null)
  const pendingFocusTaskId = useRef<string | null>(null)
  const taskButtons = useRef(new Map<string, HTMLButtonElement>())

  useEffect(() => {
    let active = true
    setResult({ kind: 'loading' })
    void board.list().then((next) => {
      if (active) setResult(next)
    }).catch(() => {
      if (active) setResult({ kind: 'error' })
    })
    return () => { active = false }
  }, [board, revision])

  useEffect(() => {
    const viewTitle = editor === 'create' ? 'Crear tarea' : editor === 'edit' ? 'Editar tarea' : selectedTask?.title ?? 'Tablero de tareas'
    document.title = `${viewTitle} · Studio`
    if (!editor && selectedTask) detailHeadingRef.current?.focus()
    else headingRef.current?.focus()
    if (!editor && !selectedTask && returnTaskId.current) {
      if (returnTaskId.current === 'create') document.getElementById('create-task-button')?.focus()
      else taskButtons.current.get(returnTaskId.current)?.focus()
      returnTaskId.current = null
    }
  }, [editor, selectedTask?.id])

  // Después del re-render que recoloca la tarjeta, devolvemos el foco a su botón.
  useEffect(() => {
    if (result.kind !== 'ready' || !pendingFocusTaskId.current) return
    const taskId = pendingFocusTaskId.current
    pendingFocusTaskId.current = null
    taskButtons.current.get(taskId)?.focus()
  }, [result])

  async function saveTask(draft: TaskDraft) {
    setSaveError(false)
    try {
      const saved = editor === 'edit' && selectedTask
        ? await board.update(selectedTask.id, draft)
        : await board.create(draft)
      if (!saved) throw new Error('Task not found')
      setSelectedTask(saved)
      setEditor(null)
      setRevision((value) => value + 1)
      setAnnouncement('Tarea guardada solo en los datos locales de demostración.')
    } catch {
      setSaveError(true)
    }
  }

  async function moveTask(task: Task, status: TaskStatus) {
    if (readOnly || task.status === status) return
    const moved = await board.move(task.id, status)
    if (!moved) return
    pendingFocusTaskId.current = moved.id
    setSelectedTask((current) => (current && current.id === moved.id ? moved : current))
    setAnnouncement(`Tarea «${moved.title}» movida a «${taskStatusLabels[moved.status]}»`)
    setRevision((value) => value + 1)
  }

  function startDrag(event: DragEvent<HTMLElement>, task: Task) {
    event.dataTransfer.setData('text/plain', task.id)
    event.dataTransfer.effectAllowed = 'move'
    setDraggingTaskId(task.id)
  }

  function endDrag() {
    setDraggingTaskId(null)
    setDropStatus(null)
  }

  const statusMessage = result.kind === 'loading'
    ? readOnly ? 'Cargando tareas del proyecto…' : 'Cargando tareas ficticias…'
    : result.kind === 'empty'
      ? readOnly ? 'El proyecto abierto no tiene tareas.' : 'No hay tareas de ejemplo para mostrar.'
      : result.kind === 'error'
        ? ''
        : announcement

  return (
    <div className="tasks-view">
      {editor && !readOnly ? (
        <TaskEditor
          task={editor === 'edit' ? selectedTask ?? undefined : undefined}
          headingRef={headingRef}
          saveError={saveError}
          onCancel={() => {
            if (!selectedTask) returnTaskId.current = 'create'
            setEditor(null)
            setSaveError(false)
          }}
          onSave={saveTask}
        />
      ) : (
        <>
          <Surface className="task-surface task-board-panel" aria-labelledby="task-board-title">
            <div className="task-board-heading">
              <div>
                <h2 id="task-board-title" ref={headingRef} tabIndex={-1}>
                  {result.kind === 'ready' ? 'Tablero de tareas' : result.kind === 'error' ? 'No se pudieron cargar las tareas' : result.kind === 'empty' ? 'Tablero vacío' : 'Cargando tareas'}
                </h2>
                <p>
                  {readOnly && <span className="task-readonly-tag">PROYECTO REAL · SOLO LECTURA</span>}
                  {readOnly
                    ? 'Tareas del proyecto abierto; no se pueden crear ni mover desde aquí.'
                    : result.kind === 'ready'
                      ? 'Ejemplos locales; los cambios desaparecen al recargar la página.'
                      : 'Escenarios de datos ficticios; no se consulta ningún servicio.'}
                </p>
              </div>
              {!readOnly && result.kind === 'ready' && (
                <Button id="create-task-button" type="button" onClick={() => { setSaveError(false); setEditor('create') }}>
                  Nueva tarea de ejemplo
                </Button>
              )}
            </div>
            {!readOnly && (
              <label className="task-scenario">
                <span>Estado de datos de demostración</span>
                <select value={scenario} onChange={(event) => {
                  setAnnouncement('')
                  onScenarioChange(event.target.value as TaskScenario)
                }}>
                  {scenarios.map((option) => <option key={option.id} value={option.id}>{option.label}</option>)}
                </select>
              </label>
            )}
            {result.kind === 'ready' ? (
              <div className="task-board">
                {taskStatuses.map((status) => {
                  const tasks = result.tasks.filter((task) => task.status === status)
                  const headingId = `task-column-${status}`
                  return (
                    <section
                      className={`task-column task-column--${status}${dropStatus === status ? ' task-column--drop' : ''}`}
                      key={status}
                      aria-labelledby={headingId}
                      onDragOver={(event) => {
                        if (readOnly) return
                        event.preventDefault()
                        event.dataTransfer.dropEffect = 'move'
                        setDropStatus((current) => (current === status ? current : status))
                      }}
                      onDragLeave={(event) => {
                        if (readOnly) return
                        const next = event.relatedTarget
                        if (next instanceof Node && event.currentTarget.contains(next)) return
                        setDropStatus((current) => (current === status ? null : current))
                      }}
                      onDrop={(event) => {
                        if (readOnly) return
                        event.preventDefault()
                        setDropStatus(null)
                        const id = event.dataTransfer.getData('text/plain')
                        const task = result.tasks.find((item) => item.id === id)
                        if (task) void moveTask(task, status)
                      }}
                    >
                      <h3 id={headingId}>{taskStatusLabels[status]} <span className="task-column-count">{tasks.length}</span></h3>
                      {tasks.length ? (
                        <ul className="task-list">
                          {tasks.map((task) => (
                            <li
                              key={task.id}
                              className={`task-card${draggingTaskId === task.id ? ' task-card--dragging' : ''}`}
                              draggable={!readOnly}
                              onDragStart={readOnly ? undefined : (event) => startDrag(event, task)}
                              onDragEnd={readOnly ? undefined : endDrag}
                            >
                              <button
                                ref={(button) => {
                                  if (button) taskButtons.current.set(task.id, button)
                                  else taskButtons.current.delete(task.id)
                                }}
                                className="task-card-open"
                                type="button"
                                onClick={() => {
                                  void board.get(task.id)
                                    .then((next) => { if (next) setSelectedTask(next) })
                                    .catch(() => setAnnouncement('No se pudo abrir el detalle de la tarea.'))
                                }}
                              >
                                <span className={`task-status task-status--${task.status}`}><span className="task-status-dot" aria-hidden="true" />{taskStatusLabels[task.status]}</span>
                                <strong>{task.title}</strong>
                                <span className="task-card-summary">{task.summary}</span>
                                <span className="task-card-action" aria-hidden="true">Ver detalle →</span>
                              </button>
                              {!readOnly && (
                                <div className="task-card-move">
                                  <span className="task-card-move-label" aria-hidden="true">Mover a</span>
                                  <select
                                    className="task-card-move-select"
                                    aria-label={`Mover «${task.title}» a otro estado`}
                                    value={task.status}
                                    onChange={(event) => { void moveTask(task, event.target.value as TaskStatus) }}
                                  >
                                    {taskStatuses.map((value) => <option key={value} value={value}>{taskStatusLabels[value]}</option>)}
                                  </select>
                                </div>
                              )}
                            </li>
                          ))}
                        </ul>
                      ) : <p className="task-column-empty">No hay tareas en este estado.</p>}
                    </section>
                  )
                })}
              </div>
            ) : (
              <div className={`task-state task-state--${result.kind}`}>
                <p>
                  {result.kind === 'error'
                    ? readOnly ? 'No se pudo leer el tablero del proyecto abierto.' : 'Este error es intencional; no se ha consultado ningún servicio.'
                    : result.kind === 'empty'
                      ? readOnly ? 'El proyecto abierto no tiene tareas.' : 'No hay tareas en este escenario. Puedes cambiar el estado de demostración.'
                      : readOnly ? 'Cargando el tablero del proyecto…' : 'La carga queda detenida de forma intencional en este escenario.'}
                </p>
              </div>
            )}
          </Surface>
          {selectedTask && (
            <TaskDetail
              task={selectedTask}
              headingRef={detailHeadingRef}
              readOnly={readOnly}
              onBack={() => {
                returnTaskId.current = selectedTask.id
                setSelectedTask(null)
              }}
              onEdit={() => setEditor('edit')}
            />
          )}
        </>
      )}
      <p className="task-announcement" role="status">{statusMessage}</p>
      <p className="task-announcement" role="alert">
        {result.kind === 'error' ? (readOnly ? 'No se pudieron cargar las tareas del proyecto.' : 'No se pudieron cargar las tareas de demostración.') : ''}
      </p>
    </div>
  )
}
