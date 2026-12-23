import { useQuery } from '@tanstack/react-query'
import { type DocumentResult, api } from '@/lib/api'

const groups: { key: DocumentResult['group']; title: string }[] = [
  { key: 'once', title: 'Once, at onboarding' },
  { key: 'monthly', title: 'Every month' },
  { key: 'yearly', title: 'Every year' },
  { key: 'extra', title: 'Extra, for this company' },
]

// The document list is worked out by the server from the answers and the company's details.
export function DocumentsList({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['documents', companyId], queryFn: () => api.documents(companyId) })
  if (view.isPending) return <p className="text-muted-foreground">Loading…</p>
  if (view.isError) return <p className="text-destructive">Could not work out the documents.</p>

  const needed = view.data.documents.filter((d) => d.status === 'applies')
  const undecided = view.data.documents.filter((d) => d.status === 'cannot_decide')

  return (
    <div className="grid gap-6">
      <p className="text-sm text-muted-foreground" data-testid="documents-summary">
        {needed.length} documents to collect, {undecided.length} cannot be decided yet, {view.data.notNeeded} not needed.
        Uploading comes later; this is the list to ask the company for.
      </p>

      {undecided.length > 0 && (
        <section className="rounded-md border border-backlog-line bg-backlog-soft p-3 text-sm" data-testid="documents-undecided">
          <h2 className="font-medium">Cannot decide yet</h2>
          <ul className="mt-2 grid gap-1">
            {undecided.map((d) => (
              <li key={d.code}>
                <span className="font-medium">{d.name}</span>: {d.waitingFor.join('; ')}
              </li>
            ))}
          </ul>
        </section>
      )}

      {groups.map((g) => {
        const docs = needed.filter((d) => d.group === g.key)
        if (docs.length === 0) return null
        return (
          <section key={g.key} className="grid gap-2">
            <h2 className="text-sm font-semibold">{g.title}</h2>
            <ul className="grid gap-1">
              {docs.map((d) => (
                <li key={d.code} className="flex flex-wrap items-baseline gap-x-3 rounded-md border px-3 py-2 text-sm" data-testid={`doc-${d.code}`}>
                  <span>{d.name}</span>
                  {d.notInTally && <span className="text-xs text-muted-foreground">(the books are not in Tally)</span>}
                  {d.needsCaCheck && <span className="ml-auto text-xs text-muted-foreground">needs CA check</span>}
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}
