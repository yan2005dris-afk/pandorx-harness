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
import { StudioShell, type SectionId } from './StudioShell'

export default function App() {
  const [activeSection, setActiveSection] = useState<SectionId>('overview')
  const [scenario, setScenario] = useState<DemoScenario>('summary')
  const [taskScenario, setTaskScenario] = useState<TaskScenario>('sample')
  const reader = useMemo(() => createMockOverviewReader(scenario), [scenario])
  const taskBoard = useMemo(() => createTaskBoard(createMockTaskRepository(taskScenario)), [taskScenario])

  useEffect(() => {
    if (activeSection !== 'tasks') {
      const titles: Record<SectionId, string> = {
        overview: 'Resumen',
        tasks: 'Tareas',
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
      ) : undefined}
    </StudioShell>
  )
}