import { useEffect, useMemo, useState } from 'react'
import '../App.css'
import './StudioShell.css'
import { OverviewPanel } from '../overview/OverviewPanel'
import { createMockOverviewReader } from '../overview/mock/overview-reader-mock'
import type { DemoScenario } from '../overview/overview-reader'
import { createMockTaskRepository } from '../tasks/adapters/mock/mock-task-repository'
import { createTaskBoard } from '../tasks/application/task-board'
import type { TaskScenario } from '../tasks/ports/task-repository'
import { TaskBoard } from '../tasks/ui/TaskBoard'
import { createMockEventConsole } from '../events/adapters/mock/mock-event-console'
import { createWailsEventConsole } from '../events/adapters/wails/wails-event-console'
import { createEventConsole } from '../events/application/event-console'
import type { EventConsoleScenario } from '../events/ports/event-console-reader'
import { EventConsole } from '../events/ui/EventConsole'
import { StudioSelectionPanel, type StudioSelection } from '../studio/StudioSelectionPanel'
import { wailsStudioBinding } from '../studio/binding'
import { createWailsStudioActions } from '../studio/wails-studio'
import { StudioShell, type SectionId } from './StudioShell'

const emptySelection: StudioSelection = {
  jobID: '', taskSlug: '', runID: '', conversationID: '', socketPath: '', workspace: '', dbPath: '',
}

export default function App() {
  const [activeSection, setActiveSection] = useState<SectionId>('overview')
  const [scenario, setScenario] = useState<DemoScenario>('summary')
  const [taskScenario, setTaskScenario] = useState<TaskScenario>('sample')
  const [eventScenario, setEventScenario] = useState<EventConsoleScenario>('sample')
  const [selection, setSelection] = useState<StudioSelection>(emptySelection)
  const binding = useMemo(() => wailsStudioBinding(), [])
  const studioActions = useMemo(() => (binding ? createWailsStudioActions(binding) : null), [binding])
  const reader = useMemo(() => createMockOverviewReader(scenario), [scenario])
  const taskBoard = useMemo(() => createTaskBoard(createMockTaskRepository(taskScenario)), [taskScenario])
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
        providers: 'Proveedores',
        capabilities: 'Capacidades',
        settings: 'Ajustes',
      }
      document.title = `${titles[activeSection]} · Studio`
    }
  }, [activeSection])

  return (
    <StudioShell activeSection={activeSection} onNavigate={setActiveSection}>
      {activeSection === 'overview' ? (
        <>
          <OverviewPanel reader={reader} scenario={scenario} onScenarioChange={setScenario} />
          <StudioSelectionPanel
            actions={studioActions}
            selection={selection}
            onSelection={(patch) => setSelection((current) => ({ ...current, ...patch }))}
          />
        </>
      ) : activeSection === 'tasks' ? (
        <TaskBoard board={taskBoard} scenario={taskScenario} onScenarioChange={setTaskScenario} />
      ) : activeSection === 'events' ? (
        <EventConsole actions={eventConsole} scenario={eventScenario} onScenarioChange={setEventScenario} />
      ) : undefined}
    </StudioShell>
  )
}
