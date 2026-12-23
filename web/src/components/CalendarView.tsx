import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, ChevronRight, ShieldQuestion, TriangleAlert } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { CaCheckBadge, StatusBadge, statusStyle } from '@/components/StatusBadge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { type CalendarEntry, type CalendarView as View, FieldErrors, api } from '@/lib/api'
import { dayMonth, daysBetween, formatDate, monthKey, monthLabel, monthName, monthYear } from '@/lib/dates'

type Status = CalendarEntry['status']
const statuses: Status[] = ['overdue', 'backlog', 'upcoming', 'filed']

// The calendar is worked out by the server from the forms that apply and the due-date rules.
// Everything here is presentation: counts, groups and "days late" come from that data and its
// "as of" date, never from the computer's clock.
export function CalendarView({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['calendar', companyId], queryFn: () => api.calendar(companyId) })

  if (view.isPending) return <CalendarSkeleton />
  if (view.isError) {
    return (
      <div role="alert" className="rounded-lg border bg-card p-4">
        <p className="text-destructive">Could not work out the calendar.</p>
        <p className="mt-1 text-muted-foreground">Check that the server is running, then try again.</p>
        <Button variant="outline" size="sm" className="mt-3" onClick={() => view.refetch()}>
          Try again
        </Button>
      </div>
    )
  }
  return <Calendar companyId={companyId} v={view.data} />
}

