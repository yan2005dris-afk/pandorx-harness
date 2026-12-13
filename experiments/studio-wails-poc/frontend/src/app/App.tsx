import { useMemo, useState } from 'react'
import '../App.css'
import './StudioShell.css'
import { OverviewPanel } from '../overview/OverviewPanel'
import { createMockOverviewReader } from '../overview/mock/overview-reader-mock'
import type { DemoScenario } from '../overview/overview-reader'
import { StudioShell, type SectionId } from './StudioShell'

export default function App() {
  const [activeSection, setActiveSection] = useState<SectionId>('overview')
  const [scenario, setScenario] = useState<DemoScenario>('summary')
  const reader = useMemo(() => createMockOverviewReader(scenario), [scenario])

  return (
    <StudioShell activeSection={activeSection} onNavigate={setActiveSection}>
      {activeSection === 'overview' ? (
        <OverviewPanel reader={reader} scenario={scenario} onScenarioChange={setScenario} />
      ) : undefined}
    </StudioShell>
  )
}