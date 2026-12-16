export interface User {
  id: string
  email: string
  name: string
  role: string
  status: string
  email_verified_at: string | null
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
  type: LedgerType | string
  available_delta_micros: number
  frozen_delta_micros: number
  balance_after_available: number
  balance_after_frozen: number
  reference_type: string | null
  reference_id: string | null
  note: string | null
  created_at: string
}

export type AssetKind = 'image' | 'video' | 'other'

export interface Asset {
  id: string
  project_id: string | null
  folder_id: string | null
  kind: AssetKind | string
  filename: string
  content_type: string
  size_bytes: number
  source: 'upload' | 'generated' | string
  content_url: string
  created_at: string
  tag_ids: string[] | null
}

export interface ParamField {
  key: string
  label: string
  type: 'select' | 'number' | 'boolean' | 'text' | string
  required?: boolean
  default?: string | number | boolean
  options?: string[]
  min?: number
  max?: number
}

export interface PriceRule {
  param_key: string
  param_value: string
  price_micros: number
}

export interface ModelVersion {
  id: string
  version: string
  label: string
  capabilities: Record<string, unknown>
  param_schema: ParamField[] | null
  base_price_micros: number
  price_rules: PriceRule[] | null
  available: boolean
}

export interface Model {
  id: string
  slug: string
  name: string
  vendor: string
  modality: 'image' | 'video' | string
  description: string
  display_order: number
  versions: ModelVersion[]
}

export type TaskStatus =
  | 'pending'
  | 'queued'
  | 'running'
  | 'storing'
  | 'succeeded'
  | 'failed'
  | 'canceled'
  | 'verifying'

export const IN_FLIGHT_STATUSES: TaskStatus[] = ['pending', 'queued', 'running', 'storing', 'verifying']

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
  modality: string
  source: string
  project_id: string | null
  model_id: string
  model_version_id: string
  model_slug: string
  model_version: string
  model_name: string
  model_version_label: string
  prompt: string
  params: Record<string, unknown> | null
  input_asset_ids: string[] | null
  price_micros: number
  settled_micros: number
  currency: string
  error_code: string | null
  error_message: string | null
  outputs: TaskOutput[] | null
  created_at: string
  started_at: string | null
  finished_at: string | null
}

export interface ApiKey {
  id: string
  name: string
  prefix: string
  status: string
  allowed_model_ids: string[] | null
  spend_limit_micros: number | null
  last_used_at: string | null
  created_at: string
  revoked_at: string | null
}

export interface Folder {
  id: string
  project_id: string
  name: string
  created_at: string
}

export interface Tag {
  id: string
  project_id: string
  name: string
  color: string
  created_at: string
}

export interface Project {
  id: string
  name: string
  description: string
  is_default: boolean
  status: string
  created_at: string
  updated_at: string
  assets_count: number
  tasks_count: number
}

export interface ProjectDetail extends Project {
  folders: Folder[]
  tags: Tag[]
}

export interface Page<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface PublicConfig {
  platform_name: string
  announcement: string
  registration_enabled: boolean
}

export interface DashboardData {
  projects_count: number
  tasks_count: number
  tasks_in_flight: number
  successful_tasks: number
  wallet: Wallet
}

export interface AuthResponse {
  token: string
  user: User
}

export interface RegisterResponse {
  user: User
  verification_required: boolean
  dev_verification_code?: string
}

export interface ApiErrorShape {
  code: string
  message: string
  status: number
  details?: unknown
}

export interface StudioPrefill {
  model_version_id?: string
  project_id?: string | null
  prompt?: string
  params?: Record<string, unknown>
}
