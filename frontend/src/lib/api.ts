export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(fn: () => void) {
  unauthorizedHandler = fn
}

export async function api<T = any>(
  url: string,
  options: RequestInit & { json?: unknown } = {}
): Promise<T> {
  const { json, headers, ...rest } = options
  const mergedHeaders: Record<string, string> = {
    ...(headers as Record<string, string> | undefined),
  }
  let body = rest.body
  if (json !== undefined) {
    mergedHeaders['Content-Type'] = 'application/json'
    body = JSON.stringify(json)
  }

  const res = await fetch(url, {
    credentials: 'include',
    ...rest,
    headers: mergedHeaders,
    body,
  })

  if (res.status === 401 && unauthorizedHandler && !url.startsWith('/api/auth/')) {
    unauthorizedHandler()
  }

  if (!res.ok) {
    let msg = `Request failed (${res.status})`
    try {
      const data = await res.json()
      if (data?.detail) {
        msg = typeof data.detail === 'string' ? data.detail : JSON.stringify(data.detail)
      } else if (data?.error) {
        msg = String(data.error)
      }
    } catch {
      try {
        const text = await res.text()
        if (text) msg = text
      } catch {
        // ignore
      }
    }
    throw new ApiError(res.status, msg)
  }

  const ct = res.headers.get('content-type') || ''
  if (ct.includes('application/json')) {
    return (await res.json()) as T
  }
  return (await res.text()) as unknown as T
}

export function buildWsUrl(path: string, params?: Record<string, string | number | undefined>): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const url = new URL(`${proto}//${window.location.host}${path}`)
  if (params) {
    Object.entries(params).forEach(([k, v]) => {
      if (v !== undefined && v !== '') {
        url.searchParams.set(k, String(v))
      }
    })
  }
  return url.toString()
}
