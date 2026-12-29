import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import { formatDate, monthLabel } from '@/lib/dates'
import { formatRupees } from '@/lib/money'

const selectClass = 'h-9 rounded-md border border-input bg-card px-3 text-sm'

// LiabilitiesPanel is the Liabilities tab: for each tax and month, what the books say was due,
// what was paid towards it, what is carried forward, and interest on what was late.
export function LiabilitiesPanel({ companyId }: { companyId: number }) {
  const status = useQuery({ queryKey: ['tally', companyId], queryFn: () => api.tallyStatus(companyId) })
  const [fy, setFy] = useState<string | null>(null)
  const [asOf, setAsOf] = useState<string | null>(null)
  const year = fy ?? status.data?.synced[0] ?? ''
  const date = asOf ?? status.data?.today ?? ''
  const ledger = useQuery({
    queryKey: ['liabilities', companyId, year, date],
    queryFn: () => api.liabilities(companyId, year, date),
    enabled: !!year && !!date,
  })

  if (status.isPending) return <LoadingRows label="Loading the liabilities" />
  if (status.isError) return <ErrorState message="Could not load the books." onRetry={() => status.refetch()} />
  if (status.data.synced.length === 0) {
    return <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">Sync a year on the Books tab first.</p>
  }
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-end gap-4 rounded-lg border bg-card px-4 py-3">
        <div className="grid gap-1.5">
          <Label htmlFor="liab-fy">Financial year</Label>
          <select id="liab-fy" className={selectClass} value={year} onChange={(e) => setFy(e.target.value)}>
            {status.data.synced.map((y) => (
              <option key={y}>{y}</option>
            ))}
          </select>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="liab-asof">Interest up to</Label>
          <Input id="liab-asof" type="date" value={date} onChange={(e) => setAsOf(e.target.value)} className="w-44" />
        </div>
        <p className="max-w-xl text-[13px] text-muted-foreground">
          From the books: GST after input tax credit is used as the law orders it, and TDS by ledger. Payments settle the oldest
          tax first. Rates and due dates are data and need CA check.
        </p>
      </div>
      {ledger.isPending && <LoadingRows label="Working out the ledger" />}
      {ledger.isError && <ErrorState message={ledger.error.message} onRetry={() => ledger.refetch()} />}
      {ledger.data?.notes.map((n) => (
        <p key={n} className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
          {n}
        </p>
      ))}
      {ledger.data?.heads.map((h) => (
        <Panel key={h.tax + h.head} title={h.label}>
          <Table data-testid={`liability-${h.head}`}>
            <TableHeader>
              <TableRow>
                <TableHead>Month</TableHead>
                <TableHead className="text-right">Carried in</TableHead>
                <TableHead className="text-right">Due</TableHead>
                <TableHead className="text-right">Expected</TableHead>
                <TableHead className="text-right">Paid towards it</TableHead>
                <TableHead className="text-right">Outstanding</TableHead>
                <TableHead>Due date</TableHead>
                <TableHead className="text-right">Short on the due date</TableHead>
                <TableHead className="text-right">Interest</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {h.months
                .filter((m) => m.duePaise !== 0 || m.paidPaise !== 0 || m.openingPaise !== 0)
                .map((m) => (
                  <TableRow key={m.month} className={m.shortfallPaise > 0 ? 'bg-caution-soft' : undefined}>
                    <TableCell>{monthLabel(m.month)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.openingPaise)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.duePaise)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.expectedPaise)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.paidPaise)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.closingPaise)}</TableCell>
                    <TableCell>{formatDate(m.dueDate.slice(0, 10))}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.shortfallPaise)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatRupees(m.interestPaise)}</TableCell>
                  </TableRow>
                ))}
            </TableBody>
          </Table>
        </Panel>
      ))}
    </div>
  )
}
