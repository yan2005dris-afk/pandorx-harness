import type { DemoJob, EventConsoleSnapshot } from '../domain/event-console'

export type EventConsoleScenario = 'sample' | 'loading' | 'empty' | 'error'

export type EventConsoleResult =
  | { kind: 'ready'; jobs: DemoJob[]; snapshot: EventConsoleSnapshot }
  | { kind: 'loading' }
  | { kind: 'empty' }
  | { kind: 'error' }

export interface EventConsoleReader {
  read(jobId?: string): Promise<EventConsoleResult>
}
