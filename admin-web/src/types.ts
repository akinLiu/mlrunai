// Shared API types for the MLRun AI admin console.
// Mirrors docs/04-接口设计说明书.md (section 2 shared objects, section 7 admin endpoints).

export type UserRole = 'user' | 'admin' | 'super_admin'
export type UserStatus = 'active' | 'disabled'

export interface User {
  id: string
  email: string
  name: string
  role: UserRole
  status: UserStatus
  email_verified_at?: string | null
  created_at: string
}

export interface Wallet {
  available_micros: number
  frozen_micros: number
  currency: string
}

export type LedgerType = 'grant' | 'freeze' | 'settle' | 'refund' | 'adjust'

export interface LedgerEntry {
  id: string
  user_id?: string
  type: LedgerType
  available_delta_micros: number
  frozen_delta_micros: number
  balance_after_available: number
  balance_after_frozen: number
  reference_type?: string | null
  reference_id?: string | null
  note?: string
  created_at: string
  /** Present on admin ledger listings. */
  user_email?: string
}

export interface Asset {
  id: string
  project_id?: string | null
  folder_id?: string | null
  kind: 'image' | 'video' | 'other'
  filename: string
  content_type: string
  size_bytes: number
  source: 'upload' | 'generated'
  content_url: string
  created_at: string
  tag_ids?: string[]
}

export type Modality = 'image' | 'video'

export type TaskStatus =
  | 'pending'
  | 'queued'
  | 'running'
  | 'storing'
  | 'succeeded'
  | 'failed'
  | 'canceled'
  | 'verifying'

export interface TaskOutput {
  asset_id: string
  kind: string
  filename: string
  content_type: string
  url: string
}

export interface Task {
  id: string
  status: TaskStatus | string
  modality: Modality | string
  source?: string
  project_id?: string | null
  model_id?: string
  model_version_id?: string
  model_slug?: string
  model_version?: string
  model_name?: string
  model_version_label?: string
  prompt: string
  params?: Record<string, unknown>
  input_asset_ids?: string[]
  price_micros: number
  settled_micros: number
  currency?: string
  error_code?: string | null
  error_message?: string | null
  outputs?: TaskOutput[]
  created_at: string
  started_at?: string | null
  finished_at?: string | null
  updated_at?: string | null
  // Admin-specific extras
  user_email?: string
  pricing_snapshot?: Record<string, unknown>
  model_snapshot?: Record<string, unknown>
  upstream_model_id?: string | null
  upstream_task_id?: string | null
  attempts?: number
}

export interface TaskEvent {
  status: string
  message: string
  created_at: string
}

export interface AdminTaskDetail extends Task {
  user_email?: string
  events?: TaskEvent[]
  supplier_name?: string | null
  channel_name?: string | null
}

export interface DashboardStatusCount {
  status: string
  count: number
}

export interface DashboardData {
  users_total: number
  active_users: number
  tasks_total: number
  tasks_in_flight: number
  tasks_succeeded: number
  tasks_failed: number
  settled_micros: number
  tasks_by_status?: DashboardStatusCount[]
  recent_tasks?: Task[]
}

export type SupplierProtocol = 'openai_images' | 'google_gemini' | 'happywan' | 'magi2'
export type ActiveStatus = 'active' | 'disabled'

export interface Supplier {
  id: string
  name: string
  code: string
  protocol: SupplierProtocol | string
  base_url: string
  api_key_masked?: string
  has_api_key?: boolean
  extra_config?: Record<string, unknown> | null
  status: ActiveStatus | string
  created_at?: string
  updated_at?: string
  channels_count?: number
}

export interface Channel {
  id: string
  supplier_id: string
  supplier_name: string
  supplier_protocol: SupplierProtocol | string
  name: string
  priority: number
  timeout_seconds: number
  max_concurrency: number
  enabled: boolean
  created_at?: string
  updated_at?: string
  bindings_count?: number
}

export type ParamType = 'select' | 'number' | 'boolean' | 'text'

export interface ParamField {
  key: string
  label: string
  type: ParamType
  required?: boolean
  default?: string | number | boolean
  options?: string[]
  min?: number
  max?: number
}

export interface PriceRule {
  id?: string
  param_key: string
  param_value: string
  price_micros: number
}

export interface Binding {
  weight: number
  channel_priority: number
  id: string
  channel_id: string
  channel_name: string
  supplier_id: string
  supplier_name: string
  supplier_protocol: SupplierProtocol | string
  upstream_model_id: string
  priority: number
  enabled: boolean
  channel_enabled: boolean
  supplier_status: ActiveStatus | string
  created_at?: string
}

export type VersionStatus = 'draft' | 'active' | 'archived'
export type ModelStatus = 'active' | 'archived'

export interface ModelVersion {
  id: string
  model_id?: string
  version: string
  label: string
  capabilities?: Record<string, unknown> | null
  param_schema?: ParamField[] | null
  base_price_micros: number
  status: VersionStatus | string
  price_rules?: PriceRule[]
  bindings?: Binding[]
  created_at?: string
  updated_at?: string
}

export interface ModelItem {
  id: string
  slug: string
  name: string
  vendor: string
  modality: Modality | string
  description?: string
  display_order: number
  status: ModelStatus | string
  versions?: ModelVersion[]
  created_at?: string
  updated_at?: string
}

export interface SettingItem {
  key: string
  value: unknown
  updated_at?: string
}

export interface AuditLog {
  id: number | string
  actor_user_id?: string | null
  actor_email: string
  action: string
  target_type?: string
  target_id?: string
  metadata?: unknown
  created_at: string
}

export interface Paged<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface ApiKey {
  id: string
  name: string
  prefix: string
  status: string
  allowed_model_ids?: string[] | null
  spend_limit_micros?: number | null
  last_used_at?: string | null
  created_at: string
  revoked_at?: string | null
}

export interface UserListRow extends User {
  available_micros: number
  frozen_micros: number
  tasks_count: number
}

export interface UserDetail {
  user: User
  wallet: Wallet
  recent_tasks?: Task[]
  ledger?: LedgerEntry[]
  api_keys?: ApiKey[]
}

export interface CreditAdjustResult {
  wallet: Wallet
  entry?: LedgerEntry
}

export interface LoginResult {
  token: string
  user: User
}
