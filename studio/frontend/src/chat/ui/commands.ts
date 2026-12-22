import type { MessageKey } from '../../shared/i18n/messages'

// The command identifiers are stable English words: only the description goes
// through the i18n catalog.
export type ChatCommandID = 'help' | 'resume' | 'new' | 'clear' | 'cancel' | 'agent' | 'model'

export type ChatCommand = {
  id: ChatCommandID
  descriptionKey: MessageKey
  enabled: boolean
}

export const chatCommands: readonly ChatCommand[] = [
  { id: 'help', descriptionKey: 'chat.commands.help', enabled: true },
  { id: 'resume', descriptionKey: 'chat.commands.resume', enabled: true },
  { id: 'new', descriptionKey: 'chat.commands.new', enabled: true },
  { id: 'clear', descriptionKey: 'chat.commands.clear', enabled: true },
  { id: 'cancel', descriptionKey: 'chat.commands.cancel', enabled: true },
  { id: 'agent', descriptionKey: 'chat.commands.agent', enabled: true },
  { id: 'model', descriptionKey: 'chat.commands.model', enabled: true },
]

// filterCommands keeps the enabled commands whose identifier starts with the
// prefix, case-insensitively; the prefix may keep the leading slash.
export function filterCommands(prefix: string): ChatCommand[] {
  const normalized = prefix.trim().toLowerCase().replace(/^\//, '')
  return chatCommands.filter((command) => command.enabled && command.id.startsWith(normalized))
}

// commandByID resolves one identifier typed after the slash.
export function commandByID(id: string): ChatCommand | undefined {
  const normalized = id.trim().toLowerCase()
  return chatCommands.find((command) => command.id === normalized)
}

// commandArgument splits "/agent orchestrator" into the identifier and the
// rest of the line; null means the draft is not a slash command.
export function commandArgument(draft: string): { id: string; argument: string } | null {
  const trimmed = draft.trim()
  if (!trimmed.startsWith('/')) return null
  const body = trimmed.slice(1)
  const space = body.search(/\s/)
  if (space === -1) return { id: body.toLowerCase(), argument: '' }
  return { id: body.slice(0, space).toLowerCase(), argument: body.slice(space).trim() }
}

// palettePrefix is the text typed after the slash while the command still has
// no argument; a trailing space already starts the argument and hides it.
export function palettePrefix(draft: string): string | null {
  const trimmed = draft.trimStart()
  if (!trimmed.startsWith('/')) return null
  const body = trimmed.slice(1)
  return /\s/.test(body) ? null : body
}
