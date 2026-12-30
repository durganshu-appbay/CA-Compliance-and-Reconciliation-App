import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { DateInput } from '@/components/DateInput'
import { ErrorState, LoadingRows } from '@/components/States'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import {
  type ComplianceImpact,
  type ComplianceItem,
  type ComplianceProposal,
  type ComplianceStatus,
  type ComplianceVersion,
  FieldErrors,
  api,
} from '@/lib/api'
import { formatDate } from '@/lib/dates'
import { formatRupees, parsePaise } from '@/lib/money'
import { formatPercent, parsePercent } from '@/lib/percent'

const groups: { key: ComplianceItem['group']; title: string }[] = [
  { key: 'due_date', title: 'Due dates' },
  { key: 'threshold', title: 'Thresholds' },
  { key: 'interest', title: 'Interest rates' },
  { key: 'tds_rate', title: 'TDS rates' },
  { key: 'payroll', title: 'EPF and ESI' },
  { key: 'qrmp', title: 'GSTR-3B under QRMP, by state' },
  { key: 'form_numbers', title: 'Form numbers' },
]

const statusText: Record<ComplianceStatus, string> = {
  confirmed: 'Confirmed',
  needs_ca_check: 'Needs CA check',
  not_entered: 'Not entered',
}

function errorText(e: unknown): string {
  if (e instanceof FieldErrors) return Object.entries(e.errors).map(([k, m]) => `${k}: ${m}`).join('; ')
  return e instanceof Error ? e.message : 'Something went wrong.'
}

/** describeParams says a due-date rule's parameters in words. */
function describeParams(p: Record<string, unknown>): string {
  if (p.state_day) return 'Day by state (see the QRMP values)'
  if (typeof p.days === 'number') return `${p.days} days after the AGM`
  if (Array.isArray(p.dates)) {
    const dates = (p.dates as string[]).map((d) => d.split('-').reverse().join('-')).join(', ')
    return `${dates} (${p.anchor === 'end' ? 'after the period ends' : 'from the period start'})`
  }
  if (typeof p.day === 'number') {
    let s = `Day ${p.day} of the next month`
    if (typeof p.march_day === 'number') s += ` (day ${p.march_day} for March)`
    if (p.not_quarter_end) s += ', not for the last month of a quarter'
    return s
  }
  return JSON.stringify(p)
}

/** valueText shows a version's value by its item's unit. */
function valueText(unit: ComplianceItem['unit'], v: ComplianceVersion): string {
  if (v.status === 'not_entered') return 'Not entered'
  if (v.amount !== null) {
    switch (unit) {
      case 'paise':
        return formatRupees(v.amount)
      case 'bp':
        return formatPercent(v.amount)
      case 'bp_per_month':
        return `${formatPercent(v.amount)} a month`
      case 'bp_per_year':
        return `${formatPercent(v.amount)} a year`
      case 'day_of_month':
        return `Day ${v.amount}`
      default:
        return String(v.amount)
    }
  }
  if (unit === 'date' && typeof v.params?.date === 'string') return formatDate(v.params.date)
  return v.params ? describeParams(v.params) : ''
}

function StatusBadge({ status }: { status: ComplianceStatus }) {
  const variant = status === 'confirmed' ? 'secondary' : status === 'not_entered' ? 'destructive' : 'outline'
  return <Badge variant={variant}>{statusText[status]}</Badge>
}

type Filter = 'all' | 'not_entered' | 'needs_ca_check'

