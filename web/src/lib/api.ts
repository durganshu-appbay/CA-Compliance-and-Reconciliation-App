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

// Books from Tally (Spec 2, 4a). Amounts are whole paise, debit negative and credit positive,
// as Tally signs them. Dates are ISO timestamps from the server; only their date part is used.
export type TallyLink = { tallyName: string; booksFrom: string }
export type SyncInfo = {
  id: number
  fy: string
  kind: 'full' | 'changes'
  status: 'ok' | 'failed'
  error: string
  added: number
  changed: number
  deleted: number
  startedBy: string
  finishedAt: string
}
export type TallyStatus = { link: TallyLink | null; syncs: SyncInfo[]; synced: string[]; years: string[]; today: string }
export type OpenTallyCompany = { name: string; guid: string; booksFrom: string }
export type SyncResult = { syncId: number; fy: string; kind: string; added: number; changed: number; deleted: number }
export type TBMonth = { debit: number; credit: number; closing: number }
export type TrialBalance = {
  fy: string
  months: string[]
  ledgers: { ledger: string; group: string; primaryGroup: string; opening: number; months: TBMonth[] }[]
}
export type OpenBill = {
  party: string
  name: string
  type: string
  date: string
  due: string | null
  amount: number
  daysLate: number
  reference: string
}
export type LedgerCategory = {
  guid: string
  name: string
  group: string
  category: string
  source: 'person' | 'rule' | ''
  chosenBy: string
  suggested: string // the language model's hint for a ledger with no category; '' when none
}

export type Company = {
  id: number
  legalName: string
  pan: string
  gstins: string[]
}

// Company details (plan 1.2). Dates are "YYYY-MM-DD"; "" means not given.
export type CompanyDetails = {
  id: number
  version: number
  legalName: string
  tradeName: string
  pan: string
  cin: string
  incorporationDate: string
  tan: string
  registeredAddress: string
  registeredState: string
  email: string
  phone: string
  accountingSoftware: '' | 'tally' | 'other' | 'none'
  booksUpTo: string
  auditorName: string
  auditorFirmRegNo: string
  auditorEmail: string
  traineeId: number | null
  managerId: number | null
  gstins: { gstin: string; registrationType: string; filingFrequency: string }[]
  registrations: { kind: string; number: string; stateCode: string }[]
  directors: { name: string; din: string; pan: string; designation: string; email: string; mobile: string }[]
  signatories: { name: string; authorised: boolean; hasDsc: boolean; dscExpiry: string }[]
  missing: string[]
}

export type Person = { id: number; name: string; role: Role }
export type State = { code: string; name: string }

/** Field errors from the server, keyed like "directors.0.din". */
export class FieldErrors extends Error {
  readonly errors: Record<string, string>
  constructor(errors: Record<string, string>) {
    super('Some details need fixing.')
    this.errors = errors
  }
}

// Onboarding questions (plan 1.3). The server sends only the questions that show.
export type StateCount = { state: string; count: number }
export type AnswerValue = boolean | string | number | string[] | StateCount[] | null
export type OnboardingQuestion = {
  key: string
  type: 'yes_no' | 'single' | 'multi' | 'money' | 'integer' | 'date' | 'text' | 'states' | 'state_counts'
  text: string
  help?: string
  options?: { value: string; label: string }[]
  allowNegative?: boolean
  answer: AnswerValue // money in whole paise
}
export type OnboardingView = {
  version: number
  sections: { key: string; title: string; questions: OnboardingQuestion[] }[]
  answered: number
  total: number
}

// Which forms apply (plan 1.4). Forms that do not apply are only counted.
export type FormResult = {
  code: string
  name: string
  number: string
  oldNumber: string
  authority: 'gst' | 'income_tax' | 'mca' | 'labour' | 'rbi'
  status: 'applies' | 'cannot_decide'
  because: string[]
  waitingFor: string[]
  needsCaCheck: boolean
}
export type FormsView = { asOf: string; forms: FormResult[]; notApplicable: number }

// Compliance calendar (plan 1.5): returns due in the financial year.
export type CalendarEntry = {
  formCode: string
  form: string
  scope: string
  period: string
  periodStart: string
  dueDate: string
  extended: boolean
  status: 'filed' | 'backlog' | 'overdue' | 'upcoming'
  ackNo?: string
  filedOn?: string
  needsCaCheck: boolean
}
export type CalendarView = {
  asOf: string
  financialYear: string
  onboardedOn: string
  entries: CalendarEntry[]
  ongoing: string[]
  undecided: { formCode: string; form: string; scope: string; waitingFor: string[] }[]
}

