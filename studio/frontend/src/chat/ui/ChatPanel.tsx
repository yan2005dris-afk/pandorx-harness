import { useEffect, useRef, useState } from 'react'
import { Events } from '@wailsio/runtime'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { ChatSendRequest, ConversationView, TaskView } from '../../studio/binding'
import { hasWailsRuntime } from '../../studio/wails-runtime'
import type { WorkspaceActions } from '../../studio/wails-studio'
import { appendDelta, mergeMessages } from './chat-stream'
import { chatErrorCode, chatErrorKey } from './chat-errors'
import './chat.css'

// ChatPanel converses with the opened project over IPC: agent selector, task
// scope, composer and live stream. The broker owns the turn; the panel only
// sends, listens to the streamed fragments and reads back the stored thread.
type ChatPanelProps = {
  workspace: WorkspaceActions | null
  workspaceOpened: boolean
}

type Phase = 'idle' | 'loading' | 'ready' | 'error'

type ConversationEntry = { task: TaskView; conversationID: string }

type ChatDeltaEvent = { conversation_id?: string; delta?: string }

// The broker only answers the orchestrator in this version.
const agents = [
  { id: 'orchestrator', label: 'Orchestrator', available: true },
  { id: 'planner', label: 'Planner', available: false },
  { id: 'implementer', label: 'Implementer', available: false },
  { id: 'reviewer', label: 'Reviewer', available: false },
] as const

// chatMessageLimit is the broker limit of one message (32 KiB).
const chatMessageLimit = 32 << 10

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

// messageBytes counts the UTF-8 bytes the broker validates, not UTF-16 units.
function messageBytes(text: string): number {
  return new TextEncoder().encode(text).length
}

