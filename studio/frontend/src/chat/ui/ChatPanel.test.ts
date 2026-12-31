import { afterEach, describe, expect, it, vi } from 'vitest'

import { activePaletteDescendant, paletteOptionID } from './chat-accessibility'
import { activateChatDraftWorkspace, chatDraftStorageKey, readChatDraft, writeChatDraft } from './chat-drafts'
import { chatSenderKey } from './chat-messages'
import { messages } from '../../shared/i18n/messages'

function memoryStorage(): Storage {
  const values = new Map<string, string>()
  return {
    get length() { return values.size },
    clear: () => values.clear(),
    getItem: (key) => values.get(key) ?? null,
    key: (index) => [...values.keys()][index] ?? null,
    removeItem: (key) => { values.delete(key) },
    setItem: (key, value) => { values.set(key, String(value)) },
  } as Storage
}

afterEach(() => vi.unstubAllGlobals())

describe('chat composer drafts', () => {
  it('isolates drafts by workspace and conversation and removes the sent or cleared draft', () => {
    const storage = memoryStorage()
    vi.stubGlobal('window', { sessionStorage: storage })
    const first = chatDraftStorageKey('/workspace-a', 'conversation-1')
    const second = chatDraftStorageKey('/workspace-a', 'conversation-2')
    const otherWorkspace = chatDraftStorageKey('/workspace-b', 'conversation-1')

    writeChatDraft(first, 'draft one')
    writeChatDraft(second, 'draft two')
    writeChatDraft(otherWorkspace, 'draft three')

    expect(new Set([first, second, otherWorkspace]).size).toBe(3)
    expect(readChatDraft(first)).toBe('draft one')
    writeChatDraft(first, '')
    expect(readChatDraft(first)).toBe('')
    expect(readChatDraft(second)).toBe('draft two')
  })

  it('uses a distinct key for a new conversation and clears drafts when the project changes', () => {
    const storage = memoryStorage()
    vi.stubGlobal('window', { sessionStorage: storage })
    const newConversation = chatDraftStorageKey('/workspace-a', '')
    const existingConversation = chatDraftStorageKey('/workspace-a', 'conversation-1')
    writeChatDraft(newConversation, 'unsent')
    writeChatDraft(existingConversation, 'also unsent')
    activateChatDraftWorkspace('/workspace-a')

    activateChatDraftWorkspace('/workspace-b')

    expect(newConversation).not.toBe(existingConversation)
    expect(readChatDraft(newConversation)).toBe('')
    expect(readChatDraft(existingConversation)).toBe('')
  })

  it('tolerates unavailable sessionStorage and server-side rendering', () => {
    vi.stubGlobal('window', undefined)
    expect(readChatDraft(chatDraftStorageKey('/workspace-a', 'conversation-1'))).toBe('')
    expect(() => writeChatDraft('key', 'draft')).not.toThrow()
    expect(() => activateChatDraftWorkspace('/workspace-a')).not.toThrow()

    const unavailableWindow = Object.defineProperty({}, 'sessionStorage', {
      get: () => { throw new Error('storage is unavailable') },
    })
    vi.stubGlobal('window', unavailableWindow)
    expect(readChatDraft('key')).toBe('')
    expect(() => writeChatDraft('key', 'draft')).not.toThrow()
  })
})

describe('chat command palette accessibility', () => {
  const options = [{ id: 'help' }, { id: 'resume' }, { id: 'new' }]

  it('creates stable, unique option ids and points at the active visible option', () => {
    const ids = options.map(({ id }) => paletteOptionID('panel-one', id))
    expect(new Set(ids).size).toBe(options.length)
    expect(paletteOptionID('panel-two', 'help')).not.toBe(ids[0])
    expect(activePaletteDescendant(options, 1, true, 'panel-one')).toBe(ids[1])
  })

  it('does not expose an active descendant for a hidden or empty palette', () => {
    expect(activePaletteDescendant(options, 0, false)).toBeUndefined()
    expect(activePaletteDescendant([], 0, true)).toBeUndefined()
  })
})

describe('chat message sender labels', () => {
  it('localizes user and assistant roles and hides unknown role values', () => {
    expect(messages.es[chatSenderKey('user')]).toBe('Tú')
    expect(messages.en[chatSenderKey('user')]).toBe('You')
    expect(messages.es[chatSenderKey('assistant')]).toBe('Orquestador')
    expect(messages.en[chatSenderKey('assistant')]).toBe('Orchestrator')
    expect(messages.es[chatSenderKey('unexpected-role')]).toBe('Desconocido')
    expect(messages.en[chatSenderKey('unexpected-role')]).toBe('Unknown')
  })
})