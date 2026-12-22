// Pure helpers of the chat stream. They never touch the DOM or the IPC, so the
// accumulation of deltas and the merge with the stored conversation are tested
// without a Wails runtime.

// ChatMessageView is the minimal shape of one rendered message: the stored
// turns and the live answer share it.
export type ChatMessageView = { id: string; role: string; content: string }

// MergedMessage is one stored turn, or the live answer while it streams.
export type MergedMessage = ChatMessageView & { live?: boolean }

// appendDelta accumulates one streamed fragment over the previous text.
export function appendDelta(stream: string, delta: string): string {
  return stream + delta
}

// mergeMessages appends the live stream as one assistant bubble when it has
// text, keeping the stored turns in order and never mutating them.
export function mergeMessages(messages: readonly ChatMessageView[], stream: string): MergedMessage[] {
  const merged: MergedMessage[] = messages.map((message) => ({ ...message }))
  if (stream !== '') {
    merged.push({ id: 'live-stream', role: 'assistant', content: stream, live: true })
  }
  return merged
}
