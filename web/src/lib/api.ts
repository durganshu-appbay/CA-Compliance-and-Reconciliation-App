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

export type Company = {
  id: number
  legalName: string
  pan: string
  gstins: string[]
}

export type Finding = {
  id: number
  kind: string
  field: string
  key: string
  booksPaise: number | null // whole paise
  filedPaise: number | null
  booksSource: string
  filedSource: string
  message: string
}

export type RunWithFindings = {
  id: number
  gstin: string
  period: string
  ranAt: string
  ranBy: string
  findings: Finding[]
}

export type RunResult = { runId: number; differences: number; notes: number }

// body is sent as JSON; rawBody (already JSON text, such as an uploaded file) is sent as is.
async function request<T>(method: string, path: string, body?: unknown, rawBody?: string): Promise<T> {
  const hasBody = body !== undefined || rawBody !== undefined
  const res = await fetch(`/api${path}`, {
    method,
    credentials: 'same-origin',
    headers: hasBody ? { 'Content-Type': 'application/json' } : undefined,
    body: rawBody ?? (body === undefined ? undefined : JSON.stringify(body)),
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
  companies: () => request<Company[]>('GET', '/companies'),
  tallyPull: (companyId: number, from: string, to: string) =>
    request<{ pullId: number; voucherCount: number }>('POST', `/companies/${companyId}/tally-pull`, { from, to }),
  uploadFiled: (companyId: number, fileText: string) =>
    request<{ id: number; gstin: string; period: string }>('POST', `/companies/${companyId}/filed-returns`, undefined, fileText),
  reconcile: (companyId: number, gstin: string, period: string) =>
    request<RunResult>('POST', `/companies/${companyId}/reconcile`, { gstin, period }),
  // null when no reconciliation has been run yet (the server answers 204). Not undefined:
  // TanStack Query treats undefined data as an error.
  findings: async (companyId: number) =>
    (await request<RunWithFindings | undefined>('GET', `/companies/${companyId}/findings`)) ?? null,
}
