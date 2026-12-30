import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Panel, ErrorState, LoadingRows } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type SyncInfo, type TallyStatus, api } from '@/lib/api'
import { formatDate, monthLabel } from '@/lib/dates'
import { formatRupees } from '@/lib/money'

const selectClass = 'h-9 rounded-md border border-input bg-card px-3 text-sm'

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

// drCr shows a balance as Tally does: debit (negative) as "Dr", credit as "Cr".
function drCr(paise: number): string {
  if (paise === 0) return '—'
  return paise < 0 ? `${formatRupees(-paise)} Dr` : `${formatRupees(paise)} Cr`
}

const day = (iso: string) => formatDate(iso.slice(0, 10))

// lastDay is the last date of a "YYYY-MM" month as "YYYY-MM-DD", worked out from the calendar.
function lastDay(month: string): string {
  const [y, m] = month.split('-').map(Number)
  const days = [31, y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0) ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][m - 1]
  return `${month}-${days}`
}

// fyMonths lists the months of a financial year such as "2026-27": "2026-04" ... "2027-03".
function fyMonths(fy: string): string[] {
  const start = Number(fy.slice(0, 4))
  return Array.from({ length: 12 }, (_, i) => {
    const m = ((i + 3) % 12) + 1
    return `${i < 9 ? start : start + 1}-${String(m).padStart(2, '0')}`
  })
}

// BooksPanel is the Books tab: the link to Tally, syncs, and what the synced books hold.
export function BooksPanel({ companyId }: { companyId: number }) {
  const status = useQuery({ queryKey: ['tally', companyId], queryFn: () => api.tallyStatus(companyId) })
  if (status.isPending) return <LoadingRows label="Loading the books" />
  if (status.isError) return <ErrorState message="Could not load the books." onRetry={() => status.refetch()} />
  if (!status.data.link) return <LinkTally companyId={companyId} />
  return <Books companyId={companyId} status={status.data} />
}

function LinkTally({ companyId }: { companyId: number }) {
  const queryClient = useQueryClient()
  const [chosen, setChosen] = useState('')
  const open = useMutation({ mutationFn: () => api.tallyCompanies(companyId) })
  const link = useMutation({
    mutationFn: () => api.tallyLink(companyId, chosen),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['tally', companyId] }),
  })
  return (
    <Panel title="Connect to Tally">
      <div className="grid max-w-2xl gap-3">
        <p className="text-muted-foreground">
          Open TallyPrime on this computer or the office network with this company loaded, then find it here. The
          company is linked once; every sync checks that Tally has the same company open.
        </p>
        <div>
          <Button variant="outline" disabled={open.isPending} onClick={() => open.mutate()}>
            {open.isPending ? 'Looking…' : 'Find companies open in Tally'}
          </Button>
        </div>
        {open.isError && (
          <p role="alert" className="text-destructive">
            {errorText(open.error)}
          </p>
        )}
        {open.data && open.data.length === 0 && <p>No company is open in TallyPrime.</p>}
        {open.data && open.data.length > 0 && (
          <fieldset className="grid gap-2">
            <legend className="mb-1 font-medium">Which Tally company holds this company's books?</legend>
            {open.data.map((c) => (
              <label key={c.guid} className="flex items-center gap-2">
                <input type="radio" name="tally-company" value={c.guid} checked={chosen === c.guid} onChange={() => setChosen(c.guid)} />
                {c.name} <span className="text-muted-foreground">(books from {day(c.booksFrom)})</span>
              </label>
            ))}
            <div>
              <Button className="mt-1" disabled={!chosen || link.isPending} onClick={() => link.mutate()}>
                {link.isPending ? 'Linking…' : 'Link this company'}
              </Button>
            </div>
            {link.isError && (
              <p role="alert" className="text-destructive">
                {errorText(link.error)}
              </p>
            )}
          </fieldset>
        )}
      </div>
    </Panel>
  )
}

type View = 'tb' | 'bills' | 'ledgers'

