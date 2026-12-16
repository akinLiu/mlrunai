import axios, { AxiosError, type AxiosRequestConfig } from 'axios'

export const TOKEN_KEY = 'mlrunai_admin_token'

/** Normalized API error shape: `{code, message, status}`. */
export interface ApiError {
  code: string
  message: string
  status: number
  details?: unknown
}

export function isApiError(error: unknown): error is ApiError {
  return (
    typeof error === 'object' &&
    error !== null &&
    'code' in error &&
    'message' in error &&
    'status' in error
  )
}

/** Human-friendly message for any thrown value. */
export function errorMessage(error: unknown, fallback = 'Something went wrong. Please try again.'): string {
  if (isApiError(error)) return error.message || fallback
  if (error instanceof Error && error.message) return error.message
  return fallback
}

/** Short `CODE: message` string when an API error carries a code. */
export function errorSummary(error: unknown, fallback = 'Request failed.'): string {
  if (isApiError(error)) return error.code ? `${error.code}: ${error.message}` : error.message || fallback
  return errorMessage(error, fallback)
}

function normalizeAxiosError(error: AxiosError): ApiError {
  if (error.response) {
    const status = error.response.status
    const body = error.response.data as
      | { error?: { code?: unknown; message?: unknown; details?: unknown } }
      | undefined
    const raw = body?.error
    const code = typeof raw?.code === 'string' && raw.code ? raw.code : `HTTP_${status}`
    let message = typeof raw?.message === 'string' ? raw.message : ''
    if (!message) {
      if (status === 401) message = 'Your session is invalid or has expired. Please sign in again.'
      else if (status === 403) message = 'You do not have permission to perform this action.'
      else if (status === 404) message = 'The requested resource was not found.'
      else if (status === 409) message = 'The request conflicts with the current state of the resource.'
      else if (status === 429) message = 'Too many requests. Please slow down and try again.'
      else if (status >= 500) message = 'The admin API encountered an internal error. Please try again.'
      else message = `Request failed with status ${status}.`
    }
    return { code, message, status, details: raw?.details }
  }
  if (error.code === 'ECONNABORTED' || error.code === 'ETIMEDOUT' || /timeout/i.test(error.message || '')) {
    return {
      code: 'TIMEOUT',
      message: 'The request timed out. The admin API may be unavailable — check that admin-api is running on port 8081.',
      status: 0,
    }
  }
  return {
    code: 'NETWORK_ERROR',
    message: 'Unable to reach the admin API. Check that admin-api is running on http://localhost:8081 and try again.',
    status: 0,
  }
}

let unauthorizedHandler: (() => void) | null = null

/** Registered from main.ts to clear auth state and redirect to /login on a 401. */
export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler
}

/** Remove undefined / null / empty-string entries so they are not sent as query params. */
export function cleanParams(params: Record<string, unknown>): Record<string, string | number | boolean> {
  const out: Record<string, string | number | boolean> = {}
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
    if (typeof value === 'string' && value.trim() === '') continue
    if (typeof value === 'string') out[key] = value.trim()
    else if (typeof value === 'number' || typeof value === 'boolean') out[key] = value
  }
  return out
}

const http = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '',
  timeout: 20000,
  headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
})

http.interceptors.request.use((config) => {
  try {
    const token = localStorage.getItem(TOKEN_KEY)
    if (token) config.headers.Authorization = `Bearer ${token}`
  } catch {
    // localStorage unavailable (e.g. privacy mode) — continue without a token.
  }
  return config
})

http.interceptors.response.use(
  (response) => response,
  (error: AxiosError) => {
    const apiError = normalizeAxiosError(error)
    const url = error.config?.url ?? ''
    const isLoginCall = url.includes('/api/admin/auth/login')
    if (apiError.status === 401 && !isLoginCall) {
      try {
        unauthorizedHandler?.()
      } catch {
        // never let handler errors mask the API error
      }
    }
    return Promise.reject(apiError)
  },
)

/** Perform a request and unwrap the `{"data": ...}` envelope. */
export async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const response = await http.request<{ data: T }>(config)
  return response.data?.data
}

export function get<T>(url: string, params?: Record<string, unknown>): Promise<T> {
  return request<T>({ method: 'GET', url, params })
}

export function post<T>(url: string, data?: unknown): Promise<T> {
  return request<T>({ method: 'POST', url, data })
}

export function patch<T>(url: string, data?: unknown): Promise<T> {
  return request<T>({ method: 'PATCH', url, data })
}

export function put<T>(url: string, data?: unknown): Promise<T> {
  return request<T>({ method: 'PUT', url, data })
}

export function del<T>(url: string): Promise<T> {
  return request<T>({ method: 'DELETE', url })
}

export default http
