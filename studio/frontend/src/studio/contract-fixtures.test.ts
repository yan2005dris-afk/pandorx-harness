import { describe, expect, it } from 'vitest'

import checkpointAnswerRequest from '../../../../docs/architecture/fixtures/studio-contracts/checkpoint-answer-request-v1.json'
import checkpointAnswerResult from '../../../../docs/architecture/fixtures/studio-contracts/checkpoint-answer-result-v1.json'
import conversationRead from '../../../../docs/architecture/fixtures/studio-contracts/conversation-read-v1.json'
import errorStaleVersion from '../../../../docs/architecture/fixtures/studio-contracts/error-stale-version-v1.json'
import errorUnauthorized from '../../../../docs/architecture/fixtures/studio-contracts/error-unauthorized-v1.json'
import reviewDecisionRequest from '../../../../docs/architecture/fixtures/studio-contracts/review-decision-request-v1.json'
import reviewDecisionResult from '../../../../docs/architecture/fixtures/studio-contracts/review-decision-result-v1.json'
import runRead from '../../../../docs/architecture/fixtures/studio-contracts/run-read-v1.json'
import taskRead from '../../../../docs/architecture/fixtures/studio-contracts/task-read-v1.json'

import type { ReviewDecision, ReviewDecisionRequest, ReviewDecisionResult } from '../review/review-decision'
import type { ConversationView, RunView, TaskView } from './binding'

// Test-local contracts for fixtures that have no exported TypeScript type yet:
// the checkpoint answer and the JSON-RPC error data travel over the
// pandorx.job-subscription protocol, not over a pandorx.studio.* schema.
type ProtocolParams = {
  protocol: string
  version: number
  type: string
  request_id: string
  job_id: string
  after_cursor: unknown
  answer: string
  selections: string[] | null
  decision?: string
  feedback?: string
  command_id?: string
  expected_review_revision?: number
}

type AnswerAccepted = {
  protocol: string
  version: number
  type: string
  request_id: string
  job_id: string
  already_answered?: boolean
  job_state?: string
  runner_status?: string
}

type ErrorEnvelope = {
  protocol: string
  version: number
  type: string
  request_id: string
  error: { code: string; details?: Record<string, unknown> }
}

// Compile-time checks: a fixture that stops matching its contract fails tsc.
const taskContract = taskRead satisfies TaskView
const runContract = runRead satisfies RunView
const conversationContract = conversationRead satisfies ConversationView
const reviewResultContract = reviewDecisionResult satisfies ReviewDecisionResult
const checkpointRequestContract = checkpointAnswerRequest satisfies ProtocolParams
const checkpointResultContract = checkpointAnswerResult satisfies AnswerAccepted
const reviewParamsContract = reviewDecisionRequest satisfies ProtocolParams
const staleErrorContract = errorStaleVersion satisfies ErrorEnvelope
const unauthorizedErrorContract = errorUnauthorized satisfies ErrorEnvelope

// review-decision-request.json is the wire params, not the review use-case
// request: project the fields the latter owns.
const reviewRequestContract = {
  decision: reviewDecisionRequest.decision as ReviewDecision,
  command_id: reviewDecisionRequest.command_id,
  expected_review_revision: reviewDecisionRequest.expected_review_revision,
} satisfies ReviewDecisionRequest

const KNOWN_SCHEMAS = new Set<string>([
  'pandorx.studio.task/v1',
  'pandorx.studio.task_summary/v1',
  'pandorx.studio.task_list/v1',
  'pandorx.studio.run/v1',
  'pandorx.studio.conversation/v1',
  'pandorx.studio.message/v1',
  'pandorx.studio.review_decision_result/v1',
])

// acceptSchema mirrors the version policy of the client: a major version the
// client does not know is rejected, never guessed.
function acceptSchema(schema: string): string {
  if (!KNOWN_SCHEMAS.has(schema)) {
    throw new Error(`unknown Studio schema ${schema}`)
  }
  return schema
}

describe('A47.1 shared fixture contracts', () => {
  it('keeps every versioned fixture on a known schema', () => {
    const schemas = [
      taskContract.schema,
      runContract.schema,
      conversationContract.schema,
      ...conversationRead.messages.map((message) => message.schema),
      reviewResultContract.schema,
    ]
    for (const schema of schemas) {
      expect(acceptSchema(schema)).toBe(schema)
    }
  })

  it('rejects an unknown major version', () => {
    expect(() => acceptSchema('pandorx.studio.task/v2')).toThrow(/unknown Studio schema/)
    expect(() => acceptSchema('pandorx.studio.run/v99')).toThrow(/unknown Studio schema/)
  })

  it('keeps mutations on the job-subscription protocol', () => {
    for (const params of [checkpointRequestContract, reviewParamsContract]) {
      expect(params.protocol).toBe('pandorx.job-subscription')
      expect(params.version).toBe(1)
    }
    expect(checkpointRequestContract.type).toBe('answer')
    expect(checkpointResultContract.type).toBe('answer_accepted')
    expect(reviewParamsContract.type).toBe('review')
    expect(reviewParamsContract.expected_review_revision).toBe(4)
    expect(reviewRequestContract.decision).toBe('approve')
  })

  it('accepts missing optional fields', () => {
    const minimalTask: TaskView = {
      schema: 'pandorx.studio.task/v1',
      id: 'task-1',
      slug: 'example',
      title: 'Example',
      status: 'plan',
      revision: 1,
    }
    expect(minimalTask.chat_session_id).toBeUndefined()
    expect(minimalTask.subtasks).toBeUndefined()

    const minimalTransition: ReviewDecisionResult['transition'] = { confirmed: false }
    expect(minimalTransition.approval_id).toBeUndefined()

    const minimalError: ErrorEnvelope = {
      protocol: 'pandorx.job-subscription',
      version: 1,
      type: 'error',
      request_id: 'request-1',
      error: { code: 'unauthorized' },
    }
    expect(minimalError.error.details).toBeUndefined()
  })

  it('keeps the error fixtures honest', () => {
    expect(staleErrorContract.type).toBe('error')
    expect(staleErrorContract.error).toEqual({ code: 'stale_version', details: { expected: 3, current: 4 } })
    expect(unauthorizedErrorContract.error).toEqual({ code: 'unauthorized' })
  })
})
