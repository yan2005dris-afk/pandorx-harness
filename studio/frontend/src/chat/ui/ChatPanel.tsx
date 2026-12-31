import { useEffect, useId, useRef, useState } from 'react'
import { Events } from '@wailsio/runtime'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Button, EmptyState, SelectField } from '../../shared/ui/components'
import { IconClose } from '../../shared/ui/icons'
import type { ChatSendRequest, ChatSendResult, ConversationSummaryView, ConversationView, ShellResult, TaskView } from '../../studio/binding'
import { hasWailsRuntime } from '../../studio/wails-runtime'
import type { WorkspaceActions } from '../../studio/wails-studio'
import { appendDelta, mergeMessages } from './chat-stream'
import { chatErrorCode, chatErrorKey } from './chat-errors'
import { chatCommands, commandArgument, commandByID, filterCommands, palettePrefix, type ChatCommandID } from './commands'
import { activePaletteDescendant, paletteOptionID } from './chat-accessibility'
import { activateChatDraftWorkspace, chatDraftStorageKey, readChatDraft, writeChatDraft } from './chat-drafts'
import { chatSenderKey } from './chat-messages'
import './chat.css'

// ChatPanel converses with the opened project over IPC: agent selector, task
// scope, composer and live stream. The broker owns the turn; the panel only
// sends, listens to the streamed fragments and reads back the stored thread.
type ChatPanelProps = {
  workspace: WorkspaceActions | null
  workspaceKey: string
  workspaceOpened: boolean
  onOpenProjects: () => void
}

type Phase = 'idle' | 'loading' | 'ready' | 'error'

type ConversationEntry = { task: TaskView; conversationID: string }

type ChatDeltaEvent = { conversation_id?: string; delta?: string }

// ShellEntry is one local `!` command shown in the thread: it is never
// persisted as a chat message.
type ShellEntry = { id: number; command: string } & ShellResult

