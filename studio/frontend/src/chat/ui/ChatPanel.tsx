import { useEffect, useRef, useState } from 'react'
import { Events } from '@wailsio/runtime'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Surface } from '../../shared/ui/components'
import type { ChatSendRequest, ConversationView, ShellResult, TaskView } from '../../studio/binding'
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

// ShellEntry is one local `!` command shown in the thread: it is never
// persisted as a chat message.
type ShellEntry = { id: number; command: string } & ShellResult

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

// commandFromDraft reads the local command of a "!command" draft; null means
// the draft is a normal message. The prefix is a stable identifier, not text
// to translate.
function commandFromDraft(draft: string): string | null {
  const trimmed = draft.trim()
  if (!trimmed.startsWith('!')) return null
  return trimmed.slice(1).trim()
}

// truncateBytes cuts text to whole code points so it never splits a UTF-8
// sequence.
function truncateBytes(text: string, limit: number): string {
  const encoder = new TextEncoder()
  if (limit <= 0) return ''
  if (encoder.encode(text).length <= limit) return text
  let used = 0
  let kept = ''
  for (const char of text) {
    const size = encoder.encode(char).length
    if (used + size > limit) break
    kept += char
    used += size
  }
  return kept
}

// localCommandBlock wraps one shell result as the context prepended to the
// next message, bounded to the given size.
function localCommandBlock(entry: ShellEntry, limit: number): string {
  const header = `<local-command>\n$ ${entry.command}\n`
  const footer = '\n</local-command>'
  const room = limit - messageBytes(header) - messageBytes(footer)
  return header + truncateBytes(entry.output, room) + footer
}

