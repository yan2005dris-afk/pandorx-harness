import { useEffect, useId, useState, type SelectHTMLAttributes } from 'react'
import { reviewBadges, type ReviewDecision, type ReviewOutcome } from '../review/review-decision'
import { Button, Field, Surface } from '../shared/ui/components'
import { useI18n } from '../shared/i18n/I18nProvider'
import type { MessageKey } from '../shared/i18n/messages'
import type { TaskView, WorkspacePaths } from './binding'
import { conversationOption, jobOptions } from './selection-options'
import type { StudioActions, WorkspaceActions } from './wails-studio'
import './studio.css'

// StudioSelection is the Job/task the real adapters act on, plus the local
// connection the IPC session needs.
export type StudioSelection = {
  jobID: string
  taskSlug: string
  runID: string
  conversationID: string
  socketPath: string
  workspace: string
  dbPath: string
}

type Outcome = { label: string; detail: string; review?: ReviewOutcome }

type LoadPhase = 'idle' | 'loading' | 'ready' | 'error'

type StudioSelectionPanelProps = {
  actions: StudioActions | null
  workspace: WorkspaceActions | null
  selection: StudioSelection
  onSelection: (patch: Partial<StudioSelection>) => void
  onWorkspaceOpened?: (paths: WorkspacePaths) => void
  workspaceOpened?: boolean
  onWorkspaceClosed?: () => void
}

const decisions: { id: ReviewDecision; label: MessageKey }[] = [
  { id: 'approve', label: 'studio.review.approve' },
  { id: 'reject', label: 'studio.review.reject' },
  { id: 'request_changes', label: 'studio.review.requestChanges' },
]

// Advanced fields keep their free text inputs: opening a folder fills them,
// but they can still be typed when the workspace is resolved by hand.
const advancedFields = [
  ['studio.field.run', 'runID'], ['studio.field.socket', 'socketPath'], ['studio.field.workspace', 'workspace'], ['studio.field.db', 'dbPath'],
] as const

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

type SelectFieldProps = SelectHTMLAttributes<HTMLSelectElement> & { label: string; helperText?: string }

// SelectField mirrors Field for native selects: visible label, same control
// styles and an optional helper message wired with aria-describedby.
function SelectField({ id, label, helperText, children, ...selectProps }: SelectFieldProps) {
  const generatedId = useId()
  const selectId = id ?? `select-${generatedId}`
  const messageId = helperText ? `${selectId}-message` : undefined
  return (
    <div className="field">
      <label htmlFor={selectId}>{label}</label>
      <select {...selectProps} id={selectId} aria-describedby={messageId}>{children}</select>
      {helperText && <p id={messageId} className="field-message">{helperText}</p>}
    </div>
  )
}

// reviewResult projects the outcome without ever reading `confirmed` from an
// acceptance that observed no transition (S7).
function reviewResult(t: (key: MessageKey) => string, label: string, result: ReviewOutcome): Outcome {
  return {
    label,
    review: result,
    detail: [result.approvalId && t('studio.result.approval').replace('{id}', result.approvalId),
      result.lineageState && t('studio.result.lineage').replace('{state}', result.lineageState),
      result.jobState && t('studio.result.job').replace('{state}', result.jobState)].filter(Boolean).join(' · ') || t('studio.result.noData'),
  }
}

// outcomeTone follows the same honest badges: a pending transition outranks an
// acceptance, and a failed action (no review) is an error.
function outcomeTone(outcome: Outcome): 'neutral' | 'ok' | 'pending' | 'error' {
  if (!outcome.review) return 'error'
  const tones = reviewBadges(outcome.review).map((badge) => badge.tone)
  if (tones.includes('pending')) return 'pending'
  if (tones.includes('ok')) return 'ok'
  return 'neutral'
}

