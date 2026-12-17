// Admin API client — every function maps 1:1 to docs/04-接口设计说明书.md section 7.
import { cleanParams, del, get, patch, post, put } from './http'
import type {
  AdminTaskDetail,
  AuditLog,
  Binding,
  Channel,
  CreditAdjustResult,
  DashboardData,
  LedgerEntry,
  LedgerType,
  LoginResult,
  ModelItem,
  ModelVersion,
  Paged,
  SettingItem,
  Supplier,
  Task,
  TaskStatus,
  User,
  UserDetail,
  UserListRow,
  UserRole,
  UserStatus,
  Wallet,
} from '@/types'

// ---------------------------------------------------------------------------
// Auth
// ---------------------------------------------------------------------------

export function login(email: string, password: string): Promise<LoginResult> {
  return post<LoginResult>('/api/admin/auth/login', { email, password })
}

export function getMe(): Promise<User> {
  return get<User>('/api/admin/me')
}

// ---------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------

export function getDashboard(): Promise<DashboardData> {
  return get<DashboardData>('/api/admin/dashboard')
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

export interface UserQuery {
  page?: number
  page_size?: number
  q?: string
  status?: UserStatus | ''
  role?: UserRole | ''
}

export function listUsers(query: UserQuery = {}): Promise<Paged<UserListRow>> {
  return get<Paged<UserListRow>>('/api/admin/users', cleanParams({ ...query }))
}

export function getUser(id: string): Promise<UserDetail> {
  return get<UserDetail>(`/api/admin/users/${encodeURIComponent(id)}`)
}

export function updateUserStatus(id: string, status: UserStatus): Promise<{ user?: User }> {
  return patch<{ user?: User }>(`/api/admin/users/${encodeURIComponent(id)}/status`, { status })
}

export function updateUserRole(id: string, role: UserRole): Promise<{ user?: User }> {
  return patch<{ user?: User }>(`/api/admin/users/${encodeURIComponent(id)}/role`, { role })
}

export interface CreditsPayload {
  amount_micros: number
  kind: 'grant' | 'adjust'
  note: string
  idempotency_key: string
}

export function adjustUserCredits(id: string, payload: CreditsPayload): Promise<CreditAdjustResult> {
  return post<CreditAdjustResult>(`/api/admin/users/${encodeURIComponent(id)}/credits`, payload)
}

// ---------------------------------------------------------------------------
// Suppliers
// ---------------------------------------------------------------------------

export interface SupplierPayload {
  name: string
  code: string
  protocol: string
  base_url: string
  api_key?: string
  extra_config?: Record<string, unknown>
  status?: string
}

export function listSuppliers(): Promise<{ items: Supplier[] }> {
  return get<{ items: Supplier[] }>('/api/admin/suppliers')
}

export function createSupplier(payload: SupplierPayload): Promise<Supplier> {
  return post<Supplier>('/api/admin/suppliers', payload)
}

export function updateSupplier(id: string, payload: Partial<SupplierPayload>): Promise<Supplier> {
  return patch<Supplier>(`/api/admin/suppliers/${encodeURIComponent(id)}`, payload)
}

export function deleteSupplier(id: string): Promise<{ deleted: boolean }> {
  return del<{ deleted: boolean }>(`/api/admin/suppliers/${encodeURIComponent(id)}`)
}

// ---------------------------------------------------------------------------
// Channels
// ---------------------------------------------------------------------------

export interface ChannelPayload {
  supplier_id?: string
  name?: string
  priority?: number
  timeout_seconds?: number
  max_concurrency?: number
  enabled?: boolean
}

export function listChannels(supplierId?: string): Promise<{ items: Channel[] }> {
  return get<{ items: Channel[] }>('/api/admin/channels', cleanParams({ supplier_id: supplierId }))
}

export function createChannel(payload: ChannelPayload): Promise<Channel> {
  return post<Channel>('/api/admin/channels', payload)
}

export function updateChannel(id: string, payload: ChannelPayload): Promise<Channel> {
  return patch<Channel>(`/api/admin/channels/${encodeURIComponent(id)}`, payload)
}

export function deleteChannel(id: string): Promise<{ deleted: boolean }> {
  return del<{ deleted: boolean }>(`/api/admin/channels/${encodeURIComponent(id)}`)
}

// ---------------------------------------------------------------------------
// Models, versions, price rules, bindings
// ---------------------------------------------------------------------------

export interface ModelPayload {
  slug?: string
  name?: string
  vendor?: string
  modality?: string
  description?: string
  display_order?: number
  status?: string
}

export interface VersionPayload {
  version?: string
  label?: string
  capabilities?: Record<string, unknown>
  param_schema?: unknown[]
  base_price_micros?: number
  status?: string
}

export interface PriceRuleInput {
  param_key: string
  param_value: string
  price_micros: number
}

export interface BindingPayload {
  weight?: number
  channel_id?: string
  upstream_model_id?: string
  priority?: number
  enabled?: boolean
}

export function listModels(): Promise<{ items: ModelItem[] }> {
  return get<{ items: ModelItem[] }>('/api/admin/models')
}

export function createModel(payload: ModelPayload): Promise<ModelItem> {
  return post<ModelItem>('/api/admin/models', payload)
}

export function updateModel(id: string, payload: ModelPayload): Promise<ModelItem> {
  return patch<ModelItem>(`/api/admin/models/${encodeURIComponent(id)}`, payload)
}

export function createVersion(modelId: string, payload: VersionPayload): Promise<ModelVersion> {
  return post<ModelVersion>(`/api/admin/models/${encodeURIComponent(modelId)}/versions`, payload)
}

export function updateVersion(versionId: string, payload: VersionPayload): Promise<ModelVersion> {
  return patch<ModelVersion>(`/api/admin/versions/${encodeURIComponent(versionId)}`, payload)
}

export function putPriceRules(versionId: string, rules: PriceRuleInput[]): Promise<ModelVersion> {
  return put<ModelVersion>(`/api/admin/versions/${encodeURIComponent(versionId)}/price-rules`, { rules })
}

export function createBinding(versionId: string, payload: BindingPayload): Promise<Binding> {
  return post<Binding>(`/api/admin/versions/${encodeURIComponent(versionId)}/bindings`, payload)
}

export function updateBinding(bindingId: string, payload: BindingPayload): Promise<Binding> {
  return patch<Binding>(`/api/admin/bindings/${encodeURIComponent(bindingId)}`, payload)
}

export function deleteBinding(bindingId: string): Promise<{ deleted: boolean }> {
  return del<{ deleted: boolean }>(`/api/admin/bindings/${encodeURIComponent(bindingId)}`)
}

// ---------------------------------------------------------------------------
// Tasks
// ---------------------------------------------------------------------------

export interface TaskQuery {
  page?: number
  page_size?: number
  status?: TaskStatus | ''
  modality?: string
  q?: string
}

export function listTasks(query: TaskQuery = {}): Promise<Paged<Task>> {
  return get<Paged<Task>>('/api/admin/tasks', cleanParams({ ...query }))
}

export function getTask(id: string): Promise<AdminTaskDetail> {
  return get<AdminTaskDetail>(`/api/admin/tasks/${encodeURIComponent(id)}`)
}

export function resolveTask(id: string, action: 'refund' | 'write_off', note?: string): Promise<Task> {
  const payload: { action: string; note?: string } = { action }
  if (note && note.trim()) payload.note = note.trim()
  return post<Task>(`/api/admin/tasks/${encodeURIComponent(id)}/resolve`, payload)
}

// ---------------------------------------------------------------------------
// Ledger
// ---------------------------------------------------------------------------

export interface LedgerQuery {
  page?: number
  page_size?: number
  user_id?: string
  type?: LedgerType | ''
}

export function listLedger(query: LedgerQuery = {}): Promise<Paged<LedgerEntry>> {
  return get<Paged<LedgerEntry>>('/api/admin/ledger', cleanParams({ ...query }))
}

// ---------------------------------------------------------------------------
// Audit logs
// ---------------------------------------------------------------------------

export interface AuditQuery {
  page?: number
  page_size?: number
  action?: string
}

export function listAuditLogs(query: AuditQuery = {}): Promise<Paged<AuditLog>> {
  return get<Paged<AuditLog>>('/api/admin/audit-logs', cleanParams({ ...query }))
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

export function getSettings(): Promise<{ items: SettingItem[] }> {
  return get<{ items: SettingItem[] }>('/api/admin/settings')
}

export function patchSettings(values: Record<string, unknown>): Promise<{ items: SettingItem[] }> {
  return patch<{ items: SettingItem[] }>('/api/admin/settings', values)
}

// Re-exported for callers that only import from this module.
export type { Wallet, CreditAdjustResult }
