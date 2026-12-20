import type { DemoScenario, OverviewReader } from '../overview-reader'

export function createMockOverviewReader(scenario: DemoScenario): OverviewReader {
  return {
    async read() {
      if (scenario === 'summary') {
        return { kind: 'summary', workspace: 'Aurora sandbox', repository: 'example/studio-shell', profiles: '03', capabilities: '04' }
      }
      if (scenario === 'loading') return { kind: 'loading' }
      if (scenario === 'empty') return { kind: 'empty' }
      return { kind: 'error' }
    },
  }
}