// Documents to collect (plan 1.6).
export type DocumentResult = {
  code: string
  name: string
  group: 'once' | 'monthly' | 'yearly' | 'extra'
  status: 'applies' | 'cannot_decide'
  waitingFor: string[]
  notInTally: boolean
  needsCaCheck: boolean
}
export type DocumentsView = { documents: DocumentResult[]; notNeeded: number }

// An uploaded file. period is "YYYY-MM" (monthly), "2026-27" (yearly) or "" (no period).
export type DocumentFile = {
  id: number
  code: string
  period: string
  name: string
  type: string
  size: number
  uploadedBy: string
  uploadedAt: string
}

/**
 * sendFile uploads a file as the request body (the name goes in X-File-Name), reporting progress
 * from 0 to 100. It rejects with FieldErrors for a refused file, or ApiError.
 */
export function sendFile(path: string, file: File, onProgress: (percent: number) => void): Promise<DocumentFile> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `/api${path}`)
    xhr.withCredentials = true
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')
    xhr.setRequestHeader('X-File-Name', encodeURIComponent(file.name))
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(Math.round((e.loaded / e.total) * 100))
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) return resolve(JSON.parse(xhr.responseText) as DocumentFile)
      if (xhr.getResponseHeader('Content-Type')?.startsWith('application/json')) {
        return reject(new FieldErrors((JSON.parse(xhr.responseText) as { errors: Record<string, string> }).errors))
      }
      reject(new ApiError(xhr.status, xhr.responseText.trim() || xhr.statusText))
    }
    xhr.onerror = () => reject(new ApiError(0, 'Could not reach the server.'))
    xhr.send(file)
  })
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
  state: 'new' | 'open' | 'reopened' | 'note'
  affects: string[]
}

export type ReconPair = 'gstr1' | 'gstr2b' | 'gstr3b' | 'prepared_gstr1' | 'prepared_gstr3b' | 'liability' | 'tds_rates' | 'form168' | 'itr6'

export type RunWithFindings = {
  id: number
  pair: ReconPair
  closed: { kind: string; field: string; key: string; message: string }[]
  gstin: string
  period: string
  ranAt: string
  ranBy: string
  findings: Finding[]
  recalc: string[] // compliance values changed since the run
}

export type RunResult = { runId: number; differences: number; notes: number; new: number; open: number; reopened: number; closed: number }
export type RunSummary = { id: number; pair: ReconPair; gstin: string; period: string; ranAt: string; ranBy: string; differences: number }

// body is sent as JSON; rawBody (already JSON text, such as an uploaded file) is sent as is.
async function request<T>(method: string, path: string, body?: unknown, rawBody?: string): Promise<T> {
  const hasBody = body !== undefined || rawBody !== undefined
  const res = await fetch(`/api${path}`, {
    method,
    credentials: 'same-origin',
    headers: hasBody ? { 'Content-Type': 'application/json' } : undefined,
    body: rawBody ?? (body === undefined ? undefined : JSON.stringify(body)),
  })
  if (res.status === 400 && res.headers.get('Content-Type')?.startsWith('application/json')) {
    throw new FieldErrors(((await res.json()) as { errors: Record<string, string> }).errors)
  }
  if (!res.ok) {
    throw new ApiError(res.status, (await res.text()).trim() || res.statusText)
  }
  return (res.status === 204 ? undefined : await res.json()) as T
}

