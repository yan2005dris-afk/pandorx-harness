import type { MessageKey } from '../../shared/i18n/messages'

export function chatSenderKey(role: string): MessageKey {
  if (role === 'user') return 'chat.sender.user'
  if (role === 'assistant' || role === 'orchestrator') return 'chat.sender.orchestrator'
  return 'chat.sender.unknown'
}