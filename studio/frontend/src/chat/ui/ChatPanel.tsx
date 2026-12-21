import { useEffect, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { ConversationView, TaskView } from '../../studio/binding'
import type { WorkspaceActions } from '../../studio/wails-studio'
import './chat.css'

// ChatPanel reads the conversations of the opened project over IPC. It is a
// read-only view: composing a message needs its own contract, so there is no
// input and nothing is invented when the project or the binding is missing.
type ChatPanelProps = {
  workspace: WorkspaceActions | null
  workspaceOpened: boolean
}

type Phase = 'idle' | 'loading' | 'ready' | 'error'

type ConversationEntry = { task: TaskView; conversationID: string }

// conversationEntries keeps only the tasks that already have a chat session.
function conversationEntries(tasks: TaskView[]): ConversationEntry[] {
  return tasks.flatMap((task) => (task.chat_session_id ? [{ task, conversationID: task.chat_session_id }] : []))
}

// shortID keeps an opaque id readable in the narrow list.
function shortID(id: string): string {
  return id.length > 14 ? `${id.slice(0, 14)}…` : id
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

export function ChatPanel({ workspace, workspaceOpened }: ChatPanelProps) {
  const { t } = useI18n()
  const [entries, setEntries] = useState<ConversationEntry[]>([])
  const [listPhase, setListPhase] = useState<Phase>('idle')
  const [listError, setListError] = useState('')
  const [selectedID, setSelectedID] = useState('')
  const [conversation, setConversation] = useState<ConversationView | null>(null)
  const [conversationPhase, setConversationPhase] = useState<Phase>('idle')
  const [conversationError, setConversationError] = useState('')

  // The list belongs to the opened project: closing it clears the panel and
  // the cleanup drops the answer of a project that is no longer open.
  useEffect(() => {
    setSelectedID('')
    if (!workspace || !workspaceOpened) {
      setEntries([])
      setListPhase('idle')
      setListError('')
      return
    }
    let cancelled = false
    setEntries([])
    setListPhase('loading')
    setListError('')
    workspace.tasks('')
      .then((list) => {
        if (cancelled) return
        setEntries(conversationEntries(list.tasks))
        setListPhase('ready')
      })
      .catch((error: unknown) => {
        if (cancelled) return
        setEntries([])
        setListError(errorMessage(error))
        setListPhase('error')
      })
    return () => { cancelled = true }
  }, [workspace, workspaceOpened])

  // The chosen conversation is read on demand; the cleanup drops the answer of
  // a conversation that is no longer selected.
  useEffect(() => {
    if (!workspace || !selectedID) {
      setConversation(null)
      setConversationPhase('idle')
      setConversationError('')
      return
    }
    let cancelled = false
    setConversation(null)
    setConversationPhase('loading')
    setConversationError('')
    workspace.conversation(selectedID)
      .then((next) => {
        if (cancelled) return
        setConversation(next)
        setConversationPhase('ready')
      })
      .catch((error: unknown) => {
        if (cancelled) return
        setConversation(null)
        setConversationError(errorMessage(error))
        setConversationPhase('error')
      })
    return () => { cancelled = true }
  }, [workspace, selectedID])

  const selected = entries.find((entry) => entry.conversationID === selectedID)

  return (
    <Surface className="chat-panel" aria-labelledby="chat-title">
      <div className="panel-heading">
        <div>
          <p className="eyebrow">{t('nav.chat')}</p>
          <h2 id="chat-title">{t('chat.title')}</h2>
        </div>
        <span className="demo-tag">{t('chat.readOnly')}</span>
      </div>
      {!workspace || !workspaceOpened ? (
        <p className="chat-state" role="status">{t('chat.noProject')}</p>
      ) : (
        <div className="chat-layout">
          <section className="chat-list" aria-label={t('chat.title')}>
            {listPhase === 'loading' && <p className="chat-state" role="status">{t('chat.loading')}</p>}
            {listPhase === 'error' && (
              <p className="chat-state chat-state--error" role="alert">{t('chat.error')} {listError}</p>
            )}
            {listPhase === 'ready' && entries.length === 0 && (
              <p className="chat-state" role="status">{t('chat.empty')}</p>
            )}
            {entries.length > 0 && (
              <ul className="chat-conversations">
                {entries.map((entry) => (
                  <li key={entry.conversationID}>
                    <button
                      type="button"
                      className="chat-conversation"
                      aria-pressed={selectedID === entry.conversationID}
                      onClick={() => setSelectedID(entry.conversationID)}
                    >
                      <strong>{entry.task.title}</strong>
                      <span>{shortID(entry.conversationID)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>
          <section className="chat-reader" aria-label={t('chat.title')}>
            {!selected ? (
              <p className="chat-state" role="status">{t('chat.selection')}</p>
            ) : (
              <>
                <header className="chat-reader-heading">
                  <div>
                    <p className="eyebrow">{selected.task.slug}</p>
                    <h3>{selected.task.title}</h3>
                    <p className="chat-conversation-id">{selected.conversationID}</p>
                  </div>
                  <span className="demo-tag">{t('chat.readOnly')}</span>
                </header>
                {conversationPhase === 'loading' && (
                  <p className="chat-state" role="status">{t('chat.messagesLoading')}</p>
                )}
                {conversationPhase === 'error' && (
                  <p className="chat-state chat-state--error" role="alert">{t('chat.messagesError')} {conversationError}</p>
                )}
                {conversationPhase === 'ready' && conversation && (
                  conversation.messages.length === 0 ? (
                    <p className="chat-state" role="status">{t('chat.messagesEmpty')}</p>
                  ) : (
                    <ol className="chat-messages">
                      {conversation.messages.map((message) => (
                        <li key={message.id} className={`chat-message chat-message--${message.role}`}>
                          <p className="chat-message-meta">
                            {t('chat.sender')} <strong>{message.role}</strong>
                          </p>
                          <p className="chat-message-content">{message.content}</p>
                        </li>
                      ))}
                    </ol>
                  )
                )}
                <p className="chat-compose-note">{t('chat.composeNote')}</p>
              </>
            )}
          </section>
        </div>
      )}
    </Surface>
  )
}
