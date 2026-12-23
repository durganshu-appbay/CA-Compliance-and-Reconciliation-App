import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type CalendarEntry, FieldErrors, api } from '@/lib/api'

const statusLabels: Record<CalendarEntry['status'], string> = {
  backlog: 'Backlog',
  overdue: 'Overdue',
  upcoming: 'Upcoming',
  filed: 'Filed',
}
const statusClass: Record<CalendarEntry['status'], string> = {
  backlog: 'text-amber-700',
  overdue: 'text-destructive',
  upcoming: 'text-foreground',
  filed: 'text-muted-foreground',
}

// The calendar is worked out by the server from the forms that apply and the due-date rules.
export function CalendarView({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['calendar', companyId], queryFn: () => api.calendar(companyId) })
  const [show, setShow] = useState<'open' | 'all'>('open')
  if (view.isPending) return <p className="text-muted-foreground">Loading…</p>
  if (view.isError) return <p className="text-destructive">Could not work out the calendar.</p>

  const v = view.data
  const count = (s: CalendarEntry['status']) => v.entries.filter((e) => e.status === s).length
  const entries = show === 'open' ? v.entries.filter((e) => e.status !== 'filed') : v.entries

  return (
    <div className="grid gap-6">
      <p className="text-sm text-muted-foreground" data-testid="calendar-summary">
        {v.financialYear}, as of {v.asOf}. Onboarded on {v.onboardedOn}: returns due before that month are backlog.{' '}
        {count('backlog')} backlog, {count('overdue')} overdue, {count('upcoming')} upcoming, {count('filed')} filed.
      </p>

      {v.undecided.length > 0 && (
        <section className="rounded-md border border-amber-300 bg-amber-50 p-3 text-sm" data-testid="calendar-undecided">
          <h2 className="font-medium">Due dates not known yet</h2>
          <ul className="mt-2 grid gap-1">
            {v.undecided.map((u) => (
              <li key={u.formCode + u.scope}>
                <span className="font-medium">{u.form}</span>
                {u.scope && <span className="text-muted-foreground"> ({u.scope})</span>}: {u.waitingFor.join('; ')}
              </li>
            ))}
          </ul>
        </section>
      )}

      {v.ongoing.length > 0 && (
        <p className="text-sm">
          <span className="font-medium">Ongoing:</span> {v.ongoing.join('; ')}
        </p>
      )}

      <div className="flex gap-2 text-sm">
        <Button variant={show === 'open' ? 'default' : 'outline'} size="sm" onClick={() => setShow('open')}>
          Not yet filed
        </Button>
        <Button variant={show === 'all' ? 'default' : 'outline'} size="sm" onClick={() => setShow('all')}>
          All
        </Button>
      </div>

      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Due</TableHead>
            <TableHead>Form</TableHead>
            <TableHead>GSTIN</TableHead>
            <TableHead>Period</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Filing</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {entries.map((e) => (
            <TableRow key={e.formCode + e.scope + e.periodStart} data-testid={`due-${e.formCode}-${e.scope}-${e.periodStart}`}>
              <TableCell className="align-top whitespace-nowrap">
                {e.dueDate}
                {e.extended && <span className="block text-xs text-muted-foreground">extended</span>}
              </TableCell>
              <TableCell className="align-top">
                {e.form}
                {e.needsCaCheck && <span className="block text-xs text-amber-700">needs CA check</span>}
              </TableCell>
              <TableCell className="align-top">{e.scope}</TableCell>
              <TableCell className="align-top">{e.period}</TableCell>
              <TableCell className={`align-top font-medium ${statusClass[e.status]}`}>{statusLabels[e.status]}</TableCell>
              <TableCell className="align-top">
                {e.status === 'filed' ? (
                  <span className="text-xs">
                    {e.ackNo}, {e.filedOn}
                  </span>
                ) : (
                  <RecordFiling companyId={companyId} entry={e} today={v.asOf} />
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

function RecordFiling({ companyId, entry, today }: { companyId: number; entry: CalendarEntry; today: string }) {
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [ackNo, setAckNo] = useState('')
  const [filedOn, setFiledOn] = useState(today)
  const record = useMutation({
    mutationFn: () =>
      api.recordFiling(companyId, { formCode: entry.formCode, scope: entry.scope, periodStart: entry.periodStart, ackNo, filedOn }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['calendar', companyId] }),
  })
  if (!open) {
    return (
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        Record filing
      </Button>
    )
  }
  const errors = record.error instanceof FieldErrors ? Object.values(record.error.errors) : record.error ? ['Could not save.'] : []
  return (
    <form
      className="grid gap-1"
      onSubmit={(ev) => {
        ev.preventDefault()
        record.mutate()
      }}
    >
      <Input aria-label="Acknowledgement number" placeholder="Acknowledgement number" value={ackNo} onChange={(ev) => setAckNo(ev.target.value)} />
      <Input aria-label="Filed on" type="date" max={today} value={filedOn} onChange={(ev) => setFiledOn(ev.target.value)} />
      <Button type="submit" size="sm" disabled={record.isPending}>
        Save
      </Button>
      {errors.map((m) => (
        <p key={m} className="text-xs text-destructive">
          {m}
        </p>
      ))}
    </form>
  )
}
