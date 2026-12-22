// Contratos de la decisión de revisión (A46 §4.2). Aceptación y transición
// confirmada son hechos distintos: la UI nunca presenta una aceptación como
// una transición hecha (S7).
import type { MessageKey } from '../shared/i18n/messages'

export type ReviewDecision = 'approve' | 'reject' | 'request_changes'

export type ReviewTransition = {
  confirmed: boolean
  lineage_id?: string
  lineage_state?: string
  job_state?: string
  approval_id?: string
  task_slug?: string
  task_status?: string
  task_revision?: number
}

export type ReviewDecisionResult = {
  schema: string
  command_id?: string
  accepted: boolean
  transition: ReviewTransition
}

// ReviewDecisionRequest es el pedido tal como viaja por el broker: command id
// idempotente y revisión esperada, que rechaza decidir sobre trabajo no leído.
export type ReviewDecisionRequest = {
  decision: ReviewDecision
  feedback?: string
  command_id?: string
  expected_review_revision?: number
}

// ReviewOutcome separa lo aceptado de lo observado: `confirmed` solo existe en
// la variante 'confirmed', así que nadie pinta una aceptación como hecha sin
// estrechar el tipo antes.
export type ReviewOutcome =
  | { kind: 'not_accepted'; approvalId?: string; lineageState?: string; jobState?: string }
  | { kind: 'accepted'; approvalId?: string; lineageState?: string; jobState?: string }
  | { kind: 'confirmed'; approvalId?: string; lineageState?: string; jobState?: string }

export function reviewOutcome(result: ReviewDecisionResult): ReviewOutcome {
  const shared = {
    approvalId: result.transition.approval_id,
    lineageState: result.transition.lineage_state,
    jobState: result.transition.job_state,
  }
  if (!result.accepted) {
    return { kind: 'not_accepted', ...shared }
  }
  return result.transition.confirmed ? { kind: 'confirmed', ...shared } : { kind: 'accepted', ...shared }
}

// ReviewBadge is what the UI may show: the tone carries the honest state, so
// an acceptance without a transition can never be painted as confirmed.
export type ReviewBadge = { label: MessageKey; tone: 'neutral' | 'ok' | 'pending' }

export function reviewBadges(outcome: ReviewOutcome): ReviewBadge[] {
  if (outcome.kind === 'not_accepted') {
    return [{ label: 'review.badge.notAccepted', tone: 'neutral' }]
  }
  if (outcome.kind === 'accepted') {
    return [{ label: 'review.badge.accepted', tone: 'ok' }, { label: 'review.badge.transitionPending', tone: 'pending' }]
  }
  return [{ label: 'review.badge.accepted', tone: 'ok' }, { label: 'review.badge.transitionConfirmed', tone: 'ok' }]
}

// ReviewBinding es lo que el adaptador necesita del binding Wails.
export type ReviewBinding = {
  ReviewJob(request: ReviewDecisionRequest): Promise<ReviewDecisionResult>
}

// createWailsReviewDecider implementa el adaptador sobre el broker IPC.
export function createWailsReviewDecider(binding: ReviewBinding) {
  return {
    async decide(request: ReviewDecisionRequest): Promise<ReviewOutcome> {
      return reviewOutcome(await binding.ReviewJob(request))
    },
  }
}