export function StudioSelectionPanel({ actions, workspace, selection, onSelection, onWorkspaceOpened, workspaceOpened = false, onWorkspaceClosed }: StudioSelectionPanelProps) {
  const { t } = useI18n()
  const [commandID, setCommandID] = useState('')
  const [expectedRevision, setExpectedRevision] = useState('')
  const [feedback, setFeedback] = useState('')
  const [outcome, setOutcome] = useState<Outcome | null>(null)
  const [busy, setBusy] = useState(false)
  const [tasks, setTasks] = useState<TaskView[]>([])
  const [tasksPhase, setTasksPhase] = useState<LoadPhase>('idle')
  const [tasksError, setTasksError] = useState('')
  const [tasksReload, setTasksReload] = useState(0)
  const [detail, setDetail] = useState<TaskView | null>(null)
  const [detailPhase, setDetailPhase] = useState<LoadPhase>('idle')
  const [detailError, setDetailError] = useState('')

  // The task list belongs to the opened project: reload when a project is
  // opened, changed or closed, and on demand from the refresh button. The
  // effect only reads, so it can never loop.
  useEffect(() => {
    if (!workspace || !workspaceOpened) {
      setTasks([])
      setTasksPhase('idle')
      setTasksError('')
      return
    }
    let cancelled = false
    setTasksPhase('loading')
    setTasksError('')
    workspace.tasks('')
      .then((list) => {
        if (cancelled) return
        setTasks(list.tasks)
        setTasksPhase('ready')
      })
      .catch((error: unknown) => {
        if (cancelled) return
        setTasks([])
        setTasksError(errorMessage(error))
        setTasksPhase('error')
      })
    return () => { cancelled = true }
  }, [workspace, workspaceOpened, tasksReload])

  // The detail of the chosen task feeds both derived selects. The cleanup
  // drops the answer of a task that is no longer selected.
  useEffect(() => {
    if (!workspace || !selection.taskSlug) {
      setDetail(null)
      setDetailPhase('idle')
      setDetailError('')
      return
    }
    let cancelled = false
    setDetail(null)
    setDetailPhase('loading')
    setDetailError('')
    workspace.task(selection.taskSlug)
      .then((task) => {
        if (cancelled) return
        setDetail(task)
        setDetailPhase('ready')
      })
      .catch((error: unknown) => {
        if (cancelled) return
        setDetail(null)
        setDetailError(errorMessage(error))
        setDetailPhase('error')
      })
    return () => { cancelled = true }
  }, [workspace, selection.taskSlug])

  const jobs = detail ? jobOptions(detail) : []
  const conversation = detail ? conversationOption(detail) : null

  async function perform(label: string, action: () => Promise<Outcome>) {
    setBusy(true)
    try {
      setOutcome(await action())
    } catch (error) {
      setOutcome({ label, detail: error instanceof Error ? error.message : String(error) })
    } finally {
      setBusy(false)
    }
  }

  // Choosing a task resets the derived ids: a Job or conversation from the
  // previous task can never leak into the new one.
  function chooseTask(slug: string) {
    onSelection({ taskSlug: slug, jobID: '', conversationID: '' })
  }

  return (
    <Surface className="studio-panel" aria-labelledby="studio-panel-title">
      <div className="panel-heading">
        <div><p className="eyebrow">{t('studio.eyebrow')}</p><h2 id="studio-panel-title">{t('studio.title')}</h2></div>
        <span className="demo-tag">{actions ? t('studio.tag.broker') : t('studio.tag.noBinding')}</span>
      </div>
      {actions === null ? (
        <p role="status">{t('studio.noBinding')}</p>
      ) : (
        <>
          <section className="studio-section" aria-labelledby="studio-connection-title">
            <h3 id="studio-connection-title">{t('studio.connection.title')}</h3>
            <div className="studio-grid">
              <SelectField label={t('studio.field.task')} value={selection.taskSlug} onChange={(event) => chooseTask(event.target.value)}>
                <option value="">{t('studio.connection.chooseTask')}</option>
                {tasks.map((task) => <option key={task.slug} value={task.slug}>{task.title} ({task.slug})</option>)}
              </SelectField>
              <SelectField label={t('studio.field.job')} value={selection.jobID} disabled={jobs.length === 0} onChange={(event) => onSelection({ jobID: event.target.value })}>
                <option value="">{t('studio.connection.noJob')}</option>
                {jobs.map((option) => <option key={option.id} value={option.id}>{option.label}</option>)}
              </SelectField>
              <SelectField label={t('studio.field.conversation')} value={selection.conversationID} disabled={conversation === null} onChange={(event) => onSelection({ conversationID: event.target.value })}>
                <option value="">{t('studio.connection.noConversation')}</option>
                {conversation && <option value={conversation.id}>{t(conversation.label)}</option>}
              </SelectField>
            </div>
            {tasksPhase === 'loading' && <p className="studio-status" role="status">{t('studio.tasks.loading')}</p>}
            {tasksPhase === 'error' && <p className="studio-status studio-status--error" role="alert">{t('studio.tasks.error').replace('{error}', tasksError)}</p>}
            {tasksPhase === 'ready' && tasks.length === 0 && <p className="studio-status" role="status">{t('studio.tasks.empty')}</p>}
            {detailPhase === 'loading' && <p className="studio-status" role="status">{t('studio.tasks.detailLoading').replace('{slug}', selection.taskSlug)}</p>}
            {detailPhase === 'error' && <p className="studio-status studio-status--error" role="alert">{t('studio.tasks.detailError').replace('{slug}', selection.taskSlug).replace('{error}', detailError)}</p>}
            <div className="studio-actions">
              <Button type="button" variant="secondary" disabled={busy || !workspace || !workspaceOpened || tasksPhase === 'loading'} onClick={() => setTasksReload((count) => count + 1)}>{t('studio.tasks.refresh')}</Button>
            </div>
            <details className="studio-advanced">
              <summary>{t('studio.advanced')}</summary>
              <div className="studio-grid">
                {advancedFields.map(([label, key]) => (
                  <Field key={key} label={t(label)} value={selection[key]} onChange={(event) => onSelection({ [key]: event.target.value })} />
                ))}
              </div>
            </details>
            <div className="studio-actions">
              <Button type="button" variant="secondary" disabled={busy || !workspace} onClick={() => void perform(t('studio.outcome.folder'), async () => {
                if (!workspace) return { label: t('studio.outcome.folder'), detail: t('studio.outcome.noWailsBinding') }
                const picked = await workspace.open()
                if (!picked.workspace) return { label: t('studio.outcome.folder'), detail: t('studio.outcome.selectionCancelled') }
                if (!picked.initialized) {
                  return { label: t('studio.outcome.folderNoProject'), detail: t('studio.outcome.folderNoProjectDetail').replace('{workspace}', picked.workspace) }
                }
                onSelection({ workspace: picked.workspace, dbPath: picked.dbPath, socketPath: picked.socketPath })
                onWorkspaceOpened?.(picked)
                return { label: t('studio.outcome.folderOpened'), detail: t('studio.outcome.folderOpenedDetail').replace('{workspace}', picked.workspace).replace('{broker}', picked.broker) }
              })}>{workspaceOpened ? t('workspace.change') : t('workspace.open')}</Button>
              {workspaceOpened && (
                <Button type="button" variant="secondary" disabled={busy || !workspace} onClick={() => void perform(t('studio.outcome.project'), async () => {
                  await workspace?.close()
                  onWorkspaceClosed?.()
                  onSelection({ jobID: '', taskSlug: '', runID: '', conversationID: '', socketPath: '', workspace: '', dbPath: '' })
                  return { label: t('studio.outcome.projectClosed'), detail: t('studio.outcome.projectClosedDetail') }
                })}>{t('workspace.close')}</Button>
              )}
              <Button type="button" variant="secondary" disabled={busy || !selection.jobID || !selection.socketPath || !selection.workspace || !selection.dbPath} onClick={() => void perform(t('studio.outcome.connection'), async () => {
                await actions.connect(selection)
                return { label: t('studio.outcome.connection'), detail: t('studio.outcome.connectionStarted').replace('{job}', selection.jobID) }
              })}>{t('studio.connect')}</Button>
              <Button type="button" variant="secondary" disabled={busy} onClick={() => void perform(t('studio.outcome.connection'), async () => {
                await actions.stop()
                return { label: t('studio.outcome.connection'), detail: t('studio.outcome.connectionStopped') }
              })}>{t('studio.stop')}</Button>
            </div>
          </section>
          <section className="studio-section" aria-labelledby="studio-reads-title">
            <h3 id="studio-reads-title">{t('studio.reads.title')}</h3>
            <div className="studio-actions">
              <Button type="button" variant="secondary" disabled={busy || !selection.taskSlug} onClick={() => void perform(t('studio.field.task'), async () => {
                const task = await actions.readTask(selection.taskSlug)
                return { label: t('studio.reads.taskLabel').replace('{slug}', task.slug), detail: t('studio.reads.taskDetail').replace('{status}', task.status).replace('{revision}', String(task.revision)) }
              })}>{t('studio.reads.readTask')}</Button>
              <Button type="button" variant="secondary" disabled={busy} onClick={() => void perform(t('studio.reads.tasksLabel'), async () => {
                const list = await actions.readTasks('')
                return { label: t('studio.reads.tasksLabel'), detail: t('studio.reads.tasksDetail').replace('{count}', String(list.tasks.length)) }
              })}>{t('studio.reads.listTasks')}</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.runID} onClick={() => void perform(t('studio.field.run'), async () => {
                const run = await actions.readRun(selection.runID)
                return { label: t('studio.reads.runLabel').replace('{id}', run.id), detail: t('studio.reads.runDetail').replace('{state}', run.state).replace('{generation}', String(run.generation)) }
              })}>{t('studio.reads.readRun')}</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.conversationID} onClick={() => void perform(t('studio.field.conversation'), async () => {
                const conversation = await actions.readConversation(selection.conversationID)
                return { label: t('studio.reads.conversationLabel').replace('{id}', conversation.id), detail: t('studio.reads.conversationDetail').replace('{count}', String(conversation.message_count)) }
              })}>{t('studio.reads.readConversation')}</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.taskSlug} onClick={() => void perform(t('studio.outcome.authorization'), async () => {
                const run = await actions.authorizeRun({ task_slug: selection.taskSlug, command_id: commandID })
                return { label: t('studio.reads.runLabel').replace('{id}', run.id), detail: `${run.task.slug} · ${run.state}` }
              })}>{t('studio.reads.authorizeRun')}</Button>
            </div>
            <div className="studio-grid">
              <Field label={t('studio.field.commandId')} value={commandID} onChange={(event) => setCommandID(event.target.value)} helperText={t('studio.field.commandIdHelp')} />
              <Field label={t('studio.field.expectedRevision')} type="number" min={0} value={expectedRevision} onChange={(event) => setExpectedRevision(event.target.value)} helperText={t('studio.field.expectedRevisionHelp')} />
            </div>
          </section>
          <section className="studio-section" aria-labelledby="studio-review-title">
            <h3 id="studio-review-title">{t('studio.review.title')}</h3>
            <Field label={t('studio.field.feedback')} value={feedback} onChange={(event) => setFeedback(event.target.value)} />
            <div className="studio-actions">
              {decisions.map((decision) => (
                <Button key={decision.id} type="button" variant={decision.id === 'approve' ? 'primary' : 'secondary'} disabled={busy} onClick={() => void perform(t(decision.label), async () => reviewResult(t, t(decision.label), await actions.review({
                  decision: decision.id, feedback, command_id: commandID, expected_review_revision: Number(expectedRevision) || 0,
                })))}>{t(decision.label)}</Button>
              ))}
            </div>
          </section>
        </>
      )}
      {outcome && (
        <div className={`studio-outcome studio-outcome--${outcomeTone(outcome)}`} role="status" aria-live="polite">
          <div className="studio-outcome-head">
            <strong>{outcome.label}</strong>
            {outcome.review && (
              <p className="studio-badges">
                {reviewBadges(outcome.review).map((badge) => (
                  <span key={badge.label} className={`studio-badge studio-badge--${badge.tone}`}>{t(badge.label)}</span>
                ))}
              </p>
            )}
          </div>
          <p className="studio-outcome-detail">{outcome.detail}</p>
        </div>
      )}
      <p className="studio-note">{t('studio.note')}</p>
    </Surface>
  )
}
