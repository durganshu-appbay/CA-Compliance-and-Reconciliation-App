import { useQuery } from '@tanstack/react-query'
import { type FormResult, api } from '@/lib/api'

const authorities: Record<FormResult['authority'], string> = {
  gst: 'GST',
  income_tax: 'Income tax',
  mca: 'Company law (MCA)',
  labour: 'Labour',
  rbi: 'RBI',
}

function label(f: FormResult): string {
  return f.oldNumber ? `${f.number} (old ${f.oldNumber})` : f.number
}

// The form list is worked out by the server from the answers, each time it is opened.
export function FormsList({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['forms', companyId], queryFn: () => api.forms(companyId) })
  if (view.isPending) return <p className="text-muted-foreground">Loading…</p>
  if (view.isError) return <p className="text-destructive">Could not work out the forms.</p>

  const applies = view.data.forms.filter((f) => f.status === 'applies')
  const undecided = view.data.forms.filter((f) => f.status === 'cannot_decide')
  const groups = (Object.keys(authorities) as FormResult['authority'][])
    .map((a) => ({ authority: a, forms: applies.filter((f) => f.authority === a) }))
    .filter((g) => g.forms.length > 0)

  return (
    <div className="grid gap-6">
      <p className="text-sm text-muted-foreground" data-testid="forms-summary">
        As of {view.data.asOf}: {applies.length} forms apply, {undecided.length} cannot be decided yet,{' '}
        {view.data.notApplicable} do not apply. Rules are marked “needs CA check” until a CA confirms them.
      </p>

      {undecided.length > 0 && (
        <section className="rounded-md border border-backlog-line bg-backlog-soft p-3 text-sm" data-testid="cannot-decide">
          <h2 className="font-medium">Cannot decide yet</h2>
          <ul className="mt-2 grid gap-2">
            {undecided.map((f) => (
              <li key={f.code}>
                <span className="font-medium">{label(f)}</span> — {f.name}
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

      {groups.map((g) => (
        <section key={g.authority} className="grid gap-2">
          <h2 className="text-sm font-semibold">{authorities[g.authority]}</h2>
          <ul className="grid gap-1">
            {g.forms.map((f) => (
              <li key={f.code} className="flex flex-wrap items-baseline gap-x-3 rounded-md border px-3 py-2 text-sm" data-testid={`form-${f.code}`}>
                <span className="font-medium">{label(f)}</span>
                <span>{f.name}</span>
                <span className="text-xs text-muted-foreground">because: {f.because.join('; ')}</span>
                {f.needsCaCheck && <span className="ml-auto text-xs text-muted-foreground">needs CA check</span>}
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