// messageWithContext prepends the last shell result to a draft, leaving room
// for the draft inside the broker message limit.
function messageWithContext(draft: string, entry: ShellEntry | null): string {
  if (!entry) return draft
  const separator = '\n\n'
  const room = chatMessageLimit - messageBytes(draft) - messageBytes(separator)
  if (room <= 0) return draft
  const message = `${localCommandBlock(entry, room)}${separator}${draft}`
  // A header longer than the remaining room would overflow: send the draft.
  return messageBytes(message) > chatMessageLimit ? draft : message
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
  const [shellBlocks, setShellBlocks] = useState<ShellEntry[]>([])
  const [shellContext, setShellContext] = useState<ShellEntry | null>(null)
  const [pendingCommand, setPendingCommand] = useState<string | null>(null)
  const [runningShell, setRunningShell] = useState(false)
  const [shellError, setShellError] = useState('')
  const composer = useRef<HTMLTextAreaElement>(null)
  const sendingRef = useRef(false)
  const streamTarget = useRef('')
  const shellSeq = useRef(0)

  // The project owns the list and the turn: opening or closing it resets the
  // selection and the live state of the previous project.
  useEffect(() => {
    setTasks([])
    setTaskSlug('')
    setSelectedID('')
    setStream('')
    setTurnError('')
    setCancelled(false)
    setShellBlocks([])
    setShellContext(null)
    setPendingCommand(null)
    setShellError('')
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
      message: messageWithContext(draft, shellContext),
    }
    // The context travels inside this message: the next one starts clean.
    setShellContext(null)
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

  // A draft starting with "!" is a local command: it is confirmed and run in
  // the workspace instead of being sent to the agent.
  function submitDraft() {
    if (sending || runningShell) return
    const command = commandFromDraft(draft)
    if (command === null) {
      void send()
      return
    }
    setShellError('')
    if (command === '') {
      setShellError(t('chat.shellEmpty'))
      return
    }
    if (!workspace || !workspaceOpened) {
      setShellError(t('chat.shellNeedsProject'))
      return
    }
    setPendingCommand(command)
  }

  async function runPendingCommand() {
    if (!workspace || pendingCommand === null || runningShell) return
    setRunningShell(true)
    setShellError('')
    try {
      const result = await workspace.runShell(pendingCommand)
      const entry: ShellEntry = { id: ++shellSeq.current, command: pendingCommand, ...result }
      setShellBlocks((blocks) => [...blocks, entry])
      // The output of the last command is offered as context for the next
      // message until it is sent or removed.
      setShellContext(entry)
      setPendingCommand(null)
      setDraft('')
    } catch (error) {
      setShellError(`${t('chat.shellError')} ${errorMessage(error)}`)
    } finally {
      setRunningShell(false)
    }
  }

  const entries = conversationEntries(tasks)
  const selectedTask = tasks.find((task) => task.slug === taskSlug)
  const selectedEntry = entries.find((entry) => entry.conversationID === selectedID)
  const shownConversation = conversation && conversation.id === selectedID ? conversation : null
  const messages = mergeMessages(shownConversation?.messages ?? [], stream)
  const bytes = messageBytes(draft)
  const overLimit = bytes > chatMessageLimit
  const shellCommand = commandFromDraft(draft)
  const canSend = !sending && !runningShell && draft.trim() !== '' && !overLimit

  return (
    <Surface className="chat-panel" aria-labelledby="chat-title">
      <div className="panel-heading">
        <div>
          <p className="eyebrow">{t('nav.chat')}</p>
          <h2 id="chat-title">{t('chat.title')}</h2>
        </div>
      </div>
      {!workspace || !workspaceOpened ? (
        <>
          <p className="chat-state" role="status">{t('chat.noProject')}</p>
          <p className="chat-state">{t('chat.shellNeedsProject')}</p>
        </>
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
            {shellBlocks.map((entry) => (
              <article key={entry.id} className="chat-shell-block" aria-label={t('chat.shellLocal')}>
                <header className="chat-shell-heading"><code>$ {entry.command}</code></header>
                {entry.output !== '' && <pre className="chat-shell-output">{entry.output}</pre>}
                <footer className="chat-shell-meta">
                  <span>{t('chat.shellExit')}: {entry.exitCode}</span>
                  <span>{t('chat.shellDuration')}: {entry.durationMs} ms</span>
                  {entry.truncated && <span className="chat-shell-truncated">{t('chat.shellTruncated')}</span>}
                </footer>
              </article>
            ))}
            <p className="chat-announcement" aria-live="polite" aria-atomic="false">
              {sending ? stream : ''}
            </p>
            {sending && !stream && <p className="chat-state" role="status">{t('chat.sending')}</p>}
            <form className="chat-composer" onSubmit={(event) => { event.preventDefault(); submitDraft() }}>
              <label htmlFor="chat-message">{t('chat.composerLabel')}</label>
              {pendingCommand !== null && (
                <div className="chat-shell-confirm" role="group" aria-label={t('chat.shellConfirm')}>
                  <p className="chat-shell-confirm-text">
                    {t('chat.shellConfirm')}: <code>{pendingCommand}</code>
                  </p>
                  <div className="chat-shell-confirm-actions">
                    <button type="button" className="button button--primary" disabled={runningShell || !workspace} onClick={() => void runPendingCommand()}>
                      {runningShell ? t('chat.shellRunning') : t('chat.shellExecute')}
                    </button>
                    <button type="button" className="button button--secondary" disabled={runningShell} onClick={() => setPendingCommand(null)}>
                      {t('chat.cancel')}
                    </button>
                  </div>
                </div>
              )}
              <textarea
                id="chat-message"
                ref={composer}
                rows={4}
                value={draft}
                placeholder={t('chat.composerPlaceholder')}
                aria-describedby="chat-message-limit"
                onChange={(event) => {
                  setDraft(event.target.value)
                  // Editing the draft invalidates the confirmed command.
                  if (pendingCommand !== null) setPendingCommand(null)
                }}
                onKeyDown={(event) => {
                  if (event.key !== 'Enter' || event.shiftKey || sending || event.nativeEvent.isComposing) return
                  event.preventDefault()
                  submitDraft()
                }}
              />
              {shellContext && (
                <div className="chat-shell-context">
                  <span>{t('chat.shellContext')} <code>{shellContext.command}</code></span>
                  <button
                    type="button"
                    className="chat-shell-context-remove"
                    aria-label={t('chat.shellContextRemove')}
                    onClick={() => setShellContext(null)}
                  >
                    ×
                  </button>
                </div>
              )}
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
                    <button type="submit" className="button button--primary" disabled={!canSend || pendingCommand !== null}>
                      {shellCommand !== null ? t('chat.shellExecute') : t('chat.send')}
                    </button>
                  )}
                </div>
              </div>
              {shellError && <p className="chat-state chat-state--error" role="alert">{shellError}</p>}
              {cancelled && <p className="chat-state" role="status">{t('chat.cancelled')}</p>}
              {turnError && <p className="chat-state chat-state--error" role="alert">{t('chat.sendError')} {turnError}</p>}
            </form>
          </section>
        </div>
      )}
    </Surface>
  )
}
