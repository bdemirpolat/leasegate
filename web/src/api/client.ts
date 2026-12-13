// The only code that calls fetch. Pages use the hooks in api/<area>.ts.

import { plural } from '../lib/plural'

/** An error response from the server: `{ code, message }` with a status. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  extraHeaders?: Record<string, string>,
): Promise<T> {
  const headers: Record<string, string> = { ...extraHeaders }
  if (method === 'POST' || method === 'PUT' || body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: Object.keys(headers).length > 0 ? headers : undefined,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.ok) {
    return (res.status === 204 ? undefined : await res.json()) as T
  }
  const err: unknown = await res.json().catch(() => null)
  if (isErrorBody(err)) throw new ApiError(res.status, err.code, err.message)
  if (res.status === 429) {
    throw new ApiError(
      429,
      'rate_limited',
      rateLimitMessage(res.headers.get('Retry-After')),
    )
  }
  throw new ApiError(
    res.status,
    'http_error',
    `The server answered with status ${res.status}.`,
  )
}

function rateLimitMessage(retryAfter: string | null): string {
  if (retryAfter !== null && /^\d+$/.test(retryAfter.trim())) {
    const secs = Number(retryAfter.trim())
    if (secs > 0) {
      if (secs < 60) {
        return `Too many requests. Try again in ${plural(secs, 'second')}.`
      }
      const mins = Math.ceil(secs / 60)
      return `Too many requests. Try again in ${plural(mins, 'minute')}.`
    }
  }
  return 'Too many requests. Please try again shortly.'
}

function isErrorBody(v: unknown): v is { code: string; message: string } {
  return typeof v === 'object' && v !== null && 'code' in v && 'message' in v
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T = void>(
    path: string,
    body?: unknown,
    headers?: Record<string, string>,
  ) => request<T>('POST', path, body, headers),
  put: <T = void>(path: string, body?: unknown) =>
    request<T>('PUT', path, body),
  delete: (path: string) => request<void>('DELETE', path),
}
