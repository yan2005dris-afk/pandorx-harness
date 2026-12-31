const chatDraftPrefix = 'pandorx.studio.chat-draft.'
const activeWorkspaceKey = `${chatDraftPrefix}active-workspace`

function sessionStorageOrUndefined(): Storage | undefined {
  try {
    return typeof window === 'undefined' ? undefined : window.sessionStorage
  } catch {
    return undefined
  }
}

export function chatDraftStorageKey(workspace: string, conversation: string): string {
  return `${chatDraftPrefix}${encodeURIComponent(workspace)}:${encodeURIComponent(conversation)}`
}

export function readChatDraft(key: string): string {
  try {
    return sessionStorageOrUndefined()?.getItem(key) ?? ''
  } catch {
    return ''
  }
}

export function writeChatDraft(key: string, draft: string): void {
  try {
    const storage = sessionStorageOrUndefined()
    if (!storage) return
    if (draft === '') storage.removeItem(key)
    else storage.setItem(key, draft)
  } catch {
    // The composer remains usable when session storage is disabled.
  }
}

export function activateChatDraftWorkspace(workspace: string): void {
  if (workspace === '') return
  try {
    const storage = sessionStorageOrUndefined()
    if (!storage) return
    const previousWorkspace = storage.getItem(activeWorkspaceKey)
    if (previousWorkspace && previousWorkspace !== workspace) {
      const previousPrefix = `${chatDraftPrefix}${encodeURIComponent(previousWorkspace)}:`
      for (let index = storage.length - 1; index >= 0; index--) {
        const key = storage.key(index)
        if (key?.startsWith(previousPrefix)) storage.removeItem(key)
      }
    }
    storage.setItem(activeWorkspaceKey, workspace)
  } catch {
    // Workspace changes must not block chat when session storage is disabled.
  }
}