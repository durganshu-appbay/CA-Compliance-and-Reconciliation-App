import { useQuery } from '@tanstack/react-query'
import { TriangleAlert } from 'lucide-react'
import { ErrorState, LoadingRows } from '@/components/States'
import { CaCheckBadge } from '@/components/StatusBadge'
import { type FormResult, api } from '@/lib/api'
import { formatDate } from '@/lib/dates'

const authorities: Record<FormResult['authority'], string> = {
  gst: 'GST',
  income_tax: 'Income tax',
  mca: 'Company law (MCA)',
  labour: 'Labour',
  rbi: 'RBI',
}

// The form list is worked out by the server from the answers, each time it is opened.
export function FormsList({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['forms', companyId], queryFn: () => api.forms(companyId) })
  if (view.isPending) return <LoadingRows label="Working out the forms" rows={8} />
  if (view.isError) return <ErrorState message="Could not work out the forms." onRetry={() => view.refetch()} />

  const applies = view.data.forms.filter((f) => f.status === 'applies')
  const undecided = view.data.forms.filter((f) => f.status === 'cannot_decide')
  const groups = (Object.keys(authorities) as FormResult['authority'][])
    .map((a) => ({ authority: a, forms: applies.filter((f) => f.authority === a) }))
    .filter((g) => g.forms.length > 0)

  return (
    <div className="grid gap-4">
      <p className="text-[13px] text-muted-foreground" data-testid="forms-summary">
        As of {formatDate(view.data.asOf)}: {applies.length} forms apply, {undecided.length} cannot be decided yet,{' '}
        {view.data.notApplicable} do not apply. Rules are marked “needs CA check” until a CA confirms them.
      </p>

      {undecided.length > 0 && (
        <section className="rounded-lg border border-backlog-line bg-backlog-soft px-4 py-3 text-[13px]" data-testid="cannot-decide">
          <h2 className="flex items-center gap-2 font-semibold">
            <TriangleAlert className="size-4 text-backlog" aria-hidden="true" />
            Cannot decide yet
            <span className="font-normal text-muted-foreground">{undecided.length}</span>
          </h2>
          <ul className="mt-2 grid gap-2 pl-6">
            {undecided.map((f) => (
              <li key={f.code}>
                <span className="font-semibold">{label(f)}</span> — {f.name}
                <ul className="list-disc pl-5 text-muted-foreground">
                  {f.waitingFor.map((w) => (
                    <li key={w}>{w}</li>
                  ))}
                </ul>
              </li>
            ))}
          </ul>
        </section>
      )}

      {applies.length === 0 && undecided.length === 0 && (
        <div className="rounded-lg border bg-card px-4 py-10 text-center text-muted-foreground">
          No forms apply on these answers. Check the onboarding questions if that looks wrong.
        </div>
      )}

      {groups.map((g) => (
        <section key={g.authority} aria-labelledby={`forms-${g.authority}`} className="rounded-lg border bg-card">
          <h2 id={`forms-${g.authority}`} className="flex items-baseline gap-2 border-b px-4 py-2.5 text-sm font-semibold">
            {authorities[g.authority]}
            <span className="font-normal text-muted-foreground tabular-nums">{g.forms.length}</span>
          </h2>
          <ul>
            {g.forms.map((f) => (
              <li key={f.code} className="flex items-start gap-3 border-b px-4 py-2 last:border-b-0" data-testid={`form-${f.code}`}>
                <div className="min-w-0 flex-1">
                  <div>
                    <span className="font-semibold">{f.number}</span>
                    {f.oldNumber && <span className="text-muted-foreground"> (old {f.oldNumber})</span>}
                    <span className="ml-2">{f.name}</span>
                  </div>
                  <div className="text-xs text-muted-foreground">because: {f.because.join('; ')}</div>
                </div>
                {f.needsCaCheck && <CaCheckBadge />}
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}

function label(f: FormResult): string {
  return f.oldNumber ? `${f.number} (old ${f.oldNumber})` : f.number
}