function Calendar({ companyId, v }: { companyId: number; v: View }) {
  const [show, setShow] = useState<'open' | 'all'>('open')
  const [status, setStatus] = useState<Status | null>(null)
  const [form, setForm] = useState('')
  const [gstin, setGstin] = useState('')
  const [backlogOpen, setBacklogOpen] = useState(false)
  const [undecidedOpen, setUndecidedOpen] = useState(false)
  const [recording, setRecording] = useState<CalendarEntry | null>(null)

  const onboardMonth = monthKey(v.onboardedOn)
  const fyEnd = `${Number(v.financialYear.slice(3, 7)) + 1}-03`
  const count = (s: Status) => v.entries.filter((e) => e.status === s).length
  const forms = useMemo(() => [...new Set(v.entries.map((e) => e.form))].sort(), [v.entries])
  const gstins = useMemo(() => [...new Set(v.entries.map((e) => e.scope).filter(Boolean))].sort(), [v.entries])

  // A tile filters the table to its status; Backlog also opens the folded backlog row.
  const pickTile = (s: Status) => {
    const next = status === s ? null : s
    setStatus(next)
    if (next === 'filed') setShow('all')
    if (next === 'backlog') setBacklogOpen(true)
  }

  const rows = v.entries.filter(
    (e) =>
      (status ? e.status === status : show === 'all' || e.status !== 'filed') &&
      (!form || e.form === form) &&
      (!gstin || e.scope === gstin),
  )
  const backlog = rows.filter((e) => e.status === 'backlog')
  const months = new Map<string, CalendarEntry[]>()
  for (const e of rows.filter((r) => r.status !== 'backlog')) {
    const k = monthKey(e.dueDate)
    months.set(k, [...(months.get(k) ?? []), e])
  }
  const backlogRange =
    backlog.length > 0
      ? `${monthName(monthKey(backlog[0].dueDate))} to ${monthLabel(monthKey(backlog[backlog.length - 1].dueDate))}`
      : ''
  const filtered = status !== null || form !== '' || gstin !== ''

  const tileNote: Record<Status, string> = {
    overdue: `since ${dayMonth(`${onboardMonth}-01`)}`,
    backlog: `before ${monthYear(onboardMonth)}`,
    upcoming: `to ${monthYear(fyEnd)}`,
    filed: 'this year',
  }

  return (
    <div className="grid gap-3">
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4" data-testid="calendar-summary">
        {statuses.map((s) => {
          const st = statusStyle[s]
          return (
            <button
              key={s}
              type="button"
              aria-pressed={status === s}
              onClick={() => pickTile(s)}
              data-testid={`tile-${s}`}
              className={`flex items-center gap-3 rounded-lg border bg-card px-3.5 py-2.5 text-left hover:border-input ${
                status === s ? 'border-primary ring-1 ring-primary' : ''
              }`}
            >
              <span className={`grid size-8 flex-none place-items-center rounded-md ${st.tile}`}>
                <st.icon className="size-[17px]" aria-hidden="true" />
              </span>
              <span>
                <span className="block text-[13px]">{st.label}</span>
                <strong className="block text-xl leading-tight font-semibold tabular-nums">{count(s)}</strong>
              </span>
              <span className="ml-auto self-end text-xs text-muted-foreground">{tileNote[s]}</span>
            </button>
          )
        })}
      </div>

      {v.undecided.length > 0 && (
        <section className="rounded-lg border border-backlog-line bg-backlog-soft px-3.5 py-2 text-[13px]" data-testid="calendar-undecided">
          <div className="flex items-center gap-2.5">
            <TriangleAlert className="size-4 flex-none text-backlog" aria-hidden="true" />
            <span>
              <b className="font-semibold">Due dates not known yet</b> for {v.undecided.length} forms, including{' '}
              {joinNames(v.undecided.slice(0, 3).map((u) => u.form))}
            </span>
            <button
              type="button"
              aria-expanded={undecidedOpen}
              onClick={() => setUndecidedOpen(!undecidedOpen)}
              className="ml-auto font-semibold whitespace-nowrap text-backlog"
            >
              {undecidedOpen ? 'Hide' : `Show all ${v.undecided.length}`}
            </button>
          </div>
          {undecidedOpen && (
            <ul className="mt-2 grid gap-1 border-t border-backlog-line pt-2 pl-6">
              {v.undecided.map((u) => (
                <li key={u.formCode + u.scope}>
                  <span className="font-medium">{u.form}</span>
                  {u.scope && <span className="text-muted-foreground"> ({u.scope})</span>}: {u.waitingFor.join('; ')}
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      {v.ongoing.length > 0 && (
        <p className="text-[13px]">
          <span className="font-medium">Ongoing:</span> {v.ongoing.join('; ')}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-2.5">
        <div className="flex overflow-hidden rounded-md border bg-card" role="group" aria-label="Show">
          {(['open', 'all'] as const).map((k) => (
            <button
              key={k}
              type="button"
              aria-pressed={show === k && status === null}
              onClick={() => {
                setShow(k)
                setStatus(null)
              }}
              className={`px-3 py-1.5 text-[13px] ${show === k && status === null ? 'bg-accent font-semibold text-accent-foreground' : 'text-muted-foreground'}`}
            >
              {k === 'open' ? 'Not yet filed' : 'All'}
            </button>
          ))}
        </div>
        <Picker label="All forms" value={form} options={forms} onChange={setForm} />
        {gstins.length > 0 && <Picker label="All GSTINs" value={gstin} options={gstins} onChange={setGstin} />}
        <span className="ml-auto text-[13px] text-muted-foreground">
          {v.financialYear}, as of {formatDate(v.asOf)}
        </span>
      </div>

      <div className="overflow-x-auto rounded-lg border bg-card">
        <table className="w-full border-collapse tabular-nums">
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th className="px-3 py-2 font-medium">Due</th>
              <th className="px-3 py-2 font-medium">Form</th>
              <th className="px-3 py-2 font-medium max-xl:hidden">GSTIN</th>
              <th className="px-3 py-2 font-medium">Period</th>
              <th className="px-3 py-2 font-medium">Status</th>
              <th className="px-3 py-2 font-medium max-xl:hidden">Rule</th>
              <th className="px-3 py-2 text-right font-medium">Filing</th>
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 && (
              <tr>
                <td colSpan={7} className="px-3 py-8 text-center text-muted-foreground">
                  {filtered ? (
                    <>
                      No returns match these filters.{' '}
                      <button
                        type="button"
                        className="font-medium text-primary underline"
                        onClick={() => {
                          setStatus(null)
                          setForm('')
                          setGstin('')
                        }}
                      >
                        Clear filters
                      </button>
                    </>
                  ) : v.entries.length === 0 ? (
                    'Nothing is due yet. Answer the onboarding questions to see which forms apply.'
                  ) : (
                    'Every return due this year is recorded as filed.'
                  )}
                </td>
              </tr>
            )}
            {backlog.length > 0 && (
              <GroupRow
                open={backlogOpen}
                onToggle={() => setBacklogOpen(!backlogOpen)}
                title={`Backlog, ${backlogRange}`}
                note={`${backlog.length} returns due before onboarding`}
              />
            )}
            {backlogOpen && backlog.map((e) => <Row key={rowKey(e)} e={e} asOf={v.asOf} onRecord={setRecording} />)}
            {[...months].map(([k, es]) => (
              <Fragment key={k}>
                <GroupRow open title={monthLabel(k)} note={`${es.length} ${es.length === 1 ? 'return' : 'returns'}`} />
                {es.map((e) => (
                  <Row key={rowKey(e)} e={e} asOf={v.asOf} onRecord={setRecording} />
                ))}
              </Fragment>
            ))}
          </tbody>
        </table>
      </div>

      <RecordFiling companyId={companyId} entry={recording} today={v.asOf} onClose={() => setRecording(null)} />
    </div>
  )
}

const rowKey = (e: CalendarEntry) => e.formCode + e.scope + e.periodStart

function joinNames(names: string[]): string {
  return names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

// FormName shows "Form 140 (old 26Q)" with the old number muted.
function FormName({ form }: { form: string }) {
  const i = form.indexOf(' (old ')
  if (i < 0) return <b className="font-semibold">{form}</b>
  return (
    <>
      <b className="font-semibold">{form.slice(0, i)}</b>
      <span className="text-muted-foreground">{form.slice(i)}</span>
    </>
  )
}

function GroupRow({ open, onToggle, title, note }: { open: boolean; onToggle?: () => void; title: string; note: string }) {
  const Icon = open ? ChevronDown : ChevronRight
  const content = (
    <>
      <Icon className="size-[15px]" aria-hidden="true" />
      <b className="font-semibold">{title}</b>
      <span className="text-muted-foreground">{note}</span>
    </>
  )
  return (
    <tr className="border-b bg-muted">
      <td colSpan={7} className="p-0">
        {onToggle ? (
          <button type="button" aria-expanded={open} onClick={onToggle} className="flex w-full items-center gap-2 px-3 py-1.5 text-[13px]">
            {content}
          </button>
        ) : (
          <div className="flex items-center gap-2 px-3 py-1.5 text-[13px]">{content}</div>
        )}
      </td>
    </tr>
  )
}

function Row({ e, asOf, onRecord }: { e: CalendarEntry; asOf: string; onRecord: (e: CalendarEntry) => void }) {
  const days = daysBetween(asOf, e.dueDate)
  let when = ''
  if (e.status === 'upcoming') when = days === 0 ? 'due today' : `in ${days} ${days === 1 ? 'day' : 'days'}`
  if (e.status === 'overdue' || e.status === 'backlog') when = `${-days} ${days === -1 ? 'day' : 'days'} late`
  return (
    <tr className="border-b text-[13px] last:border-b-0" data-testid={`due-${e.formCode}-${e.scope}-${e.periodStart}`}>
      <td className="px-3 py-1 whitespace-nowrap">
        <b className="inline-block w-[92px] font-semibold">{formatDate(e.dueDate)}</b>
        <span className={`text-xs ${e.status === 'upcoming' ? 'text-muted-foreground' : statusStyle[e.status].text}`}>{when}</span>
        {e.extended && <span className="ml-1.5 text-xs text-muted-foreground">extended</span>}
      </td>
      <td className="px-3 py-1 whitespace-nowrap">
        <FormName form={e.form} />
        {/* Narrow screens: the rule badge becomes an icon here, freeing room for Filing. */}
        {e.needsCaCheck && (
          <span className="ml-1.5 inline-flex align-[-2px] text-muted-foreground xl:hidden" title="needs CA check">
            <ShieldQuestion className="size-[13px]" aria-label="needs CA check" />
          </span>
        )}
        {e.scope && <span className="block text-xs text-muted-foreground xl:hidden">{e.scope}</span>}
      </td>
      <td className="px-3 py-1 text-[12.5px] whitespace-nowrap text-muted-foreground max-xl:hidden">{e.scope}</td>
      <td className="px-3 py-1 whitespace-nowrap">{e.period}</td>
      <td className="px-3 py-1">
        <StatusBadge status={e.status} />
      </td>
      <td className="px-3 py-1 max-xl:hidden">{e.needsCaCheck && <CaCheckBadge />}</td>
      <td className="px-3 py-1 text-right whitespace-nowrap">
        {e.status === 'filed' ? (
          <span className="text-xs text-muted-foreground">
            {e.ackNo}, {e.filedOn && formatDate(e.filedOn)}
          </span>
        ) : (
          <Button variant="outline" size="sm" className="h-7 px-2.5 text-[12.5px]" onClick={() => onRecord(e)}>
            Record filing
          </Button>
        )}
      </td>
    </tr>
  )
}

function Picker({ label, value, options, onChange }: { label: string; value: string; options: string[]; onChange: (v: string) => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5 text-[13px]">
          {value || label}
          <ChevronDown className="size-3.5" aria-hidden="true" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 overflow-y-auto">
        <DropdownMenuRadioGroup value={value} onValueChange={onChange}>
          <DropdownMenuRadioItem value="">{label}</DropdownMenuRadioItem>
          {options.map((o) => (
            <DropdownMenuRadioItem key={o} value={o}>
              {o}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// RecordFiling is the side panel for recording a return as filed.
function RecordFiling({ companyId, entry, today, onClose }: { companyId: number; entry: CalendarEntry | null; today: string; onClose: () => void }) {
  return (
    <Sheet open={entry !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full gap-0 sm:max-w-[400px]">
        {entry && <FilingForm key={rowKey(entry)} companyId={companyId} entry={entry} today={today} onDone={onClose} />}
      </SheetContent>
    </Sheet>
  )
}

function FilingForm({ companyId, entry, today, onDone }: { companyId: number; entry: CalendarEntry; today: string; onDone: () => void }) {
  const queryClient = useQueryClient()
  const [ackNo, setAckNo] = useState('')
  const [filedOn, setFiledOn] = useState(today)
  const record = useMutation({
    mutationFn: () =>
      api.recordFiling(companyId, { formCode: entry.formCode, scope: entry.scope, periodStart: entry.periodStart, ackNo, filedOn }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['calendar', companyId] })
      onDone()
    },
  })
  const errors = record.error instanceof FieldErrors ? record.error.errors : {}
  const other = record.error && !(record.error instanceof FieldErrors) ? 'Could not save. Check the connection and try again.' : null
  const general = Object.entries(errors).filter(([k]) => k !== 'ackNo' && k !== 'filedOn').map(([, m]) => m)

  return (
    <form
      className="flex h-full flex-col"
      onSubmit={(ev) => {
        ev.preventDefault()
        record.mutate()
      }}
    >
      <SheetHeader className="border-b px-[22px] pt-[18px] pb-3.5">
        <SheetTitle className="text-[17px] font-semibold">Record filing</SheetTitle>
        <SheetDescription className="sr-only">Record the acknowledgement number and date of this return.</SheetDescription>
      </SheetHeader>
      <div className="flex-1 px-[22px] py-[18px]">
        <dl className="mb-5 grid grid-cols-[92px_1fr] gap-x-3 gap-y-2 border-b pb-5">
          <dt className="text-muted-foreground">Form</dt>
          <dd><FormName form={entry.form} /></dd>
          <dt className="text-muted-foreground">Period</dt>
          <dd>{entry.period}</dd>
          {entry.scope && (
            <>
              <dt className="text-muted-foreground">GSTIN</dt>
              <dd>{entry.scope}</dd>
            </>
          )}
          <dt className="text-muted-foreground">Due</dt>
          <dd className="tabular-nums">{formatDate(entry.dueDate)}</dd>
          <dt className="text-muted-foreground">Status</dt>
          <dd><StatusBadge status={entry.status} /></dd>
        </dl>
        <div className="grid gap-1.5">
          <Label htmlFor="ack-no">Acknowledgement number</Label>
          <Input id="ack-no" autoFocus value={ackNo} onChange={(ev) => setAckNo(ev.target.value)} aria-invalid={!!errors.ackNo} />
          {errors.ackNo && <p className="text-xs text-destructive">{errors.ackNo}</p>}
        </div>
        <div className="mt-4 grid gap-1.5">
          <Label htmlFor="filed-on">Filed on</Label>
          <Input id="filed-on" type="date" max={today} value={filedOn} onChange={(ev) => setFiledOn(ev.target.value)} aria-invalid={!!errors.filedOn} />
          {errors.filedOn && <p className="text-xs text-destructive">{errors.filedOn}</p>}
        </div>
        {[...general, ...(other ? [other] : [])].map((m) => (
          <p key={m} role="alert" className="mt-3 text-[13px] text-destructive">
            {m}
          </p>
        ))}
      </div>
      <SheetFooter className="flex-row justify-end gap-2.5 border-t px-[22px] py-3.5">
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={record.isPending}>
          Save
        </Button>
      </SheetFooter>
    </form>
  )
}

function CalendarSkeleton() {
  return (
    <div className="grid gap-3" aria-busy="true" aria-label="Loading the calendar">
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        {statuses.map((s) => (
          <Skeleton key={s} className="h-[58px] rounded-lg" />
        ))}
      </div>
      <Skeleton className="h-9 rounded-lg" />
      <div className="grid gap-px overflow-hidden rounded-lg border bg-card">
        {Array.from({ length: 8 }, (_, i) => (
          <Skeleton key={i} className="m-2 h-5 rounded" />
        ))}
      </div>
    </div>
  )
}