// Portal data: what was read from the portal downloads uploaded on the Documents tab. Amounts are
// whole paise.
export type PortalTaxes = { taxablePaise: number; igstPaise: number; cgstPaise: number; sgstPaise: number; cessPaise: number }
export type Gstr2bSummary = {
  generated: string
  sections: ({ part: 'docdata' | 'docRejdata' | 'itcrev'; section: string; count: number } & PortalTaxes)[]
  unread: string[]
}
export type Gstr1Summary = { b2bInvoices: number; b2b: PortalTaxes; unregisteredGroups: number; notes: string[] }
export type Gstr3bCell = { table: string; row: string; column: string; place?: string; label: string; paise: number | null }
export type Gstr3bSummary = { cells: Gstr3bCell[]; blanks: number; notFound: string[]; notRecognised?: string }
// A person's check of the figures read from a filed GSTR-3B; origin says read, corrected or typed.
export type Gstr3bCheck = {
  gstin: string
  checkedBy: string
  checkedAt: string
  cells: (Gstr3bCell & { origin: 'read' | 'corrected' | 'typed' })[]
  read: number
  corrected: number
  typed: number
}
export type Form26asSummary = {
  form: '26AS' | '168'
  deductors: { part: 'I' | 'VI'; name: string; tan: string; entries: number; amountPaise: number; taxPaise: number; depositedPaise: number }[]
  unreadParts: Record<string, number>
}
type PortalReadBase = {
  id: number
  documentId: number
  code: string
  fileName: string
  gstin: string
  pan: string
  period: string
  readBy: string
  readAt: string
  check?: Gstr3bCheck
}
export type PortalRead = PortalReadBase &
  (
    | { kind: 'gstr2b'; summary: Gstr2bSummary }
    | { kind: 'gstr1'; summary: Gstr1Summary }
    | { kind: 'gstr3b'; summary: Gstr3bSummary }
    | { kind: 'form26as'; summary: Form26asSummary }
    | { kind: 'salary_register'; summary: { employees: number; grossPaise: number } }
    | { kind: 'itr'; summary: { assessmentYear: string; pan: string; rupees: Record<string, number> } }
    | { kind: 'not_read'; summary: { reason: string } }
  )

// Prepared forms (plan 2.3). paise is null for a blank field.
export type PreparedSummary = {
  id: number
  form: 'GSTR1' | 'GSTR3B' | 'PMT06'
  gstin: string
  period: string
  status: 'draft' | 'under_review'
  blanks: number
  preparedBy: string
  preparedAt: string
}
export type PreparedField = {
  key: string
  section: string
  label: string
  paise: number | null
  formula: string
  derived: boolean
  sources: { ref: string; voucherId?: number; paise: number }[]
  enteredBy?: string
}
export type PreparedDetail = PreparedSummary & { notes: string[]; recalc: string[]; fields: PreparedField[] }

// The liability ledger (plan 2.6 step 4). Amounts are whole paise.
export type LiabilityMonth = {
  month: string
  openingPaise: number
  duePaise: number
  paidPaise: number
  closingPaise: number
  dueDate: string
  shortfallPaise: number
  interestPaise: number
  expectedPaise: number
}
export type LiabilityView = {
  fy: string
  asOf: string
  heads: { tax: 'GST' | 'TDS'; head: string; label: string; months: LiabilityMonth[] }[]
  notes: string[]
}

// TDS (plan 2.3): settings and the quarterly statement Form 140. Amounts are whole paise.
export type TdsDeductor = {
  type: string
  address: [string, string, string, string, string]
  state: string
  pincode: string
  email: string
  phone: string
  respName: string
  respDesignation: string
  respPan: string
  respAddress: string
  respState: string
  respPincode: string
  respEmail: string
  respPhone: string
  saved: boolean
}
export type TdsChallan = {
  voucherGuid: string
  voucher: string
  date: string
  ledger: string
  amountPaise: number
  bsr: string
  serial: string
  interestPaise: number
  feePaise: number
  othersPaise: number
}
export type TdsSettings = {
  fy: string
  ledgers: { guid: string; name: string; section: string }[]
  sections: { code: string; label: string }[]
  states: { code: string; label: string }[]
  deductor: TdsDeductor
  challans: TdsChallan[]
  fvu: boolean
}
export type TdsLine = { voucher: string; date: string; party: string; pan: string; ledger: string; section: string; amountPaise: number; taxPaise: number; challan: string }
export type TdsStatement = { fy: string; quarter: string; problems: string[]; notes: string[]; csi: CsiFile | null; howToCsi: string; lines: TdsLine[]; unpaid: TdsLine[]; ready: boolean }
export type FvuError = { line: string; record: string; code: string; message: string; plain: string }
export type FvuResult = { valid: boolean; errors: FvuError[] | null; note: string; missing: string }
export type CsiFile = { fileId: number; name: string; uploadedBy: string; uploadedAt: string }

// Payroll returns (plan 2.3). ECR amounts are whole rupees; ESIC amounts are paise.
export type PayrollMonth = {
  period: string
  fileName: string
  ecr: { uan: string; name: string; gross: number; epfWages: number; epsWages: number; edliWages: number; eeShare: number; epsShare: number; erShare: number; ncpDays: number }[]
  esic: { ip: string; name: string; days: number; wagesPaise: number; employeePaise: number; employerPaise: number; reason: string; lastWorkingDay: string }[]
  problems: string[]
  totals: Record<string, number>
}