// The broker only answers the orchestrator in this version.
const agents = [
  { id: 'orchestrator', labelKey: 'chat.agentOption.orchestrator', available: true },
  { id: 'planner', labelKey: 'chat.agentOption.planner', available: false },
  { id: 'implementer', labelKey: 'chat.agentOption.implementer', available: false },
  { id: 'reviewer', labelKey: 'chat.agentOption.reviewer', available: false },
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

// shortDate keeps the updated timestamp readable in the resume selector.
function shortDate(value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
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

export function ChatPanel({ workspace, workspaceKey, workspaceOpened, onOpenProjects }: ChatPanelProps) {
  const { t } = useI18n()
  const paletteIDPrefix = useId()
  const paletteListID = `${paletteIDPrefix}-chat-palette`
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
  const [draftEntry, setDraftEntry] = useState<{ key: string; value: string }>({ key: '', value: '' })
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
  const [commandLines, setCommandLines] = useState<string[] | null>(null)
  const [paletteIndex, setPaletteIndex] = useState(0)
  const [paletteClosed, setPaletteClosed] = useState(false)
  const [resumeOpen, setResumeOpen] = useState(false)
  const [resumePhase, setResumePhase] = useState<Phase>('idle')
  const [resumeError, setResumeError] = useState('')
  const [resumeList, setResumeList] = useState<ConversationSummaryView[]>([])
  const [lastTurn, setLastTurn] = useState<ChatSendResult | null>(null)
  const composer = useRef<HTMLTextAreaElement>(null)
  const historyTrigger = useRef<HTMLButtonElement>(null)
  const historyClose = useRef<HTMLButtonElement>(null)
  const sendingRef = useRef(false)
  const streamTarget = useRef('')
  const shellSeq = useRef(0)
  const draftKey = chatDraftStorageKey(workspaceKey, selectedID)
  const draft = draftEntry.key === draftKey ? draftEntry.value : readChatDraft(draftKey)

  function setDraft(value: string) {
    setDraftEntry({ key: draftKey, value })
    writeChatDraft(draftKey, value)
  }

  useEffect(() => {
    activateChatDraftWorkspace(workspaceKey)
  }, [workspaceKey])

  useEffect(() => {
    if (resumeOpen) historyClose.current?.focus()
  }, [resumeOpen])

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
    setCommandLines(null)
    setPaletteIndex(0)
    setPaletteClosed(false)
    setResumeOpen(false)
    setResumeList([])
    setResumePhase('idle')
    setResumeError('')
    setLastTurn(null)
  }, [workspace, workspaceKey, workspaceOpened])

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
      setLastTurn(result)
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

  // resetLocalView drops everything the panel shows but the broker stored.
  function resetLocalView() {
    setStream('')
    setTurnError('')
    setCancelled(false)
    setShellBlocks([])
    setShellContext(null)
    setPendingCommand(null)
    setShellError('')
    setCommandLines(null)
  }

  // startNewConversation detaches the panel so the next send creates one.
  function startNewConversation() {
    setSelectedID('')
    setConversation(null)
    setConversationPhase('idle')
    setConversationError('')
    setLastTurn(null)
    setResumeOpen(false)
    resetLocalView()
  }

  // openResume lists the stored sessions: it never creates or writes one.
  async function openResume() {
    if (!workspace) return
    setResumeOpen(true)
    setResumePhase('loading')
    setResumeError('')
    try {
      const list = await workspace.conversations()
      setResumeList(list.conversations)
      setResumePhase('ready')
    } catch (error) {
      setResumeList([])
      setResumeError(errorMessage(error))
      setResumePhase('error')
    }
  }

  function closeResume() {
    setResumeOpen(false)
    historyTrigger.current?.focus()
  }

  // resumeConversation enters a stored thread: it only reads its messages.
  function resumeConversation(summary: ConversationSummaryView) {
    setSelectedID(summary.id)
    setConversationReload((count) => count + 1)
    setTaskSlug(tasks.find((task) => task.id === summary.task_id)?.slug ?? '')
    setStream('')
    setTurnError('')
    closeResume()
  }

  // commandAvailable is the table entry plus the live state: /cancel only
  // makes sense while a turn is running.
  function commandAvailable(id: ChatCommandID): boolean {
    return Boolean(commandByID(id)?.enabled) && (id !== 'cancel' || sending)
  }

  // runCommand executes one slash command locally; only /resume reads the
  // broker and /cancel cancels the running turn.
  function runCommand(id: ChatCommandID, argument: string) {
    switch (id) {
      case 'help':
        setCommandLines(chatCommands.map((command) => `/${command.id} · ${t(command.descriptionKey)}`))
        setDraft('')
        return
      case 'resume':
        setDraft('')
        void openResume()
        return
      case 'new':
        setDraft('')
        startNewConversation()
        return
      case 'clear':
        setDraft('')
        resetLocalView()
        return
      case 'cancel':
        setDraft('')
        void cancel()
        return
      case 'agent': {
        if (argument === '') {
          setCommandLines([
            `${t('chat.agent')}: ${agent}`,
            `${t('chat.commands.available')}: ${agents.map((option) => `${option.id}${option.available ? '' : ` (${t('chat.agentSoon')})`}`).join(', ')}`,
          ])
          // The line stays ready for the optional role argument.
          setDraft('/agent ')
          return
        }
        const next = agents.find((option) => option.id === argument.toLowerCase())
        if (next?.available) setAgent(next.id)
        setCommandLines([next
          ? `${t('chat.agent')}: ${next.id}${next.available ? '' : ` · ${t('chat.agentSoon')}`}`
          : `${t('chat.commands.agentUnknown')} ${argument}`])
        setDraft('')
        return
      }
      case 'model':
        setCommandLines([lastTurn ? `${lastTurn.provider ?? '—'} / ${lastTurn.model ?? '—'}` : t('chat.commands.noTurn')])
        setDraft('')
        return
    }
  }

  // A draft starting with "!" is a local command: it is confirmed and run in
  // the workspace instead of being sent to the agent.
  function submitDraft() {
    if (sending || runningShell) return
    const parsed = commandArgument(draft)
    const slashCommand = parsed ? commandByID(parsed.id) : undefined
    if (slashCommand && parsed) {
      runCommand(slashCommand.id, parsed.argument)
      return
    }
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
  const prefix = palettePrefix(draft)
  const palette = prefix === null ? [] : filterCommands(prefix)
  const paletteVisible = palette.length > 0 && !paletteClosed
  const paletteCursor = palette.length === 0 ? 0 : paletteIndex % palette.length

  return (
    <section className={!workspace || !workspaceOpened ? 'chat-panel chat-panel--no-workspace' : 'chat-panel'} aria-labelledby="chat-title">
      <h2 id="chat-title" className="visually-hidden">{t('chat.title')}</h2>
      {!workspace || !workspaceOpened ? (
        <div className="chat-welcome">
          <EmptyState
            className="chat-empty-state"
            title={t('chat.noProject')}
            description={t('chat.noProjectDescription')}
            role="status"
            action={<Button type="button" variant="secondary" onClick={onOpenProjects}>{t('chat.openProject')}</Button>}
          />
          <section className="chat-welcome-capabilities" aria-labelledby="chat-welcome-title">
            <h3 id="chat-welcome-title">{t('chat.noProjectCapabilitiesTitle')}</h3>
            <ul>
              <li>{t('chat.noProjectNewConversation')}</li>
              <li>{t('chat.noProjectTaskContext')}</li>
              <li>{t('chat.noProjectResume')}</li>
              <li>{t('chat.noProjectLocalCommand')}</li>
            </ul>
          </section>
        </div>
      ) : (
        <div className={`chat-layout${resumeOpen ? ' chat-layout--history-open' : ''}`}>
          <section className="chat-reader" aria-label={t('chat.title')}>
            <div className="chat-reader-toolbar">
              <Button
                ref={historyTrigger}
                type="button"
                variant="secondary"
                size="sm"
                className="chat-history-trigger"
                aria-expanded={resumeOpen}
                aria-controls="chat-history"
                onClick={() => resumeOpen ? closeResume() : void openResume()}
              >
                {t('chat.history')}
              </Button>
              <SelectField className="chat-scope chat-scope--compact" label={t('chat.task')} id="chat-task" value={taskSlug} disabled={sending || listPhase !== 'ready'} onChange={(event) => chooseTask(event.target.value)}>
                <option value="">{t('chat.taskNone')}</option>
                {tasks.map((task) => (
                  <option key={task.slug} value={task.slug}>{task.title} ({task.slug})</option>
                ))}
              </SelectField>
              <SelectField className="chat-scope chat-scope--compact" label={t('chat.agent')} id="chat-agent" value={agent} disabled={sending} onChange={(event) => setAgent(event.target.value)}>
                {agents.map((option) => (
                  <option key={option.id} value={option.id} disabled={!option.available}>
                    {t(option.labelKey)}{option.available ? '' : ` · ${t('chat.agentSoon')}`}
                  </option>
                ))}
              </SelectField>
              {listPhase === 'loading' && <p className="chat-toolbar-state" role="status">{t('chat.tasksLoading')}</p>}
              {listPhase === 'error' && (
                <div className="chat-toolbar-state chat-toolbar-state--error" role="alert">
                  <span>{t('chat.tasksError')} {listError}</span>
                  <Button type="button" variant="secondary" size="sm" onClick={() => setTasksReload((count) => count + 1)}>{t('chat.retry')}</Button>
                </div>
              )}
            </div>
            <div className="chat-transcript">
              {!selectedID && !stream ? (
                <EmptyState className="chat-empty-state" title={t('chat.selection')} role="status" />
              ) : (
                <>
                  {selectedID && (
                    <header className="chat-reader-heading">
                      <div>
                        <h3>{selectedEntry?.task.title ?? selectedTask?.title ?? t('chat.newConversation')}</h3>
                      </div>
                    </header>
                  )}
                  {selectedID && conversationPhase === 'loading' && !stream && (
                    <p className="chat-state" role="status">{t('chat.messagesLoading')}</p>
                  )}
                  {selectedID && conversationPhase === 'error' && (
                    <EmptyState className="chat-inline-state chat-inline-state--error" title={t('chat.messagesError')} description={conversationError} role="alert" />
                  )}
                  {selectedID && conversationPhase === 'ready' && shownConversation && shownConversation.messages.length === 0 && !stream && (
                    <EmptyState className="chat-inline-state" title={t('chat.messagesEmpty')} role="status" />
                  )}
                  {messages.length > 0 && (
                    <ol className="chat-messages">
                      {messages.map((message) => (
                        <li key={message.id} className={`chat-message chat-message--${message.role}`}>
                          <p className="chat-message-meta">{t('chat.sender')} <strong>{t(chatSenderKey(message.role))}</strong></p>
                          <p className="chat-message-content">{message.content}</p>
                        </li>
                      ))}
                    </ol>
                  )}
                </>
              )}
              {shellBlocks.map((entry) => (
                <article key={entry.id} className="chat-shell-block" aria-label={t('chat.shellLocal')}>
                  <header className="chat-shell-heading">
                    <code>$ {entry.command}</code>
                    <Badge tone={entry.exitCode === 0 ? 'success' : 'error'}>{t('chat.shellExit')}: {entry.exitCode}</Badge>
                  </header>
                  {entry.output !== '' && <pre className="chat-shell-output">{entry.output}</pre>}
                  <footer className="chat-shell-meta">
                    <span>{t('chat.shellDuration')}: {entry.durationMs} ms</span>
                    {entry.truncated && <span className="chat-shell-truncated">{t('chat.shellTruncated')}</span>}
                  </footer>
                </article>
              ))}
              {commandLines && (
                <article className="chat-command-block" aria-label={t('chat.commands.title')}>
                  <ul>
                    {commandLines.map((line, index) => <li key={index}>{line}</li>)}
                  </ul>
                </article>
              )}
              <p className="chat-announcement" aria-live="polite" aria-atomic="false">
                {sending ? stream : ''}
              </p>
              {sending && !stream && <p className="chat-state" role="status">{t('chat.sending')}</p>}
            </div>
            <form className="chat-composer" onSubmit={(event) => { event.preventDefault(); submitDraft() }}>
              <label className="visually-hidden" htmlFor="chat-message">{t('chat.composerLabel')}</label>
              {pendingCommand !== null && (
                <div className="chat-shell-confirm" role="group" aria-label={t('chat.shellConfirm')}>
                  <p className="chat-shell-confirm-text">
                    {t('chat.shellConfirm')}: <code>{pendingCommand}</code>
                  </p>
                  <div className="chat-shell-confirm-actions">
                    <Button type="button" variant="primary" disabled={runningShell || !workspace} onClick={() => void runPendingCommand()}>
                      {runningShell ? t('chat.shellRunning') : t('chat.shellExecute')}
                    </Button>
                    <Button type="button" variant="secondary" disabled={runningShell} onClick={() => setPendingCommand(null)}>
                      {t('chat.cancel')}
                    </Button>
                  </div>
                </div>
              )}
              <div className="chat-composer-input">
                {paletteVisible && (
                  <ul id={paletteListID} className="chat-palette" role="listbox" aria-label={t('chat.commands.title')}>
                    {palette.map((command, index) => (
                      <li key={command.id} role="none">
                        <Button
                          id={paletteOptionID(paletteIDPrefix, command.id)}
                          role="option"
                          aria-selected={index === paletteCursor}
                          type="button"
                          className={index === paletteCursor ? 'chat-palette-item chat-palette-item--active' : 'chat-palette-item'}
                          variant="ghost"
                          disabled={!commandAvailable(command.id)}
                          onMouseDown={(event) => event.preventDefault()}
                          onClick={() => runCommand(command.id, '')}
                        >
                          <code>/{command.id}</code>
                          <span>{t(command.descriptionKey)}</span>
                        </Button>
                      </li>
                    ))}
                  </ul>
                )}
                <textarea
                  id="chat-message"
                  ref={composer}
                  rows={2}
                  value={draft}
                  placeholder={t('chat.composerPlaceholder')}
                  aria-describedby="chat-message-limit"
                  aria-expanded={paletteVisible}
                  aria-activedescendant={activePaletteDescendant(palette, paletteCursor, paletteVisible, paletteIDPrefix)}
                  aria-controls={paletteVisible ? paletteListID : undefined}
                  onChange={(event) => {
                    setDraft(event.target.value)
                    setPaletteIndex(0)
                    setPaletteClosed(false)
                    // Editing the draft invalidates the confirmed command.
                    if (pendingCommand !== null) setPendingCommand(null)
                  }}
                  onKeyDown={(event) => {
                    // IME composition owns the keys until it commits.
                    if (event.nativeEvent.isComposing) return
                    if (paletteVisible) {
                      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                        event.preventDefault()
                        const step = event.key === 'ArrowDown' ? 1 : -1
                        setPaletteIndex((index) => (index + step + palette.length) % palette.length)
                        return
                      }
                      if (event.key === 'Escape') {
                        event.preventDefault()
                        setPaletteClosed(true)
                        return
                      }
                      // Shift+Enter keeps its newline; Enter runs the highlight.
                      if (event.key === 'Enter' && !event.shiftKey) {
                        event.preventDefault()
                        const command = palette[paletteCursor]
                        if (command && commandAvailable(command.id)) runCommand(command.id, '')
                        return
                      }
                    }
                    if (event.key === 'Escape' && resumeOpen) {
                      event.preventDefault()
                      closeResume()
                      return
                    }
                    if (event.key !== 'Enter' || event.shiftKey || sending) return
                    event.preventDefault()
                    submitDraft()
                  }}
                />
              </div>
              {shellContext && (
                <div className="chat-shell-context">
                  <span>{t('chat.shellContext')} <code>{shellContext.command}</code></span>
                  <Button
                    type="button"
                    className="chat-shell-context-remove"
                    variant="ghost"
                    aria-label={t('chat.shellContextRemove')}
                    onClick={() => setShellContext(null)}
                  >
                    ×
                  </Button>
                </div>
              )}
              <div className="chat-composer-meta">
                <span className="chat-composer-hint">{t('chat.composerHint')}</span>
                <span id="chat-message-limit" className={overLimit ? 'chat-limit chat-limit--error' : 'chat-limit'}>
                  {t('chat.limitLabel')} · {bytes} / {chatMessageLimit}
                </span>
                {overLimit && <span className="chat-limit chat-limit--error" role="alert">{t('chat.limitExceeded')}</span>}
                <div className="chat-composer-actions">
                  {sending ? (
                    <Button type="button" variant="secondary" disabled={cancelling} onClick={() => void cancel()}>
                      {cancelling ? t('chat.cancelling') : t('chat.cancel')}
                    </Button>
                  ) : (
                    <Button type="submit" variant="primary" disabled={!canSend || pendingCommand !== null}>
                      {shellCommand !== null ? t('chat.shellExecute') : t('chat.send')}
                    </Button>
                  )}
                </div>
              </div>
              {shellError && <p className="chat-state chat-state--error" role="alert">{shellError}</p>}
              {cancelled && <p className="chat-state" role="status">{t('chat.cancelled')}</p>}
              {turnError && <p className="chat-state chat-state--error" role="alert">{t('chat.sendError')} {turnError}</p>}
            </form>
          </section>
          <aside
            id="chat-history"
            className="chat-history"
            aria-label={t('chat.conversations')}
            hidden={!resumeOpen}
            onKeyDown={(event) => { if (event.key === 'Escape') closeResume() }}
          >
              <header className="chat-history-heading">
                <h3>{t('chat.conversations')}</h3>
                <Badge tone="neutral">{resumeList.length}</Badge>
                <Button ref={historyClose} type="button" variant="ghost" size="sm" className="chat-history-close" aria-label={t('chat.historyClose')} onClick={closeResume}><IconClose /></Button>
              </header>
              {resumePhase === 'loading' && <p className="chat-state" role="status">{t('chat.loading')}</p>}
              {resumePhase === 'error' && (
                <EmptyState
                  className="chat-inline-state chat-inline-state--error"
                  title={t('chat.error')}
                  description={resumeError}
                  role="alert"
                  action={<Button type="button" variant="secondary" size="sm" onClick={() => void openResume()}>{t('chat.retry')}</Button>}
                />
              )}
              {resumePhase === 'ready' && resumeList.length === 0 && <EmptyState className="chat-inline-state" title={t('chat.empty')} role="status" />}
              {resumePhase === 'ready' && resumeList.length > 0 && (
                <ul className="chat-conversations">
                  {resumeList.map((summary) => {
                    const task = tasks.find((item) => item.id === summary.task_id)
                    return (
                      <li key={summary.id}>
                        <Button type="button" variant="ghost" className="chat-conversation" aria-pressed={selectedID === summary.id} disabled={sending} onClick={() => resumeConversation(summary)}>
                          <strong>{task?.title ?? summary.task_id ?? t('chat.commands.general')}</strong>
                          <span>{shortID(summary.id)} · {shortDate(summary.updated_at)} · {summary.message_count} {t('chat.commands.messages')}</span>
                        </Button>
                      </li>
                    )
                  })}
                </ul>
              )}
          </aside>
        </div>
      )}
    </section>
  )
}
