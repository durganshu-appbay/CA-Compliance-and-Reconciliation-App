// Calls to the Go server's JSON API. The session is an HttpOnly cookie, so no token is handled here.

export type Role = 'ca' | 'manager' | 'trainee' | 'admin'

export type User = {
  id: number
  firmId: number
  email: string
  name: string
  role: Role
}

export const roleLabels: Record<Role, string> = {
  ca: 'CA',
  manager: 'Manager',
  trainee: 'Trainee',
  admin: 'Admin',
}

export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api${path}`, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(res.status, (await res.text()).trim() || res.statusText)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

export const api = {
  me: () => request<User>('GET', '/me'),
  login: (email: string, password: string) => request<User>('POST', '/login', { email, password }),
  logout: () => request<void>('POST', '/logout'),
}
