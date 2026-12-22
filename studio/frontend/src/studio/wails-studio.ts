import { createWailsReviewDecider, type ReviewDecisionRequest, type ReviewOutcome } from '../review/review-decision'
import type { ChatSendRequest, ChatSendResult, CatalogView, ConversationListView, ConversationView, ProviderServiceBinding, RunAuthorizationRequest, RunView, ShellResult, StudioBinding, TaskListView, TaskMutationRequest, TaskView, WorkspacePaths, WorkspaceServiceBinding } from './binding'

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

// WorkspaceActions opens the native folder picker, resolves its paths and
// reads the task board of the opened project.
export type WorkspaceActions = {
  open(): Promise<WorkspacePaths>
  close(): Promise<void>
  tasks(status: string): Promise<TaskListView>
  task(slug: string): Promise<TaskView>
  createTask(request: TaskMutationRequest): Promise<TaskView>
  moveTask(request: TaskMutationRequest): Promise<TaskView>
  conversation(id: string): Promise<ConversationView>
  conversations(): Promise<ConversationListView>
  chatSend(request: ChatSendRequest): Promise<ChatSendResult>
  chatCancel(): Promise<void>
  runShell(command: string): Promise<ShellResult>
}

// ProviderActions reads the provider catalog and the effective model of each
// role, and assigns the model of a role; it needs no opened project.
export type ProviderActions = {
  providers(): Promise<CatalogView>
  assignRole(role: string, model: string): Promise<CatalogView>
}

export function createWailsWorkspaceActions(binding: WorkspaceServiceBinding): WorkspaceActions {
  return {
    open: () => binding.Open(),
    close: () => binding.Close(),
    tasks: (status) => binding.Tasks(status),
    task: (slug) => binding.Task(slug),
    createTask: (request) => binding.CreateTask(request),
    moveTask: (request) => binding.MoveTask(request),
    conversations: () => binding.Conversations(),
    conversation: (id) => binding.Conversation(id),
    chatSend: (request) => binding.ChatSend(request),
    chatCancel: () => binding.ChatCancel(),
    runShell: (command) => binding.RunShell(command),
  }
}

export function createWailsProviderActions(binding: ProviderServiceBinding): ProviderActions {
  return {
    providers: () => binding.Providers(),
    assignRole: (role, model) => binding.AssignRole(role, model),
  }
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
