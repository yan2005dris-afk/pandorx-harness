export type DemoScenario = 'summary' | 'loading' | 'empty' | 'error'

export type OverviewResult =
  | { kind: 'summary'; workspace: string; repository: string; profiles: string; capabilities: string }
  | { kind: 'loading' }
  | { kind: 'empty' }
  | { kind: 'error' }

export interface OverviewReader {
  read(): Promise<OverviewResult>
}