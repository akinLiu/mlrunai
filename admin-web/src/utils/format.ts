// Display formatting + status → tag type mapping shared across pages.

export type TagType = 'success' | 'warning' | 'danger' | 'info' | 'primary'

export function formatDate(value?: string | null, options: { seconds?: boolean } = {}): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return String(value)
  try {
    return new Intl.DateTimeFormat('en-US', {
      year: 'numeric',
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      ...(options.seconds ? { second: '2-digit' as const } : {}),
      hourCycle: 'h23',
    }).format(d)
  } catch {
    return d.toISOString().replace('T', ' ').slice(0, 19)
  }
}

export function shortId(id?: string | null, length = 8): string {
  if (!id) return '—'
  const s = String(id)
  return s.length <= length ? s : s.slice(0, length)
}

export function titleCase(value?: string | null): string {
  if (!value) return '—'
  return String(value)
    .split(/[_\-\s]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(' ')
}

export function dash(value?: string | number | null): string {
  if (value === null || value === undefined || value === '') return '—'
  return String(value)
}

export function maskMiddle(value: string, head = 6, tail = 4): string {
  if (!value) return ''
  if (value.length <= head + tail) return value
  return `${value.slice(0, head)}…${value.slice(-tail)}`
}

// ---------------------------------------------------------------------------
// Enumerations
// ---------------------------------------------------------------------------

export const TASK_STATUSES = [
  'pending',
  'queued',
  'running',
  'storing',
  'succeeded',
  'failed',
  'canceled',
  'verifying',
] as const

export const USER_ROLES = ['user', 'admin', 'super_admin'] as const
export const USER_STATUSES = ['active', 'disabled'] as const
export const USER_ACTIVITY_FILTERS = ['active', 'disabled'] as const
export const LEDGER_TYPES = ['grant', 'freeze', 'settle', 'refund', 'adjust'] as const
export const MODALITIES = ['image', 'video'] as const
export const PROTOCOLS = ['openai_images', 'google_gemini', 'happywan', 'magi2'] as const
export const ASYNC_PROTOCOLS = ['happywan', 'magi2'] as const
export const VERSION_STATUSES = ['draft', 'active', 'archived'] as const
export const MODEL_STATUSES = ['active', 'archived'] as const
export const SUPPLIER_STATUSES = ['active', 'disabled'] as const

export const PROTOCOL_LABELS: Record<string, string> = {
  openai_images: 'OpenAI Images',
  google_gemini: 'Google Gemini',
  happywan: 'Happywan',
  magi2: 'Magi-2',
}

export const LEDGER_TYPE_HINTS: Record<string, string> = {
  grant: 'Credits granted by an admin',
  freeze: 'Funds held for a task',
  settle: 'Funds settled for a completed task',
  refund: 'Funds returned to available balance',
  adjust: 'Manual balance correction',
}

export const TASK_STATUS_HINTS: Record<string, string> = {
  pending: 'Waiting to be queued',
  queued: 'Waiting for a worker',
  running: 'Executing upstream',
  storing: 'Saving outputs',
  succeeded: 'Completed and settled',
  failed: 'Failed (refunded on rejection)',
  canceled: 'Canceled by user or admin',
  verifying: 'Upstream result unknown — needs resolution',
}

export function taskStatusType(status?: string | null): TagType {
  switch (status) {
    case 'succeeded':
      return 'success'
    case 'failed':
      return 'danger'
    case 'verifying':
      return 'warning'
    case 'running':
    case 'storing':
      return 'primary'
    case 'queued':
    case 'pending':
      return 'info'
    case 'canceled':
      return 'info'
    default:
      return 'info'
  }
}

export function roleType(role?: string | null): TagType {
  switch (role) {
    case 'super_admin':
      return 'danger'
    case 'admin':
      return 'primary'
    case 'user':
      return 'info'
    default:
      return 'info'
  }
}

export function roleLabel(role?: string | null): string {
  switch (role) {
    case 'super_admin':
      return 'Super Admin'
    case 'admin':
      return 'Admin'
    case 'user':
      return 'User'
    default:
      return titleCase(role)
  }
}

export function accountStatusType(status?: string | null): TagType {
  return status === 'active' ? 'success' : status === 'disabled' ? 'danger' : 'info'
}

export function ledgerTypeType(type?: string | null): TagType {
  switch (type) {
    case 'grant':
      return 'success'
    case 'refund':
      return 'success'
    case 'settle':
      return 'primary'
    case 'freeze':
      return 'info'
    case 'adjust':
      return 'warning'
    default:
      return 'info'
  }
}

export function modalityType(modality?: string | null): TagType {
  return modality === 'video' ? 'warning' : modality === 'image' ? 'primary' : 'info'
}

export function protocolLabel(protocol?: string | null): string {
  if (!protocol) return '—'
  return PROTOCOL_LABELS[protocol] ?? protocol
}

export function protocolType(protocol?: string | null): TagType {
  switch (protocol) {
    case 'openai_images':
      return 'primary'
    case 'google_gemini':
      return 'info'
    case 'happywan':
      return 'warning'
    case 'magi2':
      return 'success'
    default:
      return 'info'
  }
}

export function versionStatusType(status?: string | null): TagType {
  switch (status) {
    case 'active':
      return 'success'
    case 'draft':
      return 'warning'
    case 'archived':
      return 'info'
    default:
      return 'info'
  }
}

export function modelStatusType(status?: string | null): TagType {
  return status === 'active' ? 'success' : status === 'archived' ? 'info' : 'info'
}

export function supplierStatusType(status?: string | null): TagType {
  return status === 'active' ? 'success' : 'danger'
}

export function apiKeyStatusType(status?: string | null): TagType {
  return status === 'active' ? 'success' : 'danger'
}

export function enabledLabel(enabled?: boolean | null): string {
  return enabled ? 'Enabled' : 'Disabled'
}