// ComplianceValuesPage lists every value the calculations use (Settings): due dates, thresholds,
// rates and ceilings, each with its dated versions, source and status. A CA or manager adds a new
// version; only a CA confirms one. The server enforces both.
export function ComplianceValuesPage() {
  const values = useQuery({ queryKey: ['compliance-values'], queryFn: api.complianceValues })
  const me = useQuery({ queryKey: ['me'], queryFn: api.me })
  const [filter, setFilter] = useState<Filter>('all')
  const [search, setSearch] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  if (values.isPending) return <div className="p-6"><LoadingRows label="Loading the compliance values" /></div>
  if (values.isError) return <div className="p-6"><ErrorState message={errorText(values.error)} onRetry={() => values.refetch()} /></div>
  const role = me.data?.role
  const items = values.data.filter(
    (i) => (filter === 'all' || i.current.status === filter) && i.description.toLowerCase().includes(search.trim().toLowerCase()),
  )
  const count = (s: ComplianceStatus) => values.data.filter((i) => i.current.status === s).length
  const item = values.data.find((i) => i.id === open)
  return (
    <div className="grid gap-4 p-6">
      <div>
        <h1 className="text-[19px] font-semibold">Compliance values</h1>
        <p className="mt-1 max-w-3xl text-[13px] text-muted-foreground">
          Due dates, thresholds and rates the calculations use, in force today. A change is a new dated version: earlier
          versions stay, and a value for your firm does not change other firms. Values that are not confirmed are used but
          marked "needs CA check"; a value that is not entered is never guessed.
          {role === 'trainee' || role === 'admin' ? ' Only a CA or manager can change a value.' : ''}
          {role === 'manager' ? ' Only a CA can confirm a value.' : ''}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Show">
        {(['all', 'not_entered', 'needs_ca_check'] as Filter[]).map((f) => (
          <Button key={f} type="button" size="sm" variant={filter === f ? 'default' : 'outline'} onClick={() => setFilter(f)}>
            {f === 'all' ? `All (${values.data.length})` : `${statusText[f]} (${count(f)})`}
          </Button>
        ))}
        <Input
          aria-label="Search"
          placeholder="Search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="ml-auto w-56"
        />
      </div>
      {groups.map((g) => {
        const rows = items.filter((i) => i.group === g.key)
        if (rows.length === 0) return null
        return (
          <section key={g.key} aria-label={g.title}>
            <h2 className="mb-2 font-semibold">{g.title}</h2>
            <div className="rounded-md border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Value</TableHead>
                    <TableHead>In force today</TableHead>
                    <TableHead>From</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Source</TableHead>
                    <TableHead />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rows.map((i) => (
                    <TableRow key={i.id}>
                      <TableCell className="max-w-[360px] whitespace-normal">{i.description}</TableCell>
                      <TableCell className={i.current.status === 'not_entered' ? 'bg-caution-soft font-medium' : ''}>
                        {valueText(i.unit, i.current)}
                      </TableCell>
                      <TableCell>{i.current.from ? formatDate(i.current.from) : '—'}</TableCell>
                      <TableCell><StatusBadge status={i.current.status} /></TableCell>
                      <TableCell className="max-w-[280px] whitespace-normal text-[13px] text-muted-foreground">
                        {i.current.source}
                        {i.current.note && <div className="mt-0.5">{i.current.note}</div>}
                      </TableCell>
                      <TableCell>
                        <Button type="button" size="sm" variant="outline" onClick={() => setOpen(i.id)}>
                          Open
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </section>
        )
      })}
      {items.length === 0 && <p className="text-muted-foreground">No values match.</p>}
      {item && <ValueDialog item={item} role={role} onClose={() => setOpen(null)} />}
    </div>
  )
}

function ValueDialog({ item, role, onClose }: { item: ComplianceItem; role?: string; onClose: () => void }) {
  const queryClient = useQueryClient()
  const confirm = useMutation({
    mutationFn: api.confirmComplianceValue,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['compliance-values'] }),
  })
  const canPropose = role === 'ca' || role === 'manager'
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{item.description}</DialogTitle>
          <DialogDescription>Every version, newest last. The one in force on a date is used for that date.</DialogDescription>
        </DialogHeader>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Value</TableHead>
              <TableHead>From</TableHead>
              <TableHead>To</TableHead>
              <TableHead>Source</TableHead>
              <TableHead>Added</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {item.history.map((v) => (
              <TableRow key={v.id}>
                <TableCell>{valueText(item.unit, v)}</TableCell>
                <TableCell>{v.from ? formatDate(v.from) : 'From the start'}</TableCell>
                <TableCell>{v.to ? formatDate(v.to) : '—'}</TableCell>
                <TableCell className="max-w-[220px] whitespace-normal text-[13px]">
                  {v.source}
                  {v.note && <div className="text-muted-foreground">{v.note}</div>}
                </TableCell>
                <TableCell className="text-[13px]">
                  {v.firmOwn ? `${v.addedBy}, ${formatDate(v.addedAt.slice(0, 10))}` : 'Shipped with the app'}
                </TableCell>
                <TableCell>
                  <StatusBadge status={v.status} />
                  {v.confirmedBy && v.confirmedAt && (
                    <div className="text-[12px] text-muted-foreground">
                      {v.confirmedBy}, {formatDate(v.confirmedAt.slice(0, 10))}
                    </div>
                  )}
                  {role === 'ca' && v.status === 'needs_ca_check' && (
                    <Button type="button" size="sm" className="mt-1" disabled={confirm.isPending} onClick={() => confirm.mutate(v.id)}>
                      Confirm
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {confirm.isError && <p role="alert" className="text-destructive">{errorText(confirm.error)}</p>}
        {canPropose && <NewVersion item={item} />}
      </DialogContent>
    </Dialog>
  )
}

function NewVersion({ item }: { item: ComplianceItem }) {
  const queryClient = useQueryClient()
  const current = item.current
  const initial =
    current.amount === null
      ? ''
      : item.unit === 'paise'
        ? formatRupees(current.amount).replace('₹', '')
        : item.unit.startsWith('bp')
          ? formatPercent(current.amount).replace('%', '')
          : String(current.amount)
  const [value, setValue] = useState(item.unit === 'due_rule' ? JSON.stringify(current.params ?? {}) : initial)
  const [date, setDate] = useState(typeof current.params?.date === 'string' ? current.params.date : '')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [source, setSource] = useState('')
  const [note, setNote] = useState('')
  const [impact, setImpact] = useState<ComplianceImpact | null>(null)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState<ComplianceImpact | null>(null)
  // Any edit clears the check: what a change affects is shown again before it is saved.
  const edit = (set: (v: string) => void) => (v: string) => {
    setImpact(null)
    set(v)
  }

  const proposal = (): ComplianceProposal | null => {
    const p: ComplianceProposal = { item: item.id, from, to, source, note }
    switch (item.unit) {
      case 'paise': {
        const v = parsePaise(value)
        if (v === null) return null
        p.amount = v
        break
      }
      case 'bp':
      case 'bp_per_month':
      case 'bp_per_year': {
        const v = parsePercent(value)
        if (v === null) return null
        p.amount = v
        break
      }
      case 'due_rule':
        try {
          p.params = JSON.parse(value) as Record<string, unknown>
        } catch {
          return null
        }
        break
      case 'date':
        p.date = date
        break
      default:
        if (!/^\d+$/.test(value.trim())) return null
        p.amount = Number(value.trim())
    }
    return p
  }
  const check = useMutation({ mutationFn: api.complianceImpact, onSuccess: setImpact, onError: (e) => setError(errorText(e)) })
  const save = useMutation({
    mutationFn: api.proposeComplianceValue,
    onSuccess: (r) => {
      setSaved(r.impact)
      setImpact(null)
      void queryClient.invalidateQueries({ queryKey: ['compliance-values'] })
    },
    onError: (e) => setError(errorText(e)),
  })
  const run = (m: typeof check | typeof save) => {
    setError('')
    const p = proposal()
    if (!p) {
      setError('Enter the value in the form shown under the box.')
      return
    }
    m.mutate(p)
  }
  const hint =
    item.unit === 'paise' ? 'Rupees, such as 1,00,000'
      : item.unit.startsWith('bp') ? 'A percentage, such as 8.33'
        : item.unit === 'due_rule' ? 'The rule, such as {"day": 20}, {"dates": ["07-31"], "anchor": "end"} or {"days": 30}'
          : item.unit === 'day_of_month' ? 'A day of the month, such as 22' : 'A whole number'

  return (
    <form className="grid gap-3 border-t pt-4" onSubmit={(e) => e.preventDefault()} aria-label="New version">
      <h3 className="font-semibold">Add a new version</h3>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <Label htmlFor="cv-value">Value</Label>
          {item.unit === 'date' ? (
            <DateInput id="cv-value" value={date} onChange={edit(setDate)} />
          ) : (
            <Input id="cv-value" value={value} onChange={(e) => edit(setValue)(e.target.value)} />
          )}
          <span className="text-[12px] text-muted-foreground">{item.unit === 'date' ? 'DD-MM-YYYY' : hint}</span>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="cv-source">Source</Label>
          <Input id="cv-source" value={source} onChange={(e) => edit(setSource)(e.target.value)} placeholder="Notification number or link" />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="cv-from">In force from</Label>
          <DateInput id="cv-from" value={from} onChange={edit(setFrom)} />
          <span className="text-[12px] text-muted-foreground">Empty: from the start</span>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="cv-to">In force to</Label>
          <DateInput id="cv-to" value={to} onChange={edit(setTo)} />
          <span className="text-[12px] text-muted-foreground">Empty: no end</span>
        </div>
        <div className="grid gap-1.5 sm:col-span-2">
          <Label htmlFor="cv-note">Note</Label>
          <Input id="cv-note" value={note} onChange={(e) => setNote(e.target.value)} />
        </div>
      </div>
      {error && <p role="alert" className="text-destructive">{error}</p>}
      {impact && <ImpactList impact={impact} title="Saving this will affect:" />}
      {saved && <ImpactList impact={saved} title="Saved. Marked for working out again:" />}
      <DialogFooter>
        <Button type="button" variant="outline" disabled={check.isPending} onClick={() => run(check)}>
          Check what it affects
        </Button>
        <Button type="button" disabled={!impact || save.isPending} onClick={() => run(save)}>
          Save new version
        </Button>
      </DialogFooter>
    </form>
  )
}

function ImpactList({ impact, title }: { impact: ComplianceImpact; title: string }) {
  const listed = [...impact.preparedForms.map((a) => ({ ...a, kind: 'Prepared form' })), ...impact.runs.map((a) => ({ ...a, kind: 'Reconciliation' }))]
  return (
    <div className="rounded-md border bg-muted/40 p-3 text-[13px]" role="status">
      <p className="font-medium">{title}</p>
      {listed.length === 0 ? (
        <p>No prepared forms or reconciliations (filed forms never change).</p>
      ) : (
        <ul className="mt-1 list-disc pl-5">
          {listed.map((a) => (
            <li key={`${a.kind}-${a.id}`}>
              {a.kind} {a.what} {a.gstin} {a.period}, {a.company}: marked "prepare again"
            </li>
          ))}
        </ul>
      )}
      {impact.views.length > 0 && <p className="mt-1">Worked out again when next opened: {impact.views.join(', ')}.</p>}
    </div>
  )
}
