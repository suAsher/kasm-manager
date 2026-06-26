type ApiEnvelope<T> = {
  success: boolean
  data?: T
  error?: {
    code: string
    message: string
  }
  requestId?: string
}

type ApiRequestOptions = {
  body?: unknown
  csrf?: boolean
  headers?: HeadersInit
  method?: string
}

export class ApiError extends Error {
  readonly code: string
  readonly requestId?: string
  readonly status: number

  constructor(message: string, status: number, code: string, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.requestId = requestId
    this.status = status
  }
}

let csrfToken: string | null = null

export function clearCSRFToken() {
  csrfToken = null
}

async function ensureCSRFToken(): Promise<string> {
  if (csrfToken) {
    return csrfToken
  }
  const payload = await apiRequest<{ token: string }>('/api/auth/csrf', {
    method: 'GET',
    csrf: false,
  })
  csrfToken = payload.token
  return csrfToken
}

function isWrite(method: string) {
  return !['GET', 'HEAD', 'OPTIONS'].includes(method.toUpperCase())
}

function redirectToLogin(path: string) {
  if (path !== '/api/auth/login' && window.location.pathname !== '/login') {
    window.location.assign('/login')
  }
}

export async function apiRequest<T>(
  path: string,
  options: ApiRequestOptions = {},
): Promise<T> {
  const method = options.method ?? 'GET'
  const headers = new Headers(options.headers)
  headers.set('Accept', 'application/json')
  if (options.body !== undefined) {
    headers.set('Content-Type', 'application/json')
  }
  if (options.csrf !== false && isWrite(method) && path !== '/api/auth/login') {
    headers.set('X-CSRF-Token', await ensureCSRFToken())
  }

  const response = await fetch(path, {
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
    credentials: 'include',
    headers,
    method,
  })
  const envelope = (await response.json().catch(() => ({
    success: false,
    error: { code: 'INVALID_RESPONSE', message: 'Invalid API response' },
  }))) as ApiEnvelope<T>

  if (response.status === 401) {
    clearCSRFToken()
    redirectToLogin(path)
  }
  if (!response.ok || !envelope.success) {
    throw new ApiError(
      envelope.error?.message ?? 'Request failed',
      response.status,
      envelope.error?.code ?? 'REQUEST_FAILED',
      envelope.requestId,
    )
  }
  return envelope.data as T
}

export const api = {
  delete: <T>(path: string, body?: unknown) =>
    apiRequest<T>(path, { body, method: 'DELETE' }),
  get: <T>(path: string) => apiRequest<T>(path),
  patch: <T>(path: string, body: unknown) =>
    apiRequest<T>(path, { body, method: 'PATCH' }),
  post: <T>(path: string, body: unknown, options?: Pick<ApiRequestOptions, 'csrf'>) =>
    apiRequest<T>(path, { body, csrf: options?.csrf, method: 'POST' }),
}