// Push to Tally (plan 2.4). Line amounts are paise, debit negative and credit positive, as Tally signs them.
export type PushLine = { ledger: string; paise: number }
export type PushProposal = {
  findingId: number | null
  type: string
  date: string
  reference: string
  referenceDate: string
  party: string
  narration: string
  lines: PushLine[]
}
export type PushEntry = Omit<PushProposal, 'findingId'> & {
  id: number
  tag: string
  findingId: number | null
  status: 'proposed' | 'approved' | 'pushed' | 'confirmed' | 'discarded'
  proposedBy: string
  proposedAt: string
  approvedBy: string
  approvedAt: string | null
  voucherGuid: string
  rerunId: number | null
  log: { at: string; user: string; outcome: 'created' | 'refused' | 'failed'; reply: string }[]
}
export type PushView = {
  entries: PushEntry[]
  ledgers: string[]
  findings: { id: number; pair: string; gstin: string; period: string; message: string }[]
  voucherTypes: string[]
}
export type PushResult = {
  status: string
  confirmed: boolean
  sync: SyncResult | null
  rerun: { runId: number; differences: number; closed: number } | null
  findingClosed: boolean
}


// Compliance values (Settings). amount is paise, a count, basis points or a day, by unit.
export type ComplianceUnit = 'paise' | 'count' | 'bp' | 'bp_per_month' | 'bp_per_year' | 'due_rule' | 'day_of_month' | 'date'
export type ComplianceStatus = 'confirmed' | 'needs_ca_check' | 'not_entered'
export type ComplianceVersion = {
  id: number
  item: string
  firmOwn: boolean
  amount: number | null
  params?: Record<string, unknown>
  from: string
  to: string
  source: string
  note: string
  addedBy: string
  addedAt: string
  confirmedBy: string
  confirmedAt: string | null
  status: ComplianceStatus
}
export type ComplianceItem = {
  id: string
  group: 'due_date' | 'threshold' | 'interest' | 'tds_rate' | 'payroll' | 'qrmp' | 'form_numbers'
  description: string
  unit: ComplianceUnit
  affects: string[]
  current: ComplianceVersion
  history: ComplianceVersion[]
}
export type ComplianceProposal = {
  item: string
  amount?: number
  params?: Record<string, unknown>
  date?: string
  from: string
  to: string
  source: string
  note: string
}
export type Affected = { id: number; companyId: number; company: string; what: string; gstin: string; period: string }
export type ComplianceImpact = { preparedForms: Affected[]; runs: Affected[]; views: string[] }

// AI model settings (Settings, admin only). The API key is sent in only, never returned.
export type LlmSettings = {
  provider: string
  url: string
  model: string
  enabled: boolean
  keySaved: boolean
  keyLast4: string
  updatedBy: string
  updatedAt: string
  inUse: 'saved' | 'server' | 'off'
  canSaveKey: boolean
  offline: boolean
  serverModel: string
}
export type LlmSettingsInput = { provider: string; url: string; model: string; enabled: boolean; key?: string }

