// Eventos durables de Jobs y sesiones de suscripción (protocolo A24 v1).
// Agnóstico a React: la UI es un adaptador de entrada sobre estos tipos.

export const jobStates = ['queued', 'running', 'cancelling', 'cancelled', 'needs_input', 'awaiting_review_approval', 'done', 'failed', 'expired', 'skipped'] as const
export type JobState = (typeof jobStates)[number]

export const jobStateLabels: Record<JobState, string> = {
  queued: 'En cola',
  running: 'En ejecución',
  cancelling: 'Cancelando',
  cancelled: 'Cancelado',
  needs_input: 'Espera respuesta',
  awaiting_review_approval: 'Espera revisión',
  done: 'Terminado',
  failed: 'Fallido',
  expired: 'Expirado',
  skipped: 'Omitido',
}

export const jobEventKinds = ['job_state', 'pr_published'] as const
export type JobEventKind = (typeof jobEventKinds)[number]
export const jobEventKindLabels: Record<JobEventKind, string> = { job_state: 'Estado del Job', pr_published: 'PR publicada' }

export const jobEventActors = ['system', 'worker', 'human', 'child_checkpoint', 'admin', 'legacy'] as const
export type JobEventActor = (typeof jobEventActors)[number]
export const jobEventActorLabels: Record<JobEventActor, string> = { system: 'Sistema', worker: 'Worker', human: 'Persona', child_checkpoint: 'Checkpoint hijo', admin: 'Admin', legacy: 'Legado' }

// DelegateJobEvent: 16 campos JSON. Nunca pregunta, heartbeat, actividad, logs, output, task ni spans.
export type DurableJobEvent = {
  cursor: number
  group_id?: string
  kind: JobEventKind
  job_id?: string
  ticket_id?: string
  from_state?: JobState
  state?: JobState
  lineage_id?: string
  actor?: JobEventActor
  cause_code?: string
  lease_generation?: number
  repository?: string
  pr_number?: number
  pr_sha?: string
  pr_url?: string
  created_at: string
}

export const subscriptionStates = ['pending', 'accepted', 'error', 'closed'] as const
export type SubscriptionState = (typeof subscriptionStates)[number]
export const subscriptionStateLabels: Record<SubscriptionState, string> = { pending: 'Pendiente', accepted: 'Aceptada', error: 'Error', closed: 'Cerrada' }

export const subscriptionErrorOrigins = ['v1-contract', 'job-stdio-observed'] as const
export type SubscriptionErrorOrigin = (typeof subscriptionErrorOrigins)[number]
export const subscriptionErrorOriginLabels: Record<SubscriptionErrorOrigin, string> = {
  'v1-contract': 'Documentado en el contrato v1',
  'job-stdio-observed': 'Observado en job stdio',
}

// v1 documenta unsupported_version e invalid_cursor; job stdio añade los demás. No existe cursor_expired.
export type SubscriptionErrorCode =
  | 'unsupported_version' | 'invalid_cursor'
  | 'parse_error' | 'invalid_request' | 'invalid_params' | 'subscription_exists'
  | 'job_not_found' | 'internal_error' | 'subscription_not_found'
  | 'not_respondable' | 'invalid_answer' | 'method_not_found'

export type SubscriptionError = { code: SubscriptionErrorCode; origin: SubscriptionErrorOrigin }

// Identidad del envelope v1: protocol/version/type + request_id, subscription_id, job_id, after_cursor.
export type JobConnection = {
  request_id: string
  subscription_id?: string
  job_id: string
  after_cursor: number
  state: SubscriptionState
  error?: SubscriptionError
}

export type DemoJob = { id: string; title: string; state: JobState }

export type QuestionOption = { label: string; recommended?: boolean }

// La pregunta es estado actual del Job en needs_input, no contenido del evento durable.
// event_cursor la une de forma observada al evento needs_input que la hizo visible.
export type CheckpointQuestion = {
  event_cursor: number
  question: string
  options: QuestionOption[]
  multi_select: boolean
}

export const answerStatuses = ['pending', 'accepted', 'error'] as const
export type AnswerStatus = (typeof answerStatuses)[number]
export const answerStatusLabels: Record<AnswerStatus, string> = { pending: 'Pendiente', accepted: 'Aceptada', error: 'Error' }

// Códigos reales de jobs/answer en job stdio; no se inventan.
export const answerErrorCodes = ['not_respondable', 'invalid_answer'] as const
export type AnswerErrorCode = (typeof answerErrorCodes)[number]
export const answerErrorLabels: Record<AnswerErrorCode, string> = {
  not_respondable: 'La pregunta ya no admite respuesta',
  invalid_answer: 'La respuesta no es válida',
}

// answer_accepted cuando no hay runner: el Job queda en cola y no se ejecuta.
export type AcceptedAnswer = { type: 'answer_accepted'; job_state: JobState; runner_status: 'unavailable' }

export type CheckpointAnswer = {
  id: string
  event_cursor: number
  selections: string[]
  status: Exclude<AnswerStatus, 'pending'>
  error?: AnswerErrorCode
  accepted?: AcceptedAnswer
}

export type EventConsoleSnapshot = {
  job: DemoJob
  connections: JobConnection[]
  events: DurableJobEvent[]
  checkpoint?: CheckpointQuestion
  answers: CheckpointAnswer[]
}

// Estado de reanudación del cliente: el último cursor realmente recibido, nunca un cursor global no visto.
export function cursorCheckpoint(snapshot: EventConsoleSnapshot): number {
  const received = snapshot.events.reduce((last, event) => Math.max(last, event.cursor), 0)
  return Math.max(received, snapshot.connections[0]?.after_cursor ?? 0)
}

// Unión temporal pregunta↔evento: se busca por cursor, nunca por payload del evento.
export function checkpointEvent(snapshot: EventConsoleSnapshot): DurableJobEvent | undefined {
  return snapshot.checkpoint
    ? snapshot.events.find((event) => event.cursor === snapshot.checkpoint?.event_cursor)
    : undefined
}