function Books({ companyId, status }: { companyId: number; status: TallyStatus }) {
  const queryClient = useQueryClient()
  const years = status.years
  const [fy, setFy] = useState(years[years.length - 1] ?? '')
  const months = fyMonths(fy)
  const todayMonth = status.today.slice(0, 7)
  const [month, setMonth] = useState(months.includes(todayMonth) ? todayMonth : months[11])
  const [view, setView] = useState<View>('tb')
  const synced = status.synced.includes(fy)

  const sync = useMutation({
    mutationFn: (kind: 'full' | 'changes') => api.tallySync(companyId, fy, kind),
    onSettled: () => {
      for (const key of ['tally', 'tb', 'bills', 'ledgers']) queryClient.invalidateQueries({ queryKey: [key, companyId] })
    },
  })

  const chooseYear = (y: string) => {
    setFy(y)
    const ms = fyMonths(y)
    setMonth(ms.includes(todayMonth) ? todayMonth : ms[11])
    sync.reset()
  }

  return (
    <div className="grid gap-6">
      <Panel title="Tally" aside={`Linked to ${status.link!.tallyName}, books from ${day(status.link!.booksFrom)}`}>
        <div className="flex flex-wrap items-end gap-3">
          <label className="grid gap-1.5">
            <span className="text-sm font-medium">Financial year</span>
            <select aria-label="Financial year" value={fy} onChange={(e) => chooseYear(e.target.value)} className={selectClass}>
              {years.map((y) => (
                <option key={y}>{y}</option>
              ))}
            </select>
          </label>
          <Button disabled={sync.isPending} onClick={() => sync.mutate('full')}>
            {sync.isPending && sync.variables === 'full' ? 'Syncing…' : 'Full sync'}
          </Button>
          <Button variant="outline" disabled={sync.isPending || !synced} onClick={() => sync.mutate('changes')}>
            {sync.isPending && sync.variables === 'changes' ? 'Syncing…' : 'Sync changes'}
          </Button>
        </div>
        <p className="mt-2 text-[13px] text-muted-foreground">
          A full sync reads every voucher of the year; syncing changes reads only what was altered or deleted since the last
          sync. TallyPrime must be open with the company loaded.
        </p>
        {sync.isSuccess && (
          <p role="status" className="mt-2">
            Synced {sync.data.fy}: {sync.data.added} added, {sync.data.changed} changed, {sync.data.deleted} deleted.
          </p>
        )}
        {sync.isError && (
          <p role="alert" className="mt-2 text-destructive">
            {errorText(sync.error)}
          </p>
        )}
        {status.syncs.length > 0 && <RecentSyncs syncs={status.syncs} />}
      </Panel>

      {!synced ? (
        <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">
          {fy} has not been synced yet. Run a full sync to read its books from Tally.
        </p>
      ) : (
        <section className="grid gap-3">
          <div className="flex flex-wrap items-end gap-3">
            <div role="group" aria-label="Show" className="inline-flex rounded-md border bg-card p-0.5">
              {(
                [
                  ['tb', 'Trial balance'],
                  ['bills', 'Outstanding bills'],
                  ['ledgers', 'Ledger categories'],
                ] as const
              ).map(([v, label]) => (
                <button
                  key={v}
                  type="button"
                  aria-pressed={view === v}
                  onClick={() => setView(v)}
                  className={`rounded px-3 py-1.5 text-sm ${view === v ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'}`}
                >
                  {label}
                </button>
              ))}
            </div>
            {view !== 'ledgers' && (
              <label className="grid gap-1.5">
                <span className="text-sm font-medium">Month</span>
                <select aria-label="Month" value={month} onChange={(e) => setMonth(e.target.value)} className={selectClass}>
                  {months.map((m) => (
                    <option key={m} value={m}>
                      {monthLabel(m)}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </div>
          {view === 'tb' && <TrialBalanceView companyId={companyId} fy={fy} month={month} />}
          {view === 'bills' && <BillsView companyId={companyId} asOf={lastDay(month)} />}
          {view === 'ledgers' && <LedgersView companyId={companyId} />}
        </section>
      )}
    </div>
  )
}

function RecentSyncs({ syncs }: { syncs: SyncInfo[] }) {
  return (
    <Table className="mt-3">
      <TableHeader>
        <TableRow>
          <TableHead>Finished</TableHead>
          <TableHead>Year</TableHead>
          <TableHead>Kind</TableHead>
          <TableHead>Result</TableHead>
          <TableHead>By</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {syncs.map((s) => (
          <TableRow key={s.id} data-testid="sync-row">
            <TableCell>{day(s.finishedAt)}</TableCell>
            <TableCell>{s.fy}</TableCell>
            <TableCell>{s.kind === 'full' ? 'Full' : 'Changes'}</TableCell>
            <TableCell className={s.status === 'failed' ? 'text-destructive' : ''}>
              {s.status === 'failed' ? `Failed: ${s.error}` : `${s.added} added, ${s.changed} changed, ${s.deleted} deleted`}
            </TableCell>
            <TableCell>{s.startedBy || 'Schedule'}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function TrialBalanceView({ companyId, fy, month }: { companyId: number; fy: string; month: string }) {
  const tb = useQuery({ queryKey: ['tb', companyId, fy], queryFn: () => api.trialBalance(companyId, fy) })
  if (tb.isPending) return <LoadingRows label="Loading the trial balance" />
  if (tb.isError) return <ErrorState message={errorText(tb.error)} hint="" onRetry={() => tb.refetch()} />
  const i = tb.data.months.indexOf(month)
  const rows = tb.data.ledgers
    .map((l) => ({ ...l, open: i === 0 ? l.opening : l.months[i - 1].closing, m: l.months[i] }))
    .filter((r) => r.open !== 0 || r.m.debit !== 0 || r.m.credit !== 0 || r.m.closing !== 0)
  const sum = (f: (r: (typeof rows)[number]) => number) => rows.reduce((s, r) => s + f(r), 0)
  const debits = sum((r) => -r.m.debit)
  const credits = sum((r) => r.m.credit)
  const closingDr = sum((r) => (r.m.closing < 0 ? -r.m.closing : 0))
  const closingCr = sum((r) => (r.m.closing > 0 ? r.m.closing : 0))
  return (
    <Panel title={`Trial balance, ${monthLabel(month)}`} aside="Stock is not included: Tally values it outside the vouchers.">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Ledger</TableHead>
            <TableHead>Group</TableHead>
            <TableHead className="text-right">Opening</TableHead>
            <TableHead className="text-right">Debit</TableHead>
            <TableHead className="text-right">Credit</TableHead>
            <TableHead className="text-right">Closing</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.ledger} data-testid="tb-row">
              <TableCell>{r.ledger}</TableCell>
              <TableCell className="text-muted-foreground">{r.group || r.primaryGroup || '—'}</TableCell>
              <TableCell className="text-right tabular-nums">{drCr(r.open)}</TableCell>
              <TableCell className="text-right tabular-nums">{r.m.debit ? formatRupees(-r.m.debit) : ''}</TableCell>
              <TableCell className="text-right tabular-nums">{r.m.credit ? formatRupees(r.m.credit) : ''}</TableCell>
              <TableCell className="text-right tabular-nums">{drCr(r.m.closing)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
        <TableFooter>
          <TableRow>
            <TableCell colSpan={3}>Total</TableCell>
            <TableCell className="text-right tabular-nums">{formatRupees(debits)}</TableCell>
            <TableCell className="text-right tabular-nums">{formatRupees(credits)}</TableCell>
            <TableCell className="text-right tabular-nums">
              {formatRupees(closingDr)} Dr / {formatRupees(closingCr)} Cr
            </TableCell>
          </TableRow>
        </TableFooter>
      </Table>
      <p data-testid="tb-agrees" className="mt-2 text-[13px]">
        {closingDr === closingCr
          ? 'Closing debits and credits agree.'
          : `Closing debits and credits differ by ${formatRupees(Math.abs(closingDr - closingCr))}.`}
      </p>
    </Panel>
  )
}

function BillsView({ companyId, asOf }: { companyId: number; asOf: string }) {
  const bills = useQuery({ queryKey: ['bills', companyId, asOf], queryFn: () => api.bills(companyId, asOf) })
  if (bills.isPending) return <LoadingRows label="Loading the outstanding bills" />
  if (bills.isError) return <ErrorState message={errorText(bills.error)} hint="" onRetry={() => bills.refetch()} />
  return (
    <Panel title={`Outstanding at the end of ${formatDate(asOf)}`} aside="Bills from before the books start in Tally are not read yet.">
      {bills.data.length === 0 ? (
        <p className="text-muted-foreground">No bills are outstanding.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Party</TableHead>
              <TableHead>Bill</TableHead>
              <TableHead>Date</TableHead>
              <TableHead>Due</TableHead>
              <TableHead className="text-right">Receivable</TableHead>
              <TableHead className="text-right">Payable</TableHead>
              <TableHead className="text-right">Days late</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {bills.data.map((b) => (
              <TableRow key={`${b.party}|${b.type}|${b.name}`} data-testid="bill-row">
                <TableCell>{b.party}</TableCell>
                <TableCell>
                  {b.name || 'On account'}
                  {b.type !== 'New Ref' && b.name && <span className="text-muted-foreground"> ({b.type})</span>}
                </TableCell>
                <TableCell>{day(b.date)}</TableCell>
                <TableCell>{b.due ? day(b.due) : <span className="text-muted-foreground">No credit period</span>}</TableCell>
                <TableCell className="text-right tabular-nums">{b.amount < 0 ? formatRupees(-b.amount) : ''}</TableCell>
                <TableCell className="text-right tabular-nums">{b.amount > 0 ? formatRupees(b.amount) : ''}</TableCell>
                <TableCell className="text-right tabular-nums">{b.daysLate || ''}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Panel>
  )
}

function LedgersView({ companyId }: { companyId: number }) {
  const queryClient = useQueryClient()
  const list = useQuery({ queryKey: ['ledgers', companyId], queryFn: () => api.ledgerCategories(companyId) })
  const set = useMutation({
    mutationFn: ({ guid, category }: { guid: string; category: string }) => api.setLedgerCategory(companyId, guid, category),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['ledgers', companyId] }),
  })
  const suggest = useMutation({ mutationFn: () => api.suggestCategories(companyId) })
  if (list.isPending) return <LoadingRows label="Loading the ledgers" />
  if (list.isError) return <ErrorState message={errorText(list.error)} hint="" onRetry={() => list.refetch()} />
  const ledgers = [...list.data.ledgers].sort((a, b) => Number(a.category !== '') - Number(b.category !== '') || a.name.localeCompare(b.name))
  const open = ledgers.filter((l) => l.category === '').length
  return (
    <Panel
      title="Ledger categories"
      aside={open === 0 ? 'Every ledger has a category.' : `${open} ${open === 1 ? 'ledger needs' : 'ledgers need'} a category.`}
    >
      <p className="mb-3 text-[13px] text-muted-foreground">
        Forms and checks read ledgers by these categories. Most come from the ledger's group in Tally; a person chooses the rest
        once. The rules need a CA check.
      </p>
      {list.data.suggestions && open > 0 && (
        <div className="mb-3 flex flex-wrap items-center gap-3">
          <Button variant="outline" onClick={() => suggest.mutate()} disabled={suggest.isPending}>
            Suggest categories
          </Button>
          <span className="text-[13px] text-muted-foreground">
            {suggest.isSuccess
              ? 'Asked. Suggestions appear here in a minute; reload to see them.'
              : 'The language model suggests a category for each ledger without one. Names, PANs, GSTINs and numbers are removed first; a person still chooses.'}
          </span>
          {suggest.isError && <span className="text-destructive">{errorText(suggest.error)}</span>}
        </div>
      )}
      {set.isError && (
        <p role="alert" className="mb-2 text-destructive">
          {errorText(set.error)}
        </p>
      )}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Ledger</TableHead>
            <TableHead>Group in Tally</TableHead>
            <TableHead>Category</TableHead>
            <TableHead>From</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {ledgers.map((l) => (
            <TableRow key={l.guid} data-testid="ledger-row" className={l.category === '' ? 'bg-caution-soft' : ''}>
              <TableCell>{l.name}</TableCell>
              <TableCell className="text-muted-foreground">{l.group || '—'}</TableCell>
              <TableCell>
                <select
                  aria-label={`Category of ${l.name}`}
                  value={l.category}
                  disabled={set.isPending}
                  onChange={(e) => set.mutate({ guid: l.guid, category: e.target.value })}
                  className={selectClass}
                >
                  {l.category === '' && <option value="">Select…</option>}
                  {list.data.categories.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.label}
                    </option>
                  ))}
                </select>
              </TableCell>
              <TableCell className="text-muted-foreground">
                {l.source === 'person' ? `Chosen by ${l.chosenBy}` : l.source === 'rule' ? "The ledger's group" : 'Needs a person to choose'}
                {l.suggested && (
                  <span className="block" data-testid="suggestion">
                    Suggested: {list.data.categories.find((c) => c.code === l.suggested)?.label ?? l.suggested} (not chosen yet)
                  </span>
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Panel>
  )
}