// The ESIC portal's template and the matching of its columns (Payroll tab).
export type EsicTemplate = {
  fileName: string
  uploadedAt: string | null
  headers: string[]
  fingerprint: string
  suggested: string[]
  confirmed: string[] | null
  confirmedBy: string
  confirmedAt: string | null
  fields: { key: string; label: string; required: boolean }[]
}
// What a portal said about a file the app made.
export type SubmissionResult = {
  id: number
  kind: 'ecr' | 'esic' | 'tds'
  period: string
  result: 'accepted' | 'rejected'
  note: string
  recordedBy: string
  recordedAt: string
}
export const api = {
  me: () => request<User>('GET', '/me'),
  login: (email: string, password: string) => request<User>('POST', '/login', { email, password }),
  logout: () => request<void>('POST', '/logout'),
  companies: () => request<Company[]>('GET', '/companies'),
  createCompany: (legalName: string, pan: string, gstins: string[]) =>
    request<Company>('POST', '/companies', { legalName, pan, gstins }),
  companyDetails: (id: number) => request<CompanyDetails>('GET', `/companies/${id}`),
  updateCompany: (d: CompanyDetails) => request<CompanyDetails>('PUT', `/companies/${d.id}`, d),
  // Money answers are sent as rupees text; the server converts them to paise exactly.
  onboarding: (id: number) => request<OnboardingView>('GET', `/companies/${id}/onboarding`),
  saveAnswers: (id: number, answers: Record<string, AnswerValue>) =>
    request<OnboardingView>('PATCH', `/companies/${id}/onboarding`, { answers }),
  // previewAnswers shows which questions would appear with unsaved answers; nothing is saved.
  previewAnswers: (id: number, answers: Record<string, AnswerValue>) =>
    request<OnboardingView>('POST', `/companies/${id}/onboarding/preview`, { answers }),
  forms: (id: number) => request<FormsView>('GET', `/companies/${id}/forms`),
  calendar: (id: number) => request<CalendarView>('GET', `/companies/${id}/calendar`),
  recordFiling: (id: number, f: { formCode: string; scope: string; periodStart: string; ackNo: string; filedOn: string }) =>
    request<void>('POST', `/companies/${id}/filings`, f),
  documents: (id: number) => request<DocumentsView>('GET', `/companies/${id}/documents`),
  documentFiles: (id: number) => request<DocumentFile[]>('GET', `/companies/${id}/document-files`),
  removeDocumentFile: (id: number, fileId: number) => request<void>('DELETE', `/companies/${id}/document-files/${fileId}`),
  people: () => request<Person[]>('GET', '/users'),
  states: () => request<State[]>('GET', '/gst-states'),
  llmSettings: () => request<LlmSettings>('GET', '/settings/llm'),
  saveLlmSettings: (s: LlmSettingsInput) => request<LlmSettings>('PUT', '/settings/llm', s),
  testLlmSettings: () => request<{ ok: boolean; message: string }>('POST', '/settings/llm/test'),
  complianceValues: () => request<ComplianceItem[]>('GET', '/compliance-values'),
  complianceImpact: (p: ComplianceProposal) => request<ComplianceImpact>('POST', '/compliance-values/impact', p),
  proposeComplianceValue: (p: ComplianceProposal) =>
    request<{ id: number; impact: ComplianceImpact }>('POST', '/compliance-values', p),
  confirmComplianceValue: (valueId: number) => request<void>('POST', `/compliance-values/${valueId}/confirm`),
  tallyStatus: (id: number) => request<TallyStatus>('GET', `/companies/${id}/tally`),
  tallyCompanies: (id: number) => request<OpenTallyCompany[]>('GET', `/companies/${id}/tally/companies`),
  tallyLink: (id: number, guid: string) => request<TallyLink>('POST', `/companies/${id}/tally/link`, { guid }),
  tallySync: (id: number, fy: string, kind: 'full' | 'changes') =>
    request<SyncResult>('POST', `/companies/${id}/tally/sync`, { fy, kind }),
  trialBalance: (id: number, fy: string) =>
    request<TrialBalance>('GET', `/companies/${id}/books/trial-balance?fy=${encodeURIComponent(fy)}`),
  bills: (id: number, asOf: string) => request<OpenBill[]>('GET', `/companies/${id}/books/bills?asOf=${asOf}`),
  ledgerCategories: (id: number) =>
    request<{ ledgers: LedgerCategory[]; categories: { code: string; label: string }[]; suggestions: boolean }>('GET', `/companies/${id}/books/ledgers`),
  suggestCategories: (id: number) => request<void>('POST', `/companies/${id}/books/ledgers/suggest`),
  setLedgerCategory: (id: number, guid: string, category: string) =>
    request<void>('PUT', `/companies/${id}/books/ledgers/${encodeURIComponent(guid)}/category`, { category }),
  portal: (id: number) => request<PortalRead[]>('GET', `/companies/${id}/portal`),
  preparedForms: (id: number) => request<PreparedSummary[]>('GET', `/companies/${id}/prepared-forms`),
  prepareForm: (id: number, form: string, gstin: string, period: string) =>
    request<PreparedDetail>('POST', `/companies/${id}/prepared-forms`, { form, gstin, period }),
  preparedForm: (id: number, formId: number) => request<PreparedDetail>('GET', `/companies/${id}/prepared-forms/${formId}`),
  setPreparedField: (id: number, formId: number, key: string, paise: number) =>
    request<PreparedDetail>('POST', `/companies/${id}/prepared-forms/${formId}/fields`, { key, paise }),
  sendForReview: (id: number, formId: number) => request<PreparedDetail>('POST', `/companies/${id}/prepared-forms/${formId}/review`, {}),
  preparedFileUrl: (id: number, formId: number) => `/api/companies/${id}/prepared-forms/${formId}/file`,
  reconcile: (companyId: number, pair: ReconPair, gstin: string, period: string) =>
    request<RunResult>('POST', `/companies/${companyId}/reconcile`, { pair, gstin, period }),
  liabilities: (companyId: number, fy: string, asOf: string) =>
    request<LiabilityView>('GET', `/companies/${companyId}/liabilities?fy=${fy}&asOf=${asOf}`),
  payroll: (id: number, period: string) => request<PayrollMonth>('GET', `/companies/${id}/payroll?period=${period}`),
  pushView: (id: number) => request<PushView>('GET', `/companies/${id}/push`),
  proposePush: (id: number, p: PushProposal) => request<{ id: number }>('POST', `/companies/${id}/push`, p),
  pushPreview: (id: number, pushId: number) => request<{ xml: string }>('GET', `/companies/${id}/push/${pushId}/preview`),
  approvePush: (id: number, pushId: number) => request<void>('POST', `/companies/${id}/push/${pushId}/approve`),
  discardPush: (id: number, pushId: number) => request<void>('POST', `/companies/${id}/push/${pushId}/discard`),
  sendPush: (id: number, pushId: number) => request<PushResult>('POST', `/companies/${id}/push/${pushId}/send`),
  payrollFileUrl: (id: number, period: string, file: 'ecr' | 'esic') => `/api/companies/${id}/payroll/${file}?period=${period}`,
  tdsSettings: (id: number, fy: string) => request<TdsSettings>('GET', `/companies/${id}/tds?fy=${fy}`),
  setTdsSection: (id: number, guid: string, section: string) =>
    request<void>('PUT', `/companies/${id}/tds/ledgers/${encodeURIComponent(guid)}/section`, { section }),
  saveTdsDeductor: (id: number, d: TdsDeductor) => request<void>('PUT', `/companies/${id}/tds/deductor`, d),
  saveTdsChallan: (id: number, guid: string, c: { bsr: string; serial: string; interestPaise: number; feePaise: number; othersPaise: number }) =>
    request<void>('PUT', `/companies/${id}/tds/challans/${encodeURIComponent(guid)}`, c),
  tdsStatement: (id: number, fy: string, quarter: string) =>
    request<TdsStatement>('GET', `/companies/${id}/tds/statement?fy=${fy}&quarter=${quarter}`),
  tdsStatementUrl: (id: number, fy: string, quarter: string) => `/api/companies/${id}/tds/statement/file?fy=${fy}&quarter=${quarter}`,
  tdsValidate: (id: number, fy: string, quarter: string) =>
    request<FvuResult>('POST', `/companies/${id}/tds/statement/fvu?fy=${fy}&quarter=${quarter}`),
  checkGstr3b: (id: number, readId: number, body: { gstin: string; cells: Gstr3bCell[] }) =>
    request<Gstr3bCheck>('POST', `/companies/${id}/portal/${readId}/gstr3b-check`, body),
  esicTemplate: (id: number) => request<EsicTemplate>('GET', `/companies/${id}/payroll/esic-template`),
  matchEsicTemplate: (id: number, fingerprint: string, fields: string[]) =>
    request<EsicTemplate>('PUT', `/companies/${id}/payroll/esic-template/match`, { fingerprint, fields }),
  submissionResults: (id: number) => request<SubmissionResult[]>('GET', `/companies/${id}/submission-results`),
  recordSubmissionResult: (id: number, r: { kind: string; period: string; result: string; note: string }) =>
    request<SubmissionResult>('POST', `/companies/${id}/submission-results`, r),
  reconRuns: (companyId: number) => request<RunSummary[]>('GET', `/companies/${companyId}/recon-runs`),
  // null when no reconciliation has been run yet (the server answers 204). Not undefined:
  // TanStack Query treats undefined data as an error.
  findings: async (companyId: number, pair: ReconPair, gstin: string, period: string) =>
    (await request<RunWithFindings | undefined>(
      'GET',
      `/companies/${companyId}/findings?pair=${pair}&gstin=${encodeURIComponent(gstin)}&period=${period}`,
    )) ?? null,
}
