import { describe, expect, it } from 'vitest'
import { reviewBadges, reviewOutcome, type ReviewDecisionResult } from './review-decision'

function result(accepted = true, confirmed = false): ReviewDecisionResult {
  return {
    schema: 'pandorx.studio.review_decision_result/v1',
    command_id: 'cmd-1',
    accepted,
    transition: {
      confirmed,
      approval_id: 'apr_1',
      lineage_id: 'lin_1',
      lineage_state: confirmed ? 'approved' : 'awaiting_review_approval',
    },
  }
}

describe('reviewOutcome', () => {
  it('never confirms an acceptance without a transition', () => {
    const outcome = reviewOutcome(result(true, false))
    expect(outcome.kind).toBe('accepted')
    const badges = reviewBadges(outcome)
    expect(badges).toContainEqual({ label: 'review.badge.transitionPending', tone: 'pending' })
    expect(badges.some((badge) => badge.label === 'review.badge.transitionConfirmed')).toBe(false)
  })

  it('confirms the observed transition', () => {
    const outcome = reviewOutcome(result(true, true))
    expect(outcome).toMatchObject({ kind: 'confirmed', approvalId: 'apr_1', lineageState: 'approved' })
    expect(reviewBadges(outcome)).toContainEqual({ label: 'review.badge.transitionConfirmed', tone: 'ok' })
  })

  it('keeps a refused decision unaccepted', () => {
    const outcome = reviewOutcome(result(false, false))
    expect(outcome.kind).toBe('not_accepted')
    expect(reviewBadges(outcome)).toEqual([{ label: 'review.badge.notAccepted', tone: 'neutral' }])
  })
})
