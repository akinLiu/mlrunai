import axios, { AxiosError, type AxiosRequestConfig } from 'axios'
import type { ApiErrorShape } from '@/types'

export const TOKEN_KEY = 'mlrunai_user_token'

export class ApiError extends Error implements ApiErrorShape {
  code: string
  status: number
  details?: unknown
  constructor(code: string, message: string, status: number, details?: unknown) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
    this.details = details
  }
}

export function getToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setToken(token: string) {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    /* ignore storage errors */
  }
}

type UnauthorizedHandler = () => void
let unauthorizedHandler: UnauthorizedHandler | null = null
export function setUnauthorizedHandler(fn: UnauthorizedHandler) {
  unauthorizedHandler = fn
}

const AUTH_FREE_PATHS = [
  '/api/auth/login',
  '/api/auth/register',
  '/api/auth/verify-email',
  '/api/auth/resend-verification',
  '/api/auth/forgot-password',
  '/api/auth/reset-password',
]

export const http = axios.create({
  baseURL: '',
  timeout: 30000,
  headers: { Accept: 'application/json' },
})

http.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers = config.headers || {}
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

export function normalizeError(err: unknown): ApiError {
  if (err instanceof ApiError) return err
  const ax = err as AxiosError<any>
  if (ax && ax.isAxiosError) {
    const status = ax.response?.status ?? 0
    const body = ax.response?.data
    const e = body?.error
    if (e && typeof e === 'object') {
      return new ApiError(String(e.code || 'ERROR'), String(e.message || 'Request failed'), status, e.details)
    }
    if (status === 0) {
      const isTimeout = ax.code === 'ECONNABORTED'
      return new ApiError(
        isTimeout ? 'TIMEOUT' : 'NETWORK_ERROR',
        isTimeout
          ? 'The request timed out. Please try again.'
          : 'Unable to reach the server. Please check your connection or try again shortly.',
        0,
      )
    }
    return new ApiError('HTTP_ERROR', `Request failed with status ${status}`, status, body)
  }
  return new ApiError('UNKNOWN_ERROR', (err as Error)?.message || 'Something went wrong', 0)
}

http.interceptors.response.use(
  (res) => res,
  (err) => {
    const apiErr = normalizeError(err)
    const url: string = (err as AxiosError)?.config?.url || ''
    const isAuthFree = AUTH_FREE_PATHS.some((p) => url.startsWith(p))
    if (apiErr.status === 401 && !isAuthFree) {
      setToken('')
      if (unauthorizedHandler) unauthorizedHandler()
    }
    return Promise.reject(apiErr)
  },
)

/** Perform a request and unwrap the `{data: ...}` envelope. */
export async function request<T>(config: AxiosRequestConfig): Promise<T> {
  try {
    const res = await http.request<{ data: T }>(config)
    return res.data?.data as T
  } catch (e) {
    throw normalizeError(e)
  }
}

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message
  if (e instanceof Error) return e.message
  return 'Something went wrong'
}

export function errorCode(e: unknown): string {
  if (e instanceof ApiError) return e.code
  return ''
}

export function apiBaseUrl(): string {
  const env = (import.meta as any).env || {}
  return env.VITE_API_BASE_URL || 'http://localhost:8080'
}
