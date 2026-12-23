import { useQuery } from '@tanstack/react-query'
import { FileText, TriangleAlert } from 'lucide-react'
import { ErrorState, LoadingRows } from '@/components/States'
import { CaCheckBadge } from '@/components/StatusBadge'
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
  if (view.isPending) return <LoadingRows label="Working out the documents" rows={8} />
  if (view.isError) return <ErrorState message="Could not work out the documents." onRetry={() => view.refetch()} />

  const needed = view.data.documents.filter((d) => d.status === 'applies')
  const undecided = view.data.documents.filter((d) => d.status === 'cannot_decide')

  return (
    <div className="grid gap-4">
      <p className="text-[13px] text-muted-foreground" data-testid="documents-summary">
        {needed.length} documents to collect, {undecided.length} cannot be decided yet, {view.data.notNeeded} not needed.
        Uploading comes later; this is the list to ask the company for.
      </p>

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
            <h2 id={`docs-${g.key}`} className="flex items-baseline gap-2 border-b px-4 py-2.5 text-sm font-semibold">
              {g.title}
              <span className="font-normal text-muted-foreground tabular-nums">{docs.length}</span>
            </h2>
            <ul>
              {docs.map((d) => (
                <li key={d.code} className="flex flex-wrap items-center gap-x-3 border-b px-4 py-2 last:border-b-0" data-testid={`doc-${d.code}`}>
                  <FileText className="size-4 text-muted-foreground" aria-hidden="true" />
                  <span>{d.name}</span>
                  {d.notInTally && <span className="text-xs text-muted-foreground">(the books are not in Tally)</span>}
                  <span className="ml-auto">{d.needsCaCheck && <CaCheckBadge />}</span>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}
