import { createSessionServiceBinding, type SessionServiceBinding } from '../events/adapters/wails/wails-event-console'
import type { ReviewDecisionRequest, ReviewDecisionResult } from '../review/review-decision'
import { callByName, hasWailsRuntime } from './wails-runtime'

// Tipos de los contratos A46 tal como viajan por el binding Wails: son
// proyecciones, nunca structs internos del harness.
export type TaskView = {
  schema: string
  id: string
  slug: string
  title: string
  status: string
  revision: number
  chat_session_id?: string
  lineage_id?: string
  review_verdict?: string
  plan_markdown?: string
  subtasks?: { id: string; seq: number; title: string; role: string; status: string; job_id?: string }[]
}
export type TaskListView = { schema: string; tasks: TaskView[] }
export type RunView = {
  schema: string
  id: string
  state: string
  generation: number
  task: { slug: string; representation: string; revision: number; status: string; plan_hash: string }
  authorization: { basis: string; approval_id?: string; scope?: string; source?: string; reason?: string }
  references: { lineage_id?: string; step_id?: string }
  created_at: string
  updated_at: string
}
export type ConversationView = {
  schema: string
  id: string
  message_count: number
  messages: { id: string; role: string; content: string }[]
}
export type RunAuthorizationRequest = { task_slug: string; task?: string; command_id?: string }

// TaskMutationRequest is one board write: create a task or move it to another
// column. expected_revision is the revision the client read before writing.
export type TaskMutationRequest = { slug: string; title?: string; status?: string; expected_revision?: number }

// ChatSendRequest is one message to a conversation: the broker resolves it
// from the conversation id or from the task scope, and creates the
// conversation of the scope when it does not exist yet.
export type ChatSendRequest = {
  conversation_id?: string
  task_id?: string
  lineage_id?: string
  agent?: string
  message: string
}

// ChatSendResult is the whole answer of one chat turn with its provenance.
export type ChatSendResult = {
  conversation_id: string
  message: string
  provider?: string
  model?: string
  tokens_in?: number
  tokens_out?: number
  cost_usd?: number
  duration_ms?: number
  session_id?: string
}

// StudioBinding es la superficie que Wails genera del SessionService: el
// frontend habla IPC y nunca abre la base del workspace.
export type StudioBinding = SessionServiceBinding & {
  Tasks(status: string): Promise<TaskListView>
  Task(slug: string): Promise<TaskView>
  Run(id: string): Promise<RunView>
  Conversation(id: string): Promise<ConversationView>
  AuthorizeRun(request: RunAuthorizationRequest): Promise<RunView>
  ReviewJob(request: ReviewDecisionRequest): Promise<ReviewDecisionResult>
}

// WorkspacePaths son las rutas resueltas de una carpeta de proyecto.
export type WorkspacePaths = { workspace: string; dbPath: string; socketPath: string; broker: string; initialized: boolean }

// ShellResult es el resultado acotado de un comando local en el workspace:
// salida combinada, código de salida, aviso de truncado y duración.
export type ShellResult = { exitCode: number; output: string; truncated: boolean; durationMs: number }

// ConversationListView es la lista de conversaciones guardadas del proyecto.
export type ConversationSummaryView = {
  schema: string
  id: string
  task_id?: string
  lineage_id?: string
  updated_at: string
  message_count: number
}
export type ConversationListView = { schema: string; conversations: ConversationSummaryView[] }

// WorkspaceServiceBinding abre el selector nativo de carpeta, resuelve sus
// rutas y expone las lecturas del tablero del proyecto abierto por IPC.
export type WorkspaceServiceBinding = {
  Open(): Promise<WorkspacePaths>
  Close(): Promise<void>
  Tasks(status: string): Promise<TaskListView>
  Task(slug: string): Promise<TaskView>
  CreateTask(request: TaskMutationRequest): Promise<TaskView>
  MoveTask(request: TaskMutationRequest): Promise<TaskView>
  Conversation(id: string): Promise<ConversationView>
  Conversations(): Promise<ConversationListView>
  ChatSend(request: ChatSendRequest): Promise<ChatSendResult>
  ChatCancel(): Promise<void>
  RunShell(command: string): Promise<ShellResult>
}

// CatalogView es la proyección de pkg/config: proveedores con sus modelos y el
// mapeo rol → modelo. Nunca transporta claves ni credenciales.
export type ModelView = { id: string; displayName: string; recommendedRoles: string[]; inputPerMTok: number; outputPerMTok: number; available: boolean }
export type ProviderView = { id: string; label: string; hasAdapter: boolean; models: ModelView[] }
export type RoleView = { id: string; label: string; model: string; provider: string; available: boolean }
export type CatalogView = { providers: ProviderView[]; roles: RoleView[] }

// ProviderServiceBinding lee el catálogo de proveedores, el modelo efectivo de
// cada rol y permite asignar el modelo de un rol. Es independiente de que haya
// un proyecto abierto.
export type ProviderServiceBinding = {
  Providers(): Promise<CatalogView>
  AssignRole(role: string, model: string): Promise<CatalogView>
}

// wailsStudioBinding devuelve el servicio Wails si la app corre dentro de Wails.
export function wailsStudioBinding(): StudioBinding | undefined {
  const session = createSessionServiceBinding()
  if (!session) return undefined
  return {
    ...session,
    Tasks: (status) => callByName<TaskListView>('main.SessionService.Tasks', status),
    Task: (slug) => callByName<TaskView>('main.SessionService.Task', slug),
    Run: (id) => callByName<RunView>('main.SessionService.Run', id),
    Conversation: (id) => callByName<ConversationView>('main.SessionService.Conversation', id),
    AuthorizeRun: (request) => callByName<RunView>('main.SessionService.AuthorizeRun', request),
    ReviewJob: (request) => callByName<ReviewDecisionResult>('main.SessionService.ReviewJob', request),
  }
}

// wailsWorkspaceBinding devuelve el servicio de carpetas si corre dentro de Wails.
export function wailsWorkspaceBinding(): WorkspaceServiceBinding | undefined {
  if (!hasWailsRuntime()) return undefined
  return {
    Open: () => callByName<WorkspacePaths>('main.WorkspaceService.Open'),
    Close: () => callByName<void>('main.WorkspaceService.Close'),
    Tasks: (status) => callByName<TaskListView>('main.WorkspaceService.Tasks', status),
    Task: (slug) => callByName<TaskView>('main.WorkspaceService.Task', slug),
    CreateTask: (request) => callByName<TaskView>('main.WorkspaceService.CreateTask', request),
    MoveTask: (request) => callByName<TaskView>('main.WorkspaceService.MoveTask', request),
    Conversation: (id) => callByName<ConversationView>('main.WorkspaceService.Conversation', id),
    Conversations: () => callByName<ConversationListView>('main.WorkspaceService.Conversations'),
    ChatSend: (request) => callByName<ChatSendResult>('main.WorkspaceService.ChatSend', request),
    ChatCancel: () => callByName<void>('main.WorkspaceService.ChatCancel'),
    RunShell: (command) => callByName<ShellResult>('main.WorkspaceService.RunShell', command),
  }
}

// wailsProviderBinding devuelve el servicio de proveedores si corre dentro de Wails.
export function wailsProviderBinding(): ProviderServiceBinding | undefined {
  if (!hasWailsRuntime()) return undefined
  return {
    Providers: () => callByName<CatalogView>('main.ProviderService.Providers'),
    AssignRole: (role, model) => callByName<CatalogView>('main.ProviderService.AssignRole', role, model),
  }
}
