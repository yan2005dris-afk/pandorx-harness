import type { MessageKey } from '../../shared/i18n/messages'

// chatErrorCode extracts the stable code from a broker chat error message
// ("ipc: chat error (session_conflict): ..."). Unknown shapes are generic.
export function chatErrorCode(message: string): string {
  const match = message.match(/chat error \(([a-z_]+)\)/)
  return match?.[1] ?? 'chat_failed'
}

const keys: Record<string, MessageKey> = {
  cancelled: 'chat.error.cancelled',
  timeout: 'chat.error.timeout',
  session_conflict: 'chat.error.sessionConflict',
  session_expired: 'chat.error.sessionExpired',
  session_closed: 'chat.error.sessionExpired',
  session_unavailable: 'chat.error.sessionUnavailable',
  duplicate_request: 'chat.error.duplicate',
}

// chatErrorKey maps a broker code to the explanation shown in the chat.
export function chatErrorKey(code: string): MessageKey {
  return keys[code] ?? 'chat.error.generic'
}
