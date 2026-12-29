import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Eye, FileText, RefreshCw, Trash2, TriangleAlert, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { ErrorState, LoadingRows } from '@/components/States'
import { CaCheckBadge } from '@/components/StatusBadge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { ApiError, type DocumentFile, type DocumentResult, FieldErrors, api, sendFile } from '@/lib/api'
import { formatDate, monthLabel } from '@/lib/dates'
import { selectClass } from '@/lib/styles'

const groups: { key: DocumentResult['group']; title: string }[] = [
  { key: 'once', title: 'Once, at onboarding' },
  { key: 'monthly', title: 'Every month' },
  { key: 'yearly', title: 'Every year' },
  { key: 'extra', title: 'Extra, for this company' },
]

const maxSize = 25 * 1024 * 1024
const accept = '.pdf,.jpg,.jpeg,.png,.xlsx,.csv,.json,.xml,.txt'
// PDFs and images open in the browser ("View"); other files are downloaded.
const viewable = new Set(['application/pdf', 'image/png', 'image/jpeg'])

// periods lists the months and financial years of the last two financial years, newest first,
// up to the "as of" date; the first of each is the last completed one.
function periods(asOf: string) {
  const [y, m] = asOf.split('-').map(Number)
  const fyStart = m >= 4 ? y : y - 1 // the financial year asOf is in starts in April of fyStart
  const months: string[] = []
  for (let yy = y, mm = m; yy > fyStart - 1 || (yy === fyStart - 1 && mm >= 4); ) {
    months.push(`${yy}-${String(mm).padStart(2, '0')}`)
    mm -= 1
    if (mm === 0) {
      mm = 12
      yy -= 1
    }
  }
  const fy = (start: number) => `${start}-${String((start + 1) % 100).padStart(2, '0')}`
  return {
    months, // newest first, the current month included
    lastMonth: months[1],
    years: [fy(fyStart), fy(fyStart - 1)],
    lastYear: fy(fyStart - 1),
  }
}

