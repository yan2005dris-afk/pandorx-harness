import { createWailsReviewDecider, type ReviewDecisionRequest, type ReviewOutcome } from '../review/review-decision'
import type { ConversationView, RunAuthorizationRequest, RunView, StudioBinding, TaskListView, TaskView, WorkspacePaths, WorkspaceServiceBinding } from './binding'

// StudioActions is the real surface App composes: the A46 reads and the
// governed mutations, all over the broker. It never opens the database.
export type StudioActions = {
  connect(selection: { jobID: string; socketPath: string; workspace: string; dbPath: string }): Promise<void>
  stop(): Promise<void>
  readTasks(status: string): Promise<TaskListView>
  readTask(slug: string): Promise<TaskView>
  readRun(id: string): Promise<RunView>
  readConversation(id: string): Promise<ConversationView>
  authorizeRun(request: RunAuthorizationRequest): Promise<RunView>
  review(request: ReviewDecisionRequest): Promise<ReviewOutcome>
}

// WorkspaceActions opens the native folder picker and resolves its paths.
export type WorkspaceActions = { open(): Promise<WorkspacePaths> }

export function createWailsWorkspaceActions(binding: WorkspaceServiceBinding): WorkspaceActions {
  return { open: () => binding.Open() }
}

export function createWailsStudioActions(binding: StudioBinding): StudioActions {
  const review = createWailsReviewDecider(binding)
  return {
    connect: (selection) => binding.Start(selection.jobID, selection.socketPath, selection.workspace, selection.dbPath),
    stop: () => binding.Stop(),
    readTasks: (status) => binding.Tasks(status),
    readTask: (slug) => binding.Task(slug),
    readRun: (id) => binding.Run(id),
    readConversation: (id) => binding.Conversation(id),
    authorizeRun: (request) => binding.AuthorizeRun(request),
    review: (request) => review.decide(request),
  }
}
