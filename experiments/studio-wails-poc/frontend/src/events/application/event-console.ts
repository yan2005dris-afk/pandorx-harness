import type { EventConsoleReader, EventConsoleResult } from '../ports/event-console-reader'

export type EventConsoleActions = {
  read(jobId?: string): Promise<EventConsoleResult>
}

export function createEventConsole(reader: EventConsoleReader): EventConsoleActions {
  return { read: (jobId) => reader.read(jobId) }
}

export type { EventConsoleResult }