const fileUrl = (companyId: number, f: DocumentFile, download = false) =>
  `/api/companies/${companyId}/document-files/${f.id}/content${download ? '?download=1' : ''}`

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} bytes`
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

function uploadedOn(iso: string): string {
  const t = new Date(iso)
  const time = t.toLocaleTimeString('en-IN', { hour: 'numeric', minute: '2-digit', hour12: true })
  const day = `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`
  return `${formatDate(day)}, ${time}`
}

// The document list is worked out by the server from the answers and the company's details.
// Each needed document can hold uploaded files; monthly and yearly ones per month or year.
export function DocumentsList({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['documents', companyId], queryFn: () => api.documents(companyId) })
  const files = useQuery({ queryKey: ['document-files', companyId], queryFn: () => api.documentFiles(companyId) })
  // "Today" for the period pickers is the server's date, as on the Forms tab, not this computer's.
  const forms = useQuery({ queryKey: ['forms', companyId], queryFn: () => api.forms(companyId) })
  const [month, setMonth] = useState<string | null>(null)
  const [year, setYear] = useState<string | null>(null)

  if (view.isPending || files.isPending || forms.isPending) return <LoadingRows label="Working out the documents" rows={8} />
  if (view.isError || files.isError || forms.isError) {
    return (
      <ErrorState
        message="Could not load the documents."
        onRetry={() => {
          void view.refetch()
          void files.refetch()
          void forms.refetch()
        }}
      />
    )
  }

  const p = periods(forms.data.asOf)
  const monthShown = month ?? p.lastMonth
  const yearShown = year ?? p.lastYear
  const periodOf = (g: DocumentResult['group']) => (g === 'monthly' ? monthShown : g === 'yearly' ? yearShown : '')
  const filesOf = (d: DocumentResult) => files.data.filter((f) => f.code === d.code && f.period === periodOf(d.group))

  const needed = view.data.documents.filter((d) => d.status === 'applies')
  const undecided = view.data.documents.filter((d) => d.status === 'cannot_decide')
  const uploaded = needed.filter((d) => filesOf(d).length > 0).length

  return (
    <div className="grid gap-4">
      <p className="text-[13px] text-muted-foreground" data-testid="documents-summary">
        {needed.length} documents to collect, {undecided.length} cannot be decided yet, {view.data.notNeeded} not needed.
      </p>
      {needed.length > 0 && (
        <div className="grid gap-1.5" data-testid="documents-uploaded">
          <p className="text-sm">
            <span className="font-semibold tabular-nums">
              {uploaded} of {needed.length}
            </span>{' '}
            uploaded <span className="text-muted-foreground">(monthly and yearly documents for the month and year chosen below)</span>
          </p>
          <div className="h-1.5 overflow-hidden rounded-full bg-muted ring-1 ring-border ring-inset" aria-hidden="true">
            <div className="h-full bg-primary" style={{ width: `${(uploaded / needed.length) * 100}%` }} />
          </div>
        </div>
      )}

      {undecided.length > 0 && (
        <section className="rounded-lg border border-backlog-line bg-backlog-soft px-4 py-3 text-[13px]" data-testid="documents-undecided">
          <h2 className="flex items-center gap-2 font-semibold">
            <TriangleAlert className="size-4 text-backlog" aria-hidden="true" />
            Cannot decide yet
            <span className="font-normal text-muted-foreground">{undecided.length}</span>
          </h2>
          <ul className="mt-2 grid gap-1 pl-6">
            {undecided.map((d) => (
              <li key={d.code}>
                <span className="font-semibold">{d.name}</span>: {d.waitingFor.join('; ')}
              </li>
            ))}
          </ul>
        </section>
      )}

      {needed.length === 0 && undecided.length === 0 && (
        <div className="rounded-lg border bg-card px-4 py-10 text-center text-muted-foreground">
          No documents are needed yet. Answer the onboarding questions first.
        </div>
      )}

      {groups.map((g) => {
        const docs = needed.filter((d) => d.group === g.key)
        if (docs.length === 0) return null
        return (
          <section key={g.key} aria-labelledby={`docs-${g.key}`} className="rounded-lg border bg-card">
            <div className="flex flex-wrap items-center gap-3 border-b px-4 py-2">
              <h2 id={`docs-${g.key}`} className="flex items-baseline gap-2 text-sm font-semibold">
                {g.title}
                <span className="font-normal text-muted-foreground tabular-nums">{docs.length}</span>
              </h2>
              {g.key === 'monthly' && (
                <label className="ml-auto flex items-center gap-2 text-[13px] whitespace-nowrap text-muted-foreground">
                  Month
                  <select aria-label="Month" className={`${selectClass} h-8 w-44`} value={monthShown} onChange={(e) => setMonth(e.target.value)}>
                    {p.months.map((m) => (
                      <option key={m} value={m}>
                        {monthLabel(m)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {g.key === 'yearly' && (
                <label className="ml-auto flex items-center gap-2 text-[13px] whitespace-nowrap text-muted-foreground">
                  Financial year
                  <select aria-label="Financial year" className={`${selectClass} h-8 w-32`} value={yearShown} onChange={(e) => setYear(e.target.value)}>
                    {p.years.map((y) => (
                      <option key={y} value={y}>
                        {y}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </div>
            <ul>
              {docs.map((d) => (
                <DocumentRow key={d.code} companyId={companyId} doc={d} period={periodOf(d.group)} files={filesOf(d)} />
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}

// errorText turns a failed upload into a message for the row.
function errorText(e: unknown): string {
  if (e instanceof FieldErrors) return Object.values(e.errors).join(' ')
  if (e instanceof ApiError && e.status === 0) return 'Could not reach the server. Check that it is running, then try again.'
  if (e instanceof ApiError && e.status === 404) return 'This file is no longer there. Reload the page.'
  return 'Could not upload the file. Try again.'
}

function DocumentRow({ companyId, doc, period, files }: { companyId: number; doc: DocumentResult; period: string; files: DocumentFile[] }) {
  const queryClient = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [target, setTarget] = useState<DocumentFile | null>(null) // the file being replaced, or null for a new one
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<DocumentFile | null>(null)

  const refresh = () => queryClient.invalidateQueries({ queryKey: ['document-files', companyId] })
  const send = async (file: File) => {
    setError('')
    if (file.size > maxSize) return setError('The file is larger than 25 MB.')
    if (file.size === 0) return setError('The file is empty.')
    const path = target
      ? `/companies/${companyId}/document-files/${target.id}/replace`
      : `/companies/${companyId}/document-files?code=${encodeURIComponent(doc.code)}${period ? `&period=${period}` : ''}`
    setProgress(0)
    try {
      await sendFile(path, file, setProgress)
      await refresh()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setProgress(null)
    }
  }
  const pick = (replacing: DocumentFile | null) => {
    setTarget(replacing)
    input.current?.click()
  }

  return (
    <li className="border-b px-4 py-2 last:border-b-0" data-testid={`doc-${doc.code}`}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <FileText className="size-4 text-muted-foreground" aria-hidden="true" />
        <span>{doc.name}</span>
        {doc.notInTally && <span className="text-xs text-muted-foreground">(the books are not in Tally)</span>}
        <span className="ml-auto flex items-center gap-2">
          {doc.needsCaCheck && <CaCheckBadge />}
          <Button type="button" variant="outline" size="sm" className="h-7" disabled={progress !== null} onClick={() => pick(null)}
            aria-label={`Upload ${doc.name}`}>
            <Upload className="size-3.5" aria-hidden="true" /> Upload
          </Button>
        </span>
        <input
          ref={input}
          type="file"
          accept={accept}
          className="hidden"
          aria-label={`File for ${doc.name}`}
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = '' // the same file can be picked again
            if (file) void send(file)
          }}
        />
      </div>

      {files.length > 0 && (
        <ul className="mt-1.5 grid gap-1 pl-7">
          {files.map((f) => (
            <li key={f.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md bg-muted px-2.5 py-1.5 text-[13px]" data-testid="document-file">
              <span className="font-medium break-all">{f.name}</span>
              <span className="text-muted-foreground">
                {formatSize(f.size)} · {f.uploadedBy}, {uploadedOn(f.uploadedAt)}
              </span>
              <span className="ml-auto flex items-center gap-1">
                {viewable.has(f.type) ? (
                  <a className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-primary hover:bg-card" href={fileUrl(companyId, f)}
                    target="_blank" rel="noopener noreferrer">
                    <Eye className="size-3.5" aria-hidden="true" /> View
                  </a>
                ) : (
                  <a className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-primary hover:bg-card" href={fileUrl(companyId, f, true)} download>
                    <Download className="size-3.5" aria-hidden="true" /> Download
                  </a>
                )}
                <Button type="button" variant="ghost" size="sm" className="h-7" disabled={progress !== null} onClick={() => pick(f)}>
                  <RefreshCw className="size-3.5" aria-hidden="true" /> Replace
                </Button>
                <Button type="button" variant="ghost" size="sm" className="h-7 text-destructive hover:text-destructive" onClick={() => setRemoving(f)}>
                  <Trash2 className="size-3.5" aria-hidden="true" /> Remove
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}

      {progress !== null && (
        <div className="mt-1.5 flex items-center gap-2 pl-7 text-xs text-muted-foreground" role="status">
          <div
            role="progressbar"
            aria-label={`Uploading ${doc.name}`}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={progress}
            className="h-1.5 w-48 overflow-hidden rounded-full bg-muted ring-1 ring-border ring-inset"
          >
            <div className="h-full bg-primary transition-[width]" style={{ width: `${progress}%` }} />
          </div>
          {progress < 100 ? `Uploading… ${progress}%` : 'Checking the file…'}
        </div>
      )}
      {error && (
        <p role="alert" className="mt-1 pl-7 text-xs text-destructive">
          {error}
        </p>
      )}

      <RemoveDialog companyId={companyId} file={removing} onClose={() => setRemoving(null)} onRemoved={refresh} />
    </li>
  )
}

function RemoveDialog({ companyId, file, onClose, onRemoved }: {
  companyId: number
  file: DocumentFile | null
  onClose: () => void
  onRemoved: () => Promise<void>
}) {
  const remove = useMutation({
    mutationFn: (f: DocumentFile) => api.removeDocumentFile(companyId, f.id),
    onSuccess: async () => {
      await onRemoved()
      onClose()
    },
  })
  return (
    <Dialog open={file !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Remove this file?</DialogTitle>
          <DialogDescription>
            {file?.name} will no longer be listed. The file is kept in the company's history.
          </DialogDescription>
        </DialogHeader>
        {remove.isError && <p role="alert" className="text-sm text-destructive">Could not remove the file. Try again.</p>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" variant="destructive" disabled={remove.isPending} onClick={() => file && remove.mutate(file)}>
            Remove
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