export function ChatPanel({ workspace, workspaceOpened }: ChatPanelProps) {
  const { t } = useI18n()
  const [tasks, setTasks] = useState<TaskView[]>([])
  const [listPhase, setListPhase] = useState<Phase>('idle')
  const [listError, setListError] = useState('')
  const [tasksReload, setTasksReload] = useState(0)
  const [taskSlug, setTaskSlug] = useState('')
  const [selectedID, setSelectedID] = useState('')
  const [conversation, setConversation] = useState<ConversationView | null>(null)
  const [conversationPhase, setConversationPhase] = useState<Phase>('idle')
  const [conversationError, setConversationError] = useState('')
  const [conversationReload, setConversationReload] = useState(0)
  const [agent, setAgent] = useState('orchestrator')
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const [stream, setStream] = useState('')
  const [turnError, setTurnError] = useState('')
  const [cancelled, setCancelled] = useState(false)
  const composer = useRef<HTMLTextAreaElement>(null)
  const sendingRef = useRef(false)
  const streamTarget = useRef('')

  // The project owns the list and the turn: opening or closing it resets the
  // selection and the live state of the previous project.
  useEffect(() => {
    setTasks([])
    setTaskSlug('')
    setSelectedID('')
    setStream('')
    setTurnError('')
    setCancelled(false)
  }, [workspace, workspaceOpened])

  // The task list is read from the opened project and refreshed after a turn,
  // so a conversation created by the broker appears with its chat session.
  useEffect(() => {
    if (!workspace || !workspaceOpened) {
      setListPhase('idle')
      setListError('')
      return
    }
    let stale = false
    setListPhase('loading')
    setListError('')
    workspace.tasks('')
      .then((list) => {
        if (stale) return
        setTasks(list.tasks)
        setListPhase('ready')
      })
      .catch((error: unknown) => {
        if (stale) return
        setTasks([])
        setListError(errorMessage(error))
        setListPhase('error')
      })
    return () => { stale = true }
  }, [workspace, workspaceOpened, tasksReload])

  // The chosen conversation is read on demand, also when it is not yet in the
  // task list: the broker can read the conversation it just created.
  useEffect(() => {
    if (!workspace || !selectedID) {
      setConversation(null)
      setConversationPhase('idle')
      setConversationError('')
      return
    }
    let stale = false
    setConversationPhase('loading')
    setConversationError('')
    workspace.conversation(selectedID)
      .then((next) => {
        if (stale) return
        setConversation(next)
        setConversationPhase('ready')
      })
      .catch((error: unknown) => {
        if (stale) return
        setConversation(null)
        setConversationError(errorMessage(error))
        setConversationPhase('error')
      })
    return () => { stale = true }
  }, [workspace, selectedID, conversationReload])

  // The live answer arrives as Wails events: subscribe once inside Wails and
  // drop the fragments of another conversation when the event names one.
  useEffect(() => {
    if (!hasWailsRuntime()) return
    const off = Events.On('chat:delta', (event) => {
      if (!sendingRef.current) return
      const payload = event.data as ChatDeltaEvent | null
      if (!payload || typeof payload.delta !== 'string') return
      if (payload.conversation_id && streamTarget.current && payload.conversation_id !== streamTarget.current) return
      setStream((current) => appendDelta(current, payload.delta as string))
    })
    return off
  }, [])

  // The composer is the first thing typed in: focus it when the project opens.
  useEffect(() => {
    if (workspaceOpened) composer.current?.focus()
  }, [workspaceOpened])

  // Choosing a task scopes the next message: an existing session is read, and
  // a task without one sends only its id so the broker creates it.
  function chooseTask(slug: string) {
    setTaskSlug(slug)
    const task = tasks.find((item) => item.slug === slug)
    setSelectedID(task?.chat_session_id ?? '')
  }

  function chooseConversation(entry: ConversationEntry) {
    setTaskSlug(entry.task.slug)
    setSelectedID(entry.conversationID)
  }

  async function send() {
    if (!workspace || sending || draft.trim() === '' || messageBytes(draft) > chatMessageLimit) return
    const task = tasks.find((item) => item.slug === taskSlug)
    const request: ChatSendRequest = {
      conversation_id: selectedID || undefined,
      task_id: task?.id,
      agent,
      message: draft,
    }
    setSending(true)
    setCancelling(false)
    setStream('')
    setTurnError('')
    setCancelled(false)
    sendingRef.current = true
    streamTarget.current = selectedID
    try {
      const result = await workspace.chatSend(request)
      setDraft('')
      // The created conversation is shown even before the task list lists it.
      setSelectedID(result.conversation_id)
      setTasksReload((count) => count + 1)
    } catch (error) {
      const detail = errorMessage(error)
      if (/cancell?ed/i.test(detail)) setCancelled(true)
      else setTurnError(t(chatErrorKey(chatErrorCode(detail))))
    } finally {
      sendingRef.current = false
      setSending(false)
      setCancelling(false)
      setStream('')
      // Success and failure both persist the user turn: read the thread back.
      setConversationReload((count) => count + 1)
    }
  }

  async function cancel() {
    if (!workspace || !sending || cancelling) return
    setCancelling(true)
    try {
      await workspace.chatCancel()
    } catch (error) {
      setTurnError(t(chatErrorKey(chatErrorCode(errorMessage(error)))))
    } finally {
      setCancelling(false)
    }
  }

  const entries = conversationEntries(tasks)
  const selectedTask = tasks.find((task) => task.slug === taskSlug)
  const selectedEntry = entries.find((entry) => entry.conversationID === selectedID)
  const shownConversation = conversation && conversation.id === selectedID ? conversation : null
  const messages = mergeMessages(shownConversation?.messages ?? [], stream)
  const bytes = messageBytes(draft)
  const overLimit = bytes > chatMessageLimit
  const canSend = !sending && draft.trim() !== '' && !overLimit

  return (
    <Surface className="chat-panel" aria-labelledby="chat-title">
      <div className="panel-heading">
        <div>
          <p className="eyebrow">{t('nav.chat')}</p>
          <h2 id="chat-title">{t('chat.title')}</h2>
        </div>
      </div>
      {!workspace || !workspaceOpened ? (
        <p className="chat-state" role="status">{t('chat.noProject')}</p>
      ) : (
        <div className="chat-layout">
          <section className="chat-list" aria-label={t('chat.conversations')}>
            <div className="chat-scope">
              <label htmlFor="chat-task">{t('chat.task')}</label>
              <select id="chat-task" value={taskSlug} disabled={sending} onChange={(event) => chooseTask(event.target.value)}>
                <option value="">{t('chat.taskNone')}</option>
                {tasks.map((task) => (
                  <option key={task.slug} value={task.slug}>{task.title} ({task.slug})</option>
                ))}
              </select>
            </div>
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
                      disabled={sending}
                      onClick={() => chooseConversation(entry)}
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
            <div className="chat-scope">
              <label htmlFor="chat-agent">{t('chat.agent')}</label>
              <select id="chat-agent" value={agent} disabled={sending} onChange={(event) => setAgent(event.target.value)}>
                {agents.map((option) => (
                  <option key={option.id} value={option.id} disabled={!option.available}>
                    {option.label}{option.available ? '' : ` · ${t('chat.agentSoon')}`}
                  </option>
                ))}
              </select>
            </div>
            {!selectedID && !stream ? (
              <p className="chat-state" role="status">{t('chat.selection')}</p>
            ) : (
              <>
                {selectedID && (
                  <header className="chat-reader-heading">
                    <div>
                      <p className="eyebrow">{selectedEntry?.task.slug ?? selectedTask?.slug ?? t('chat.newConversation')}</p>
                      <h3>{selectedEntry?.task.title ?? selectedTask?.title ?? t('chat.newConversation')}</h3>
                      <p className="chat-conversation-id">{selectedID}</p>
                    </div>
                  </header>
                )}
                {selectedID && conversationPhase === 'loading' && !stream && (
                  <p className="chat-state" role="status">{t('chat.messagesLoading')}</p>
                )}
                {selectedID && conversationPhase === 'error' && (
                  <p className="chat-state chat-state--error" role="alert">{t('chat.messagesError')} {conversationError}</p>
                )}
                {selectedID && conversationPhase === 'ready' && shownConversation && shownConversation.messages.length === 0 && !stream && (
                  <p className="chat-state" role="status">{t('chat.messagesEmpty')}</p>
                )}
                {messages.length > 0 && (
                  <ol className="chat-messages">
                    {messages.map((message) => (
                      <li key={message.id} className={`chat-message chat-message--${message.role}`}>
                        <p className="chat-message-meta">{t('chat.sender')} <strong>{message.role}</strong></p>
                        <p className="chat-message-content">{message.content}</p>
                      </li>
                    ))}
                  </ol>
                )}
              </>
            )}
            <p className="chat-announcement" aria-live="polite" aria-atomic="false">
              {sending ? stream : ''}
            </p>
            {sending && !stream && <p className="chat-state" role="status">{t('chat.sending')}</p>}
            <form className="chat-composer" onSubmit={(event) => { event.preventDefault(); void send() }}>
              <label htmlFor="chat-message">{t('chat.composerLabel')}</label>
              <textarea
                id="chat-message"
                ref={composer}
                rows={4}
                value={draft}
                placeholder={t('chat.composerPlaceholder')}
                aria-describedby="chat-message-limit"
                onChange={(event) => setDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key !== 'Enter' || event.shiftKey || sending || event.nativeEvent.isComposing) return
                  event.preventDefault()
                  void send()
                }}
              />
              <div className="chat-composer-meta">
                <span id="chat-message-limit" className={overLimit ? 'chat-limit chat-limit--error' : 'chat-limit'}>
                  {t('chat.limitLabel')} · {bytes} / {chatMessageLimit}
                </span>
                {overLimit && <span className="chat-limit chat-limit--error" role="alert">{t('chat.limitExceeded')}</span>}
                <div className="chat-composer-actions">
                  {sending ? (
                    <button type="button" className="button button--secondary" disabled={cancelling} onClick={() => void cancel()}>
                      {cancelling ? t('chat.cancelling') : t('chat.cancel')}
                    </button>
                  ) : (
                    <button type="submit" className="button button--primary" disabled={!canSend}>{t('chat.send')}</button>
                  )}
                </div>
              </div>
              {cancelled && <p className="chat-state" role="status">{t('chat.cancelled')}</p>}
              {turnError && <p className="chat-state chat-state--error" role="alert">{t('chat.sendError')} {turnError}</p>}
            </form>
          </section>
        </div>
      )}
    </Surface>
  )
}
