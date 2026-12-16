import { request } from './http'
import type {
  ApiKey,
  Asset,
  AuthResponse,
  DashboardData,
  Folder,
  LedgerEntry,
  Model,
  Page,
  Project,
  ProjectDetail,
  PublicConfig,
  RegisterResponse,
  Tag,
  Task,
  User,
  Wallet,
} from '@/types'

// ---------- Public / auth ----------
export const publicApi = {
  config: () => request<PublicConfig>({ url: '/api/public/config', method: 'GET' }),
  models: () => request<{ items: Model[] }>({ url: '/api/public/models', method: 'GET' }),
}

export const authApi = {
  register: (body: { email: string; password: string; name: string }) =>
    request<RegisterResponse>({ url: '/api/auth/register', method: 'POST', data: body }),
  verifyEmail: (body: { email: string; code: string }) =>
    request<{ verified: boolean }>({ url: '/api/auth/verify-email', method: 'POST', data: body }),
  resendVerification: (body: { email: string }) =>
    request<{ sent: boolean; dev_verification_code?: string }>({
      url: '/api/auth/resend-verification',
      method: 'POST',
      data: body,
    }),
  login: (body: { email: string; password: string }) =>
    request<AuthResponse>({ url: '/api/auth/login', method: 'POST', data: body }),
  forgotPassword: (body: { email: string }) =>
    request<{ sent: boolean; dev_code?: string }>({ url: '/api/auth/forgot-password', method: 'POST', data: body }),
  resetPassword: (body: { email: string; code: string; new_password: string }) =>
    request<{ reset: boolean }>({ url: '/api/auth/reset-password', method: 'POST', data: body }),
}

// ---------- Web (JWT) ----------
export const webApi = {
  me: () => request<{ user: User; wallet: Wallet }>({ url: '/api/web/me', method: 'GET' }),
  updateMe: (body: { name: string }) => request<{ user: User }>({ url: '/api/web/me', method: 'PATCH', data: body }),
  dashboard: () => request<DashboardData>({ url: '/api/web/dashboard', method: 'GET' }),
  models: () => request<{ items: Model[] }>({ url: '/api/web/models', method: 'GET' }),

  // Projects
  projects: (params?: { page?: number; page_size?: number; q?: string; status?: string }) =>
    request<Page<Project>>({ url: '/api/web/projects', method: 'GET', params: clean(params) }),
  createProject: (body: { name: string; description?: string }) =>
    request<Project>({ url: '/api/web/projects', method: 'POST', data: body }),
  project: (id: string) => request<ProjectDetail>({ url: `/api/web/projects/${id}`, method: 'GET' }),
  updateProject: (id: string, body: { name?: string; description?: string; status?: string }) =>
    request<Project>({ url: `/api/web/projects/${id}`, method: 'PATCH', data: body }),
  deleteProject: (id: string) => request<{ deleted: boolean }>({ url: `/api/web/projects/${id}`, method: 'DELETE' }),

  // Folders
  folders: (projectId: string) =>
    request<{ items: Folder[] }>({ url: `/api/web/projects/${projectId}/folders`, method: 'GET' }),
  createFolder: (projectId: string, body: { name: string }) =>
    request<Folder>({ url: `/api/web/projects/${projectId}/folders`, method: 'POST', data: body }),
  updateFolder: (id: string, body: { name: string }) =>
    request<Folder>({ url: `/api/web/folders/${id}`, method: 'PATCH', data: body }),
  deleteFolder: (id: string) => request<{ deleted: boolean }>({ url: `/api/web/folders/${id}`, method: 'DELETE' }),

  // Tags
  tags: (projectId: string) =>
    request<{ items: Tag[] }>({ url: `/api/web/projects/${projectId}/tags`, method: 'GET' }),
  createTag: (projectId: string, body: { name: string; color?: string }) =>
    request<Tag>({ url: `/api/web/projects/${projectId}/tags`, method: 'POST', data: body }),
  deleteTag: (id: string) => request<{ deleted: boolean }>({ url: `/api/web/tags/${id}`, method: 'DELETE' }),

  // Assets
  assets: (params?: {
    page?: number
    page_size?: number
    project_id?: string
    folder_id?: string
    kind?: string
    source?: string
    q?: string
  }) => request<Page<Asset>>({ url: '/api/web/assets', method: 'GET', params: clean(params) }),
  uploadAsset: (file: File, opts?: { project_id?: string; folder_id?: string; onProgress?: (pct: number) => void }) => {
    const fd = new FormData()
    fd.append('file', file)
    if (opts?.project_id) fd.append('project_id', opts.project_id)
    if (opts?.folder_id) fd.append('folder_id', opts.folder_id)
    return request<Asset>({
      url: '/api/web/assets',
      method: 'POST',
      data: fd,
      timeout: 120000,
      onUploadProgress: (ev) => {
        if (opts?.onProgress && ev.total) opts.onProgress(Math.round((ev.loaded / ev.total) * 100))
      },
    })
  },
  asset: (id: string) => request<Asset>({ url: `/api/web/assets/${id}`, method: 'GET' }),
  updateAsset: (id: string, body: { filename?: string; folder_id?: string | null; tag_ids?: string[] }) =>
    request<Asset>({ url: `/api/web/assets/${id}`, method: 'PATCH', data: body }),
  deleteAsset: (id: string) => request<{ deleted: boolean }>({ url: `/api/web/assets/${id}`, method: 'DELETE' }),

  // Tasks
  tasks: (params?: {
    page?: number
    page_size?: number
    project_id?: string
    status?: string
    modality?: string
  }) => request<Page<Task>>({ url: '/api/web/tasks', method: 'GET', params: clean(params) }),
  createTask: (body: {
    project_id?: string | null
    model_version_id: string
    prompt: string
    params?: Record<string, unknown>
    input_asset_ids?: string[]
    idempotency_key?: string
  }) => request<Task>({ url: '/api/web/tasks', method: 'POST', data: body }),
  task: (id: string) => request<Task>({ url: `/api/web/tasks/${id}`, method: 'GET' }),
  cancelTask: (id: string) => request<Task>({ url: `/api/web/tasks/${id}/cancel`, method: 'POST' }),

  // Wallet
  wallet: () => request<Wallet>({ url: '/api/web/wallet', method: 'GET' }),
  ledger: (params?: { page?: number; page_size?: number }) =>
    request<Page<LedgerEntry>>({ url: '/api/web/wallet/ledger', method: 'GET', params: clean(params) }),

  // API keys
  apiKeys: () => request<{ items: ApiKey[] }>({ url: '/api/web/api-keys', method: 'GET' }),
  createApiKey: (body: { name: string; allowed_model_ids?: string[] | null; spend_limit_micros?: number | null }) =>
    request<{ api_key: ApiKey; secret: string }>({ url: '/api/web/api-keys', method: 'POST', data: body }),
  updateApiKey: (
    id: string,
    body: { name?: string; allowed_model_ids?: string[] | null; spend_limit_micros?: number | null },
  ) => request<{ api_key: ApiKey }>({ url: `/api/web/api-keys/${id}`, method: 'PATCH', data: body }),
  revokeApiKey: (id: string) => request<{ api_key: ApiKey }>({ url: `/api/web/api-keys/${id}`, method: 'DELETE' }),
}

function clean<T extends Record<string, unknown>>(obj?: T): Record<string, unknown> | undefined {
  if (!obj) return undefined
  const out: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(obj)) {
    if (v !== undefined && v !== null && v !== '') out[k] = v
  }
  return out
}
