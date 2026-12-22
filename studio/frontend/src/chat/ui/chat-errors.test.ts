import { describe, expect, it } from 'vitest'
import { chatErrorCode, chatErrorKey } from './chat-errors'

describe('chat errors', () => {
  it('reads the code of a broker chat error', () => {
    expect(chatErrorCode('ipc: chat error (session_conflict): the conversation holds a provider session')).toBe('session_conflict')
    expect(chatErrorCode('ipc: chat error (cancelled): cancelled')).toBe('cancelled')
  })

  it('falls back to a generic code for unknown shapes', () => {
    expect(chatErrorCode('network down')).toBe('chat_failed')
  })

  it('maps known codes to explanations and unknown ones to the generic message', () => {
    expect(chatErrorKey('session_conflict')).toBe('chat.error.sessionConflict')
    expect(chatErrorKey('session_closed')).toBe('chat.error.sessionExpired')
    expect(chatErrorKey('duplicate_request')).toBe('chat.error.duplicate')
    expect(chatErrorKey('something_new')).toBe('chat.error.generic')
  })
})
