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
import { createEventConsole } from '../events/application/event-console'
import type { EventConsoleScenario } from '../events/ports/event-console-reader'
import { EventConsole } from '../events/ui/EventConsole'
import { StudioShell, type SectionId } from './StudioShell'

export default function App() {
  const [activeSection, setActiveSection] = useState<SectionId>('overview')
  const [scenario, setScenario] = useState<DemoScenario>('summary')
  const [taskScenario, setTaskScenario] = useState<TaskScenario>('sample')
  const [eventScenario, setEventScenario] = useState<EventConsoleScenario>('sample')
  const reader = useMemo(() => createMockOverviewReader(scenario), [scenario])
  const taskBoard = useMemo(() => createTaskBoard(createMockTaskRepository(taskScenario)), [taskScenario])
  const eventConsole = useMemo(() => createEventConsole(createMockEventConsole(eventScenario)), [eventScenario])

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
        <OverviewPanel reader={reader} scenario={scenario} onScenarioChange={setScenario} />
      ) : activeSection === 'tasks' ? (
        <TaskBoard board={taskBoard} scenario={taskScenario} onScenarioChange={setTaskScenario} />
      ) : activeSection === 'events' ? (
        <EventConsole actions={eventConsole} scenario={eventScenario} onScenarioChange={setEventScenario} />
      ) : undefined}
    </StudioShell>
  )
}