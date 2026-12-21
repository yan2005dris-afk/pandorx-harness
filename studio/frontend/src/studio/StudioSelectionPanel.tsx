import { useState } from 'react'
import { reviewBadges, type ReviewDecision, type ReviewOutcome } from '../review/review-decision'
import { Button, Field, Surface } from '../shared/ui/components'
import { useI18n } from '../shared/i18n/I18nProvider'
import type { WorkspacePaths } from './binding'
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

type StudioSelectionPanelProps = {
  actions: StudioActions | null
  workspace: WorkspaceActions | null
  selection: StudioSelection
  onSelection: (patch: Partial<StudioSelection>) => void
  onWorkspaceOpened?: (paths: WorkspacePaths) => void
  workspaceOpened?: boolean
  onWorkspaceClosed?: () => void
}

const decisions: { id: ReviewDecision; label: string }[] = [
  { id: 'approve', label: 'Aprobar revisión' },
  { id: 'reject', label: 'Rechazar revisión' },
  { id: 'request_changes', label: 'Pedir cambios' },
]

// reviewResult projects the outcome without ever reading `confirmed` from an
// acceptance that observed no transition (S7).
function reviewResult(label: string, result: ReviewOutcome): Outcome {
  return {
    label,
    review: result,
    detail: [result.approvalId && `aprobación ${result.approvalId}`,
      result.lineageState && `lineage ${result.lineageState}`,
      result.jobState && `job ${result.jobState}`].filter(Boolean).join(' · ') || 'sin datos durables',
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

  return (
    <Surface className="studio-panel" aria-labelledby="studio-panel-title">
      <div className="panel-heading">
        <div><p className="eyebrow">Conexión Studio</p><h2 id="studio-panel-title">Job y tarea</h2></div>
        <span className="demo-tag">{actions ? 'BROKER IPC' : 'SIN BINDING WAILS'}</span>
      </div>
      {actions === null ? (
        <p role="status">No hay binding Wails en esta ventana: los adapters reales solo actúan con binding Wails y se conservan los datos de demostración.</p>
      ) : (
        <>
          <section className="studio-section" aria-labelledby="studio-connection-title">
            <h3 id="studio-connection-title">Conexión</h3>
            <div className="studio-grid">
              {([
                ['Job', 'jobID'], ['Tarea', 'taskSlug'], ['Run', 'runID'], ['Conversación', 'conversationID'],
                ['Socket IPC', 'socketPath'], ['Workspace', 'workspace'], ['Base de datos', 'dbPath'],
              ] as const).map(([label, key]) => (
                <Field key={key} label={label} value={selection[key]} onChange={(event) => onSelection({ [key]: event.target.value })} />
              ))}
            </div>
            <div className="studio-actions">
              <Button type="button" variant="secondary" disabled={busy || !workspace} onClick={() => void perform('Carpeta', async () => {
                if (!workspace) return { label: 'Carpeta', detail: 'sin binding Wails' }
                const picked = await workspace.open()
                if (!picked.workspace) return { label: 'Carpeta', detail: 'selección cancelada' }
                if (!picked.initialized) {
                  return { label: 'Carpeta sin proyecto', detail: `${picked.workspace} · no hay un proyecto Pandorx inicializado` }
                }
                onSelection({ workspace: picked.workspace, dbPath: picked.dbPath, socketPath: picked.socketPath })
                onWorkspaceOpened?.(picked)
                return { label: 'Carpeta abierta', detail: `${picked.workspace} · broker ${picked.broker}` }
              })}>{workspaceOpened ? t('workspace.change') : t('workspace.open')}</Button>
              {workspaceOpened && (
                <Button type="button" variant="secondary" disabled={busy || !workspace} onClick={() => void perform('Proyecto', async () => {
                  await workspace?.close()
                  onWorkspaceClosed?.()
                  onSelection({ jobID: '', taskSlug: '', runID: '', conversationID: '', socketPath: '', workspace: '', dbPath: '' })
                  return { label: 'Proyecto cerrado', detail: 'el tablero vuelve a la demostración' }
                })}>{t('workspace.close')}</Button>
              )}
              <Button type="button" variant="secondary" disabled={busy || !selection.jobID || !selection.socketPath || !selection.workspace || !selection.dbPath} onClick={() => void perform('Conexión', async () => {
                await actions.connect(selection)
                return { label: 'Conexión', detail: `sesión iniciada para ${selection.jobID}` }
              })}>Conectar</Button>
              <Button type="button" variant="secondary" disabled={busy} onClick={() => void perform('Conexión', async () => {
                await actions.stop()
                return { label: 'Conexión', detail: 'sesión detenida' }
              })}>Detener</Button>
            </div>
          </section>
          <section className="studio-section" aria-labelledby="studio-reads-title">
            <h3 id="studio-reads-title">Lecturas</h3>
            <div className="studio-actions">
              <Button type="button" variant="secondary" disabled={busy || !selection.taskSlug} onClick={() => void perform('Tarea', async () => {
                const task = await actions.readTask(selection.taskSlug)
                return { label: `Tarea ${task.slug}`, detail: `${task.status} · revisión ${task.revision}` }
              })}>Leer tarea</Button>
              <Button type="button" variant="secondary" disabled={busy} onClick={() => void perform('Tareas', async () => {
                const list = await actions.readTasks('')
                return { label: 'Tareas', detail: `${list.tasks.length} tareas en el tablero` }
              })}>Listar tareas</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.runID} onClick={() => void perform('Run', async () => {
                const run = await actions.readRun(selection.runID)
                return { label: `Run ${run.id}`, detail: `${run.state} · generación ${run.generation}` }
              })}>Leer run</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.conversationID} onClick={() => void perform('Conversación', async () => {
                const conversation = await actions.readConversation(selection.conversationID)
                return { label: `Conversación ${conversation.id}`, detail: `${conversation.message_count} mensajes` }
              })}>Leer conversación</Button>
              <Button type="button" variant="secondary" disabled={busy || !selection.taskSlug} onClick={() => void perform('Autorización', async () => {
                const run = await actions.authorizeRun({ task_slug: selection.taskSlug, command_id: commandID })
                return { label: `Run ${run.id}`, detail: `${run.task.slug} · ${run.state}` }
              })}>Autorizar run</Button>
            </div>
            <div className="studio-grid">
              <Field label="Command id" value={commandID} onChange={(event) => setCommandID(event.target.value)} helperText="Idempotencia de la mutación" />
              <Field label="Revisión esperada" type="number" min={0} value={expectedRevision} onChange={(event) => setExpectedRevision(event.target.value)} helperText="0 omite el chequeo" />
            </div>
          </section>
          <section className="studio-section" aria-labelledby="studio-review-title">
            <h3 id="studio-review-title">Revisión</h3>
            <Field label="Feedback de revisión" value={feedback} onChange={(event) => setFeedback(event.target.value)} />
            <div className="studio-actions">
              {decisions.map((decision) => (
                <Button key={decision.id} type="button" variant={decision.id === 'approve' ? 'primary' : 'secondary'} disabled={busy} onClick={() => void perform(decision.label, async () => reviewResult(decision.label, await actions.review({
                  decision: decision.id, feedback, command_id: commandID, expected_review_revision: Number(expectedRevision) || 0,
                })))}>{decision.label}</Button>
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
                  <span key={badge.label} className={`studio-badge studio-badge--${badge.tone}`}>{badge.label}</span>
                ))}
              </p>
            )}
          </div>
          <p className="studio-outcome-detail">{outcome.detail}</p>
        </div>
      )}
      <p className="studio-note">Los adapters reales solo actúan con binding Wails; sin él se conservan los datos de demostración.</p>
    </Surface>
  )
}
