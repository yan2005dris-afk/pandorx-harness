import { useEffect, useRef, useState, type DragEvent } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import type { MessageKey } from '../../shared/i18n/messages'
import { Button, Surface } from '../../shared/ui/components'
import { taskStatuses, taskStatusLabelKeys, type Task, type TaskDraft, type TaskStatus } from '../domain/task'
import type { TaskBoardActions } from '../application/task-board'
import type { TaskListResult, TaskScenario } from '../ports/task-repository'
import { TaskDetail } from './TaskDetail'
import { TaskEditor } from './TaskEditor'
import './tasks.css'

const scenarios: { id: TaskScenario; label: MessageKey }[] = [
  { id: 'sample', label: 'tasks.scenario.sample' },
  { id: 'loading', label: 'tasks.scenario.loading' },
  { id: 'empty', label: 'tasks.scenario.empty' },
  { id: 'error', label: 'tasks.scenario.error' },
]

type TaskBoardProps = {
  board: TaskBoardActions
  scenario: TaskScenario
  onScenarioChange: (scenario: TaskScenario) => void
}

export function TaskBoard({ board, scenario, onScenarioChange }: TaskBoardProps) {
  const { t } = useI18n()
  const { capabilities } = board
  // The project board has no full edit: that is the only current board with
  // create/move but without edit, so it also selects the project copy.
  const projectBoard = !capabilities.edit
  const [result, setResult] = useState<TaskListResult>({ kind: 'loading' })
  const [selectedTask, setSelectedTask] = useState<Task | null>(null)
  const [editor, setEditor] = useState<'create' | 'edit' | null>(null)
  const [revision, setRevision] = useState(0)
  const [saveError, setSaveError] = useState(false)
  const [mutationError, setMutationError] = useState('')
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
    const viewTitle = editor === 'create' ? t('tasks.view.create') : editor === 'edit' ? t('tasks.view.edit') : selectedTask?.title ?? t('tasks.board.title')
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

  // mutationMessage keeps the broker message, and explains the stale revision
  // conflict in the terms of the board.
  function mutationMessage(error: unknown): string {
    const message = error instanceof Error ? error.message : String(error)
    return /stale_version|task revision moved/.test(message) ? t('tasks.error.stale') : message
  }

  async function saveTask(draft: TaskDraft) {
    setSaveError(false)
    setMutationError('')
    try {
      const saved = editor === 'edit' && selectedTask
        ? await board.update(selectedTask.id, draft)
        : await board.create(draft)
      if (!saved) throw new Error('Task not found')
      setSelectedTask(saved)
      setEditor(null)
      setRevision((value) => value + 1)
      setAnnouncement(editor === 'edit' || !projectBoard
        ? t('tasks.announce.saved')
        : t('tasks.announce.created').replace('{title}', saved.title))
    } catch (error) {
      setSaveError(true)
      setMutationError(mutationMessage(error))
    }
  }

  async function moveTask(task: Task, status: TaskStatus) {
    if (!capabilities.move || task.status === status) return
    setMutationError('')
    try {
      const moved = await board.move(task.id, status)
      if (!moved) return
      pendingFocusTaskId.current = moved.id
      setSelectedTask((current) => (current && current.id === moved.id ? moved : current))
      setAnnouncement(t('tasks.announce.moved')
        .replace('{title}', moved.title)
        .replace('{status}', t(taskStatusLabelKeys[moved.status])))
      setRevision((value) => value + 1)
    } catch (error) {
      setMutationError(mutationMessage(error))
    }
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
    ? projectBoard ? t('tasks.board.loadingProject') : t('tasks.board.loadingSample')
    : result.kind === 'empty'
      ? projectBoard ? t('tasks.board.projectEmpty') : t('tasks.board.sampleEmpty')
      : result.kind === 'error'
        ? ''
        : announcement

  return (
    <div className="tasks-view">
      {mutationError && <p className="task-mutation-error" role="alert">{mutationError}</p>}
      {editor && (editor === 'create' ? capabilities.create : capabilities.edit) ? (
        <TaskEditor
          task={editor === 'edit' ? selectedTask ?? undefined : undefined}
          headingRef={headingRef}
          saveError={saveError}
          requireSlug={editor === 'create' && projectBoard}
          onCancel={() => {
            if (!selectedTask) returnTaskId.current = 'create'
            setEditor(null)
            setSaveError(false)
            setMutationError('')
          }}
          onSave={saveTask}
        />
      ) : (
        <>
          <Surface className="task-surface task-board-panel" aria-labelledby="task-board-title">
            <div className="task-board-heading">
              <div>
                <h2 id="task-board-title" ref={headingRef} tabIndex={-1}>
                  {result.kind === 'ready' ? t('tasks.board.title') : result.kind === 'error' ? t('tasks.board.errorTitle') : result.kind === 'empty' ? t('tasks.board.emptyTitle') : t('tasks.board.loadingTitle')}
                </h2>
                <p>
                  {projectBoard && <span className="task-readonly-tag">{t('tasks.board.projectTag')}</span>}
                  {projectBoard
                    ? t('tasks.board.projectDescription')
                    : result.kind === 'ready'
                      ? t('tasks.board.sampleDescription')
                      : t('tasks.board.scenarioDescription')}
                </p>
              </div>
              {capabilities.create && result.kind === 'ready' && (
                <Button id="create-task-button" type="button" onClick={() => { setSaveError(false); setMutationError(''); setEditor('create') }}>
                  {t('tasks.board.create')}
                </Button>
              )}
            </div>
            {capabilities.edit && (
              <label className="task-scenario">
                <span>{t('tasks.board.scenarioLabel')}</span>
                <select value={scenario} onChange={(event) => {
                  setAnnouncement('')
                  setMutationError('')
                  onScenarioChange(event.target.value as TaskScenario)
                }}>
                  {scenarios.map((option) => <option key={option.id} value={option.id}>{t(option.label)}</option>)}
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
                        if (!capabilities.move) return
                        event.preventDefault()
                        event.dataTransfer.dropEffect = 'move'
                        setDropStatus((current) => (current === status ? current : status))
                      }}
                      onDragLeave={(event) => {
                        if (!capabilities.move) return
                        const next = event.relatedTarget
                        if (next instanceof Node && event.currentTarget.contains(next)) return
                        setDropStatus((current) => (current === status ? null : current))
                      }}
                      onDrop={(event) => {
                        if (!capabilities.move) return
                        event.preventDefault()
                        setDropStatus(null)
                        const id = event.dataTransfer.getData('text/plain')
                        const task = result.tasks.find((item) => item.id === id)
                        if (task) void moveTask(task, status)
                      }}
                    >
                      <h3 id={headingId}>{t(taskStatusLabelKeys[status])} <span className="task-column-count">{tasks.length}</span></h3>
                      {tasks.length ? (
                        <ul className="task-list">
                          {tasks.map((task) => (
                            <li
                              key={task.id}
                              className={`task-card${draggingTaskId === task.id ? ' task-card--dragging' : ''}`}
                              draggable={capabilities.move}
                              onDragStart={capabilities.move ? (event) => startDrag(event, task) : undefined}
                              onDragEnd={capabilities.move ? endDrag : undefined}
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
                                    .catch(() => setAnnouncement(t('tasks.announce.openError')))
                                }}
                              >
                                <span className={`task-status task-status--${task.status}`}><span className="task-status-dot" aria-hidden="true" />{t(taskStatusLabelKeys[task.status])}</span>
                                <strong>{task.title}</strong>
                                <span className="task-card-summary">{task.summary}</span>
                                <span className="task-card-action" aria-hidden="true">{t('tasks.board.openDetail')}</span>
                              </button>
                              {capabilities.move && (
                                <div className="task-card-move">
                                  <span className="task-card-move-label" aria-hidden="true">{t('tasks.board.moveTo')}</span>
                                  <select
                                    className="task-card-move-select"
                                    aria-label={t('tasks.board.moveTask').replace('{title}', task.title)}
                                    value={task.status}
                                    onChange={(event) => { void moveTask(task, event.target.value as TaskStatus) }}
                                  >
                                    {taskStatuses.map((value) => <option key={value} value={value}>{t(taskStatusLabelKeys[value])}</option>)}
                                  </select>
                                </div>
                              )}
                            </li>
                          ))}
                        </ul>
                      ) : <p className="task-column-empty">{t('tasks.board.emptyColumn')}</p>}
                    </section>
                  )
                })}
              </div>
            ) : (
              <div className={`task-state task-state--${result.kind}`}>
                <p>
                  {result.kind === 'error'
                    ? projectBoard ? t('tasks.board.errorProject') : t('tasks.board.errorIntentional')
                    : result.kind === 'empty'
                      ? projectBoard ? t('tasks.board.projectEmpty') : t('tasks.board.emptyIntentional')
                      : projectBoard ? t('tasks.board.loadingProjectBoard') : t('tasks.board.loadingIntentional')}
                </p>
              </div>
            )}
          </Surface>
          {selectedTask && (
            <TaskDetail
              task={selectedTask}
              headingRef={detailHeadingRef}
              readOnly={!capabilities.edit}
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
        {result.kind === 'error' ? (projectBoard ? t('tasks.board.alertProject') : t('tasks.board.alertSample')) : ''}
      </p>
    </div>
  )
}
