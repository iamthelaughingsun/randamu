const key = 'randamu:console'

export function token() {
  return sessionStorage.getItem(key) ?? ''
}

export function setToken(value: string) {
  if (value) sessionStorage.setItem(key, value)
  else sessionStorage.removeItem(key)
}

export async function api<T = void>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const headers = new Headers()
  const session = token()
  if (session) headers.set('Authorization', `Bearer ${session}`)
  if (body !== undefined) headers.set('Content-Type', 'application/json')
  const res = await fetch(`/admin/v1${path}`, {
    method, headers, body: JSON.stringify(body), cache: 'no-store', signal: AbortSignal.timeout(90000),
  })
  if (res.status === 401 && session && session === token()) window.dispatchEvent(new Event('session-expired'))
  if (!res.ok) {
    const data = await res.json().catch(() => null)
    throw new Error(data?.error?.message || `Ошибка запроса: ${res.status}`)
  }
  if (res.status === 204) return undefined as T
  if (res.headers.get('content-type')?.includes('application/json')) return res.json()
  return await res.text() as T
}
