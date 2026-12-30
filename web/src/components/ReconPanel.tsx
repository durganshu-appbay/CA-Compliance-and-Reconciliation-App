import { RecalcNotice } from '@/components/RecalcNotice'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FindingsTable } from '@/components/FindingsTable'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { type Company, type ReconPair, api } from '@/lib/api'
import { monthLabel } from '@/lib/dates'
import { Link, companyPath } from '@/lib/router'

export const pairs: { id: ReconPair; label: string; needs: string }[] = [
  { id: 'gstr1', label: 'Sales: books against the filed GSTR-1', needs: 'the filed GSTR-1 JSON on the Documents tab' },
  { id: 'gstr2b', label: 'Purchases: books against GSTR-2B', needs: 'the GSTR-2B JSON on the Documents tab' },
  { id: 'gstr3b', label: 'GSTR-3B: prepared against filed', needs: 'a prepared GSTR-3B (Returns tab) and the filed GSTR-3B PDF' },
  { id: 'prepared_gstr1', label: 'Prepared GSTR-1 against the books now', needs: 'a prepared GSTR-1 (Returns tab)' },
  { id: 'prepared_gstr3b', label: 'Prepared GSTR-3B against the books now', needs: 'a prepared GSTR-3B (Returns tab)' },
  { id: 'liability', label: 'Tax paid by the due date (liability ledger)', needs: 'nothing more (GST and TDS of the whole company)' },
  { id: 'tds_rates', label: 'TDS deducted at the section rate', needs: 'each TDS ledger\'s section code (TDS tab)' },
  { id: 'form168', label: 'TDS deducted by customers against Form 168', needs: 'the year\'s Form 26AS or Form 168 on the Documents tab' },
  { id: 'itr6', label: 'Annual: the filed ITR-6 against the trial balance', needs: 'the year\'s ITR-6 JSON on the Documents tab (choose any month of the year)' },
]

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

// ReconPanel is the Reconciliation tab: run one pair for a GSTIN and month and see its findings.
export function ReconPanel({ company }: { company: Company }) {
  const queryClient = useQueryClient()
  const [pair, setPair] = useState<ReconPair>('gstr1')
  const [month, setMonth] = useState('')
  const [gstin, setGstin] = useState(company.gstins[0] ?? '')
  const ready = !!month && !!gstin

  const findings = useQuery({
    queryKey: ['findings', company.id, pair, gstin, month],
    queryFn: () => api.findings(company.id, pair, gstin, month),
    enabled: ready,
  })
  const runs = useQuery({ queryKey: ['recon-runs', company.id], queryFn: () => api.reconRuns(company.id) })
  const reconcile = useMutation({
    mutationFn: () => api.reconcile(company.id, pair, gstin, month),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['findings', company.id] })
      queryClient.invalidateQueries({ queryKey: ['recon-runs', company.id] })
    },
  })
  const chosen = pairs.find((p) => p.id === pair)!

  return (
    <div className="grid grid-cols-1 gap-6">
      <Panel title="Reconcile">
        <div className="grid gap-3 p-4">
          <p className="text-muted-foreground">
            Compares two sides and lists each difference with both values and their sources. It needs the books synced on the{' '}
            <Link href={companyPath(company.id, 'books')} className="text-primary underline">
              Books tab
            </Link>{' '}
            and {chosen.needs}.
          </p>
          <div className="flex flex-wrap items-end gap-4">
            <div className="grid gap-1.5">
              <Label htmlFor="recon-pair">Reconciliation</Label>
              <select
                id="recon-pair"
                value={pair}
                onChange={(e) => setPair(e.target.value as ReconPair)}
                className="h-9 rounded-md border border-input bg-card px-3 text-sm"
              >
                {pairs.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
              </select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="month">Month</Label>
              <Input id="month" type="month" value={month} onChange={(e) => setMonth(e.target.value)} className="w-44" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="gstin">GSTIN</Label>
              <select
                id="gstin"
                value={gstin}
                onChange={(e) => setGstin(e.target.value)}
                className="h-9 rounded-md border border-input bg-card px-3 text-sm"
              >
                {company.gstins.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
            </div>
            <Button disabled={!ready || reconcile.isPending} onClick={() => reconcile.mutate()}>
              {reconcile.isPending ? 'Reconciling…' : 'Run reconciliation'}
            </Button>
          </div>
          {reconcile.isError && (
            <p role="alert" className="text-destructive">
              {errorText(reconcile.error)}
            </p>
          )}
          {reconcile.data && (
            <p role="status" data-testid="run-result">
              {reconcile.data.new} new, {reconcile.data.open} still open, {reconcile.data.reopened} reopened, {reconcile.data.closed}{' '}
              closed since the last run.
            </p>
          )}
        </div>
      </Panel>

      <section className="grid gap-3">
        <h2 className="text-[15px] font-semibold">Findings</h2>
        {!ready && <p className="text-muted-foreground">Choose a month to see its findings.</p>}
        {ready && findings.isPending && <LoadingRows label="Loading the findings" />}
        {findings.isError && <ErrorState message="Could not load the findings." onRetry={() => findings.refetch()} />}
        {ready && findings.isSuccess && !findings.data && (
          <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">
            This reconciliation has not been run for {monthLabel(month)} yet.
          </p>
        )}
        {findings.data && <RecalcNotice reasons={findings.data.recalc} action="reconcile again" />}
        {findings.data && <FindingsTable run={findings.data} />}
      </section>

      {runs.data && runs.data.length > 0 && (
        <Panel title="Latest runs">
          <ul className="grid gap-1 p-4">
            {runs.data.map((r) => (
              <li key={r.id}>
                <button
                  type="button"
                  className="text-left text-primary underline"
                  onClick={() => {
                    setPair(r.pair)
                    setGstin(r.gstin)
                    setMonth(r.period)
                  }}
                >
                  {pairs.find((p) => p.id === r.pair)?.label} · {monthLabel(r.period)} · {r.gstin}
                </button>{' '}
                <span className="text-muted-foreground">
                  {r.differences === 1 ? '1 difference' : `${r.differences} differences`}, run by {r.ranBy}
                </span>
              </li>
            ))}
          </ul>
        </Panel>
      )}
    </div>
  )
}
