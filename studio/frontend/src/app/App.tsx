import { useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { Events } from '@wailsio/runtime'
import '../App.css'
import './StudioShell.css'
import { OverviewPanel } from '../overview/OverviewPanel'
import { createMockOverviewReader } from '../overview/mock/overview-reader-mock'
import type { DemoScenario } from '../overview/overview-reader'
import { createMockTaskRepository } from '../tasks/adapters/mock/mock-task-repository'
import { createWailsTaskRepository } from '../tasks/adapters/wails/wails-task-repository'
import { createTaskBoard } from '../tasks/application/task-board'
import type { TaskScenario } from '../tasks/ports/task-repository'
import { TaskBoard } from '../tasks/ui/TaskBoard'
import { createMockEventConsole } from '../events/adapters/mock/mock-event-console'
import { createWailsEventConsole } from '../events/adapters/wails/wails-event-console'
import { createEventConsole } from '../events/application/event-console'
import type { EventConsoleScenario } from '../events/ports/event-console-reader'
import { EventConsole } from '../events/ui/EventConsole'
import { ChatPanel } from '../chat/ui/ChatPanel'
import { ProvidersPanel } from '../providers/ui/ProvidersPanel'
import { StudioSelectionPanel, type StudioSelection } from '../studio/StudioSelectionPanel'
import { wailsProviderBinding, wailsStudioBinding, wailsWorkspaceBinding, type WorkspacePaths } from '../studio/binding'
import { createWailsProviderActions, createWailsStudioActions, createWailsWorkspaceActions } from '../studio/wails-studio'
import { hasWailsRuntime } from '../studio/wails-runtime'
import { StudioShell, type SectionId } from './StudioShell'
import { applyTheme, loadTheme, saveTheme } from '../theme/application/theme-service'
import type { Theme } from '../theme/domain/theme'
import { SettingsModal } from '../theme/ui/SettingsModal'

const emptySelection: StudioSelection = {
  jobID: '', taskSlug: '', runID: '', conversationID: '', socketPath: '', workspace: '', dbPath: '',
}

export default function App() {
  const [activeSection, setActiveSection] = useState<SectionId>('overview')
  const [scenario, setScenario] = useState<DemoScenario>('summary')
  const [taskScenario, setTaskScenario] = useState<TaskScenario>('sample')
  const [eventScenario, setEventScenario] = useState<EventConsoleScenario>('sample')
  const [selection, setSelection] = useState<StudioSelection>(emptySelection)
  const [openedWorkspace, setOpenedWorkspace] = useState<WorkspacePaths | null>(null)
  const [workspaceNotice, setWorkspaceNotice] = useState<string>()
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [theme, setTheme] = useState<Theme>(() => loadTheme())
  const [prefersDark, setPrefersDark] = useState(() =>
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia('(prefers-color-scheme: dark)').matches
      : false,
  )
  const binding = useMemo(() => wailsStudioBinding(), [])
  const workspaceBinding = useMemo(() => wailsWorkspaceBinding(), [])
  const providerBinding = useMemo(() => wailsProviderBinding(), [])
  const studioActions = useMemo(() => (binding ? createWailsStudioActions(binding) : null), [binding])
  const workspaceActions = useMemo(() => (workspaceBinding ? createWailsWorkspaceActions(workspaceBinding) : null), [workspaceBinding])
  const providerActions = useMemo(() => (providerBinding ? createWailsProviderActions(providerBinding) : null), [providerBinding])
  const reader = useMemo(() => createMockOverviewReader(scenario), [scenario])
  // Con una carpeta abierta el tablero lee y escribe el proyecto real por IPC:
  // puede crear y mover tareas, pero la edición completa no está disponible.
  // Sin carpeta se conserva el tablero de demostración con escenarios.
  const taskBoard = useMemo(
    () => openedWorkspace && workspaceActions
      ? createTaskBoard(createWailsTaskRepository(workspaceActions), { capabilities: { create: true, move: true, edit: false } })
      : createTaskBoard(createMockTaskRepository(taskScenario)),
    [openedWorkspace, workspaceActions, taskScenario],
  )
  // Inside Wails the event console follows the selected Job over IPC; outside
  // it keeps the demo mock. The mocks are the test doubles of the UI.
  const eventConsole = useMemo(() => {
    const options = { jobID: selection.jobID, socketPath: selection.socketPath, workspace: selection.workspace, dbPath: selection.dbPath }
    if (binding && options.jobID && options.socketPath && options.workspace && options.dbPath) {
      return createEventConsole(createWailsEventConsole(binding, options))
    }
    return createEventConsole(createMockEventConsole(eventScenario))
  }, [binding, selection.jobID, selection.socketPath, selection.workspace, selection.dbPath, eventScenario])

  useEffect(() => {
    if (activeSection !== 'tasks') {
      const titles: Record<SectionId, string> = {
        overview: 'Resumen',
        tasks: 'Tareas',
        events: 'Eventos',
        chat: 'Chat',
        providers: 'Proveedores',
        capabilities: 'Capacidades',
      }
      document.title = `${titles[activeSection]} · Studio`
    }
  }, [activeSection])

  // `system` follows prefers-color-scheme; explicit modes keep their listener off.
  useEffect(() => {
    if (theme.mode !== 'system' || typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    const sync = (event: MediaQueryListEvent) => setPrefersDark(event.matches)
    setPrefersDark(media.matches)
    media.addEventListener('change', sync)
    return () => media.removeEventListener('change', sync)
  }, [theme.mode])

  // Layout effect: the Settings modal reads the computed colors right after it opens.
  useLayoutEffect(() => {
    applyTheme(theme, document.documentElement, prefersDark)
  }, [theme, prefersDark])

  useEffect(() => {
    saveTheme(theme)
  }, [theme])

  // El menú nativo File → Abrir carpeta… vive en Go y responde por eventos.
  useEffect(() => {
    if (!hasWailsRuntime()) return
    const offOpened = Events.On('workspace:opened', (event) => {
      const paths = event.data as WorkspacePaths
      if (!paths.initialized) {
        setWorkspaceNotice(`La carpeta ${paths.workspace} no tiene un proyecto Pandorx inicializado.`)
        return
      }
      setSelection((current) => ({ ...current, workspace: paths.workspace, dbPath: paths.dbPath, socketPath: paths.socketPath }))
      setOpenedWorkspace(paths)
      setWorkspaceNotice(`Proyecto abierto: ${paths.workspace}`)
    })
    const offError = Events.On('workspace:error', (event) => setWorkspaceNotice(String(event.data)))
    return () => {
      offOpened()
      offError()
    }
  }, [])

  return (
    <>
      <StudioShell activeSection={activeSection} onNavigate={setActiveSection} onOpenSettings={() => setSettingsOpen(true)} notice={workspaceNotice}>
        {activeSection === 'overview' ? (
          <>
            <OverviewPanel reader={reader} scenario={scenario} onScenarioChange={setScenario} />
            <StudioSelectionPanel
              actions={studioActions}
              workspace={workspaceActions}
              selection={selection}
              onSelection={(patch) => setSelection((current) => ({ ...current, ...patch }))}
              onWorkspaceOpened={setOpenedWorkspace}
              workspaceOpened={openedWorkspace !== null}
              onWorkspaceClosed={() => setOpenedWorkspace(null)}
            />
          </>
        ) : activeSection === 'tasks' ? (
          <TaskBoard board={taskBoard} scenario={taskScenario} onScenarioChange={setTaskScenario} />
        ) : activeSection === 'events' ? (
          <EventConsole actions={eventConsole} scenario={eventScenario} onScenarioChange={setEventScenario} />
        ) : activeSection === 'chat' ? (
          <ChatPanel workspace={workspaceActions} workspaceOpened={openedWorkspace !== null} />
        ) : activeSection === 'providers' ? (
          <ProvidersPanel key={openedWorkspace?.workspace ?? ''} actions={providerActions} />
        ) : undefined}
      </StudioShell>
      {settingsOpen && <SettingsModal theme={theme} onChange={setTheme} onClose={() => setSettingsOpen(false)} />}
    </>
  )
}
