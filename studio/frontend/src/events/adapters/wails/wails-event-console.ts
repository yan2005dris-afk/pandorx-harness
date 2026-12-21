import type { CheckpointAnswer, DemoJob, DurableJobEvent, EventConsoleSnapshot, JobState, SubscriptionState } from '../../domain/event-console'
import type { EventConsoleAnswerResult, EventConsoleReader, EventConsoleResult } from '../../ports/event-console-reader'
import { callByName, hasWailsRuntime } from '../../../studio/wails-runtime'

// Binding generado por Wails a partir de studio/session_service.go. Es la única
// puerta del frontend al harness: nunca hay acceso a SQLite desde aquí.
export type SessionServiceBinding = {
  Start(jobID: string, socketPath: string, workspace: string, dbPath: string): Promise<void>
  Snapshot(): Promise<WailsSnapshot>
  Checkpoint(): Promise<WailsCheckpoint>
  Answer(answer: string): Promise<WailsAnswerAccepted>
  AnswerSelections(selections: string[]): Promise<WailsAnswerAccepted>
  Stop(): Promise<void>
}

type WailsSnapshot = { job_id: string; state: string; stale: boolean; cursor: number; events: DurableJobEvent[] | null }
type WailsCheckpoint = { state: string; question?: string; options?: { label: string; recommended?: boolean }[]; multi_select?: boolean }
type WailsAnswerAccepted = { type: string; request_id: string; job_id: string; already_answered?: boolean; job_state?: JobState; runner_status?: string }

export type SessionOptions = { jobID: string; socketPath: string; workspace: string; dbPath: string }

// createSessionServiceBinding devuelve el servicio Wails si la app corre
// dentro de Wails; fuera de la webview no hay binding nativo.
export function createSessionServiceBinding(): SessionServiceBinding | undefined {
  if (!hasWailsRuntime()) return undefined
  return {
    Start: (jobID, socketPath, workspace, dbPath) => callByName<void>('main.SessionService.Start', jobID, socketPath, workspace, dbPath),
    Snapshot: () => callByName<WailsSnapshot>('main.SessionService.Snapshot'),
    Checkpoint: () => callByName<WailsCheckpoint>('main.SessionService.Checkpoint'),
    Answer: (answer) => callByName<WailsAnswerAccepted>('main.SessionService.Answer', answer),
    AnswerSelections: (selections) => callByName<WailsAnswerAccepted>('main.SessionService.AnswerSelections', selections),
    Stop: () => callByName<void>('main.SessionService.Stop'),
  }
}

// wailsBinding devuelve el servicio Wails si la app corre dentro de Wails.
export function wailsBinding(): SessionServiceBinding | undefined {
  return createSessionServiceBinding()
}

// subscriptionState traduce el estado honesto de la sesión (stale mientras
// reintenta) al vocabulario de la UI.
function subscriptionState(snapshot: WailsSnapshot): SubscriptionState {
  if (snapshot.stale) {
    return 'pending'
  }
  if (snapshot.state === 'closed') {
    return 'closed'
  }
  return 'accepted'
}

// jobState es el último estado observado en el feed; el snapshot no inventa uno.
function jobState(events: DurableJobEvent[]): JobState {
  for (let i = events.length - 1; i >= 0; i -= 1) {
    if (events[i].state) {
      return events[i].state as JobState
    }
  }
  return 'running'
}

// toSnapshot proyecta el snapshot acotado de la sesión al modelo de la consola.
function toSnapshot(snapshot: WailsSnapshot, checkpoint: WailsCheckpoint): EventConsoleSnapshot {
  const events = (snapshot.events ?? []).filter((event) => event.kind === 'job_state' || event.kind === 'pr_published')
  const job: DemoJob = { id: snapshot.job_id, title: snapshot.job_id, state: jobState(events) }
  const projected: EventConsoleSnapshot = {
    job,
    connections: [{ request_id: 'wails-session', job_id: snapshot.job_id, after_cursor: snapshot.cursor, state: subscriptionState(snapshot) }],
    events,
    answers: [],
  }
  if (checkpoint.question) {
    const lastNeedsInput = [...events].reverse().find((event) => event.state === 'needs_input')
    projected.checkpoint = {
      event_cursor: lastNeedsInput?.cursor ?? snapshot.cursor,
      question: checkpoint.question,
      options: checkpoint.options ?? [],
      multi_select: checkpoint.multi_select ?? false,
    }
  }
  return projected
}

// createWailsEventConsole implementa el puerto sobre la sesión IPC real.
export function createWailsEventConsole(binding: SessionServiceBinding, options: SessionOptions): EventConsoleReader {
  return {
    async read(jobId?: string): Promise<EventConsoleResult> {
      try {
        await binding.Start(jobId ?? options.jobID, options.socketPath, options.workspace, options.dbPath)
        const snapshot = await binding.Snapshot()
        if (!snapshot.events?.length) {
          return { kind: 'empty' }
        }
        const checkpoint = await binding.Checkpoint()
        const projected = toSnapshot(snapshot, checkpoint)
        return { kind: 'ready', jobs: [projected.job], snapshot: projected }
      } catch {
        return { kind: 'error' }
      }
    },
    async answer(jobId: string, selections: string[]): Promise<EventConsoleAnswerResult> {
      try {
        // El broker valida que texto y selecciones sean mutuamente excluyentes:
        // una sola opción viaja como texto y varias como selecciones.
        const accepted = selections.length === 1
          ? await binding.Answer(selections[0])
          : await binding.AnswerSelections(selections)
        const answer: CheckpointAnswer = { id: accepted.request_id, event_cursor: 0, selections, status: 'accepted' }
        if (accepted.job_state && accepted.runner_status === 'unavailable') {
          answer.accepted = { type: 'answer_accepted', job_state: accepted.job_state, runner_status: 'unavailable' }
        }
        return { kind: 'answered', answer }
      } catch {
        return { kind: 'unavailable' }
      }
    },
  }
}
