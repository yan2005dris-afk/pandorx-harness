import type { EventConsoleAnswerResult, EventConsoleReader, EventConsoleResult } from '../ports/event-console-reader'

export type EventConsoleActions = {
  read(jobId?: string): Promise<EventConsoleResult>
  answer(jobId: string, selections: string[]): Promise<EventConsoleAnswerResult>
}

export function createEventConsole(reader: EventConsoleReader): EventConsoleActions {
  return {
    read: (jobId) => reader.read(jobId),
    answer: (jobId, selections) => reader.answer(jobId, selections),
  }
}

export type { EventConsoleAnswerResult, EventConsoleResult }
