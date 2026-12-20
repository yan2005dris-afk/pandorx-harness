import type { AnswerErrorCode, CheckpointAnswer, EventConsoleSnapshot } from '../../domain/event-console'
import type { EventConsoleReader, EventConsoleScenario } from '../../ports/event-console-reader'

const repository = 'yan2005dris-afk/pandorx-harness'

// Fixtures sintéticos con las formas JSON reales de DelegateJobEvent y del envelope v1 de A24.
const snapshots: EventConsoleSnapshot[] = [
  {
    job: { id: 'job-u05-feed', title: 'Vista de eventos de Studio', state: 'needs_input' },
    connections: [
      { request_id: 'req-u05-001', subscription_id: 'sub-req-u05-001', job_id: 'job-u05-feed', after_cursor: 54, state: 'accepted' },
      { request_id: 'req-u04-018', subscription_id: 'sub-req-u04-018', job_id: 'job-u05-feed', after_cursor: 40, state: 'closed' },
    ],
    events: [
      { cursor: 57, kind: 'job_state', job_id: 'job-u05-feed', ticket_id: 'U05', from_state: 'queued', state: 'running', actor: 'worker', cause_code: 'claimed', lease_generation: 1, repository, created_at: '2026-12-16T09:02:11Z' },
      { cursor: 61, kind: 'job_state', job_id: 'job-u05-feed', ticket_id: 'U05', from_state: 'running', state: 'needs_input', actor: 'worker', cause_code: 'needs_input', lease_generation: 1, repository, created_at: '2026-12-16T09:04:37Z' },
      { cursor: 64, kind: 'job_state', job_id: 'job-u05-feed', ticket_id: 'U05', from_state: 'needs_input', state: 'running', actor: 'human', cause_code: 'human_answer', lease_generation: 2, repository, created_at: '2026-12-16T09:10:05Z' },
      { cursor: 68, kind: 'job_state', job_id: 'job-u05-feed', ticket_id: 'U05', from_state: 'running', state: 'needs_input', actor: 'worker', cause_code: 'needs_input', lease_generation: 2, repository, created_at: '2026-12-16T09:12:44Z' },
    ],
    checkpoint: {
      event_cursor: 68,
      question: '¿Qué debe mostrar Studio cuando el cursor global tiene huecos al filtrar por Job?',
      options: [
        { label: 'El hueco como normal: el cursor no es continuo por Job', recommended: true },
        { label: 'Cursores rellenados hasta el máximo visto' },
        { label: 'Reanudar desde el cursor global más alto' },
      ],
      multi_select: false,
    },
    answers: [],
  },
  {
    job: { id: 'job-u05-pr', title: 'Publicar la PR del contrato', state: 'done' },
    connections: [
      { request_id: 'req-u05-002', subscription_id: 'sub-req-u05-002', job_id: 'job-u05-pr', after_cursor: 73, state: 'accepted' },
    ],
    events: [
      { cursor: 77, kind: 'job_state', job_id: 'job-u05-pr', ticket_id: 'U05', from_state: 'running', state: 'done', actor: 'worker', cause_code: 'completed', lease_generation: 3, repository, created_at: '2026-12-16T10:20:09Z' },
      { cursor: 81, kind: 'pr_published', job_id: 'job-u05-pr', ticket_id: 'U05', actor: 'worker', repository, pr_number: 61, pr_sha: '4f1c2ab9d3e84b70a1c6f5d2e9b8a7c4d1e2f3a5', pr_url: 'https://github.com/yan2005dris-afk/pandorx-harness/pull/61', created_at: '2026-12-16T10:21:30Z' },
    ],
    answers: [],
  },
  {
    job: { id: 'job-u05-error', title: 'Consultar un Job no disponible', state: 'cancelled' },
    connections: [
      { request_id: 'req-u05-006', job_id: 'job-u05-error', after_cursor: 21, state: 'pending' },
      { request_id: 'req-u05-005', job_id: 'job-u05-error', after_cursor: 0, state: 'error', error: { code: 'invalid_cursor', origin: 'v1-contract' } },
      { request_id: 'req-u05-004', job_id: 'job-u05-error', after_cursor: 21, state: 'error', error: { code: 'job_not_found', origin: 'job-stdio-observed' } },
    ],
    events: [],
    answers: [],
  },
]

export function createMockEventConsole(scenario: EventConsoleScenario = 'sample'): EventConsoleReader {
  // Estado local de la sesión de demo: se pierde al recargar, como el resto del mock.
  const answersByJob = new Map<string, CheckpointAnswer[]>()
  let nextAnswer = 1

  function current(jobId?: string): EventConsoleSnapshot {
    const fixture = snapshots.find((item) => item.job.id === jobId) ?? snapshots[0]
    return { ...fixture, answers: answersByJob.get(fixture.job.id) ?? [] }
  }

  return {
    async read(jobId) {
      if (scenario !== 'sample') return { kind: scenario }
      return { kind: 'ready', jobs: snapshots.map((item) => item.job), snapshot: current(jobId) }
    },
    async answer(jobId, selections) {
      if (scenario !== 'sample') return { kind: 'unavailable' }
      const snapshot = current(jobId)
      const checkpoint = snapshot.checkpoint
      if (!checkpoint) return { kind: 'unavailable' }
      const history = answersByJob.get(snapshot.job.id) ?? []
      const responded = history.some((item) => item.status === 'accepted')
      const known = selections.every((label) => checkpoint.options.some((option) => option.label === label))
      // Reglas reales de jobs/answer: el Job debe seguir en needs_input y la selección ser válida.
      const error: AnswerErrorCode | undefined = snapshot.job.state !== 'needs_input' || responded
        ? 'not_respondable'
        : selections.length === 0 || (!checkpoint.multi_select && selections.length > 1) || !known
          ? 'invalid_answer'
          : undefined
      const answer: CheckpointAnswer = {
        id: `ans-u05-${nextAnswer++}`,
        event_cursor: checkpoint.event_cursor,
        selections: [...selections],
        status: error ? 'error' : 'accepted',
        ...(error
          ? { error }
          : { accepted: { type: 'answer_accepted', job_state: 'queued', runner_status: 'unavailable' } }),
      }
      answersByJob.set(snapshot.job.id, [answer, ...history])
      return { kind: 'answered', answer }
    },
  }
}
