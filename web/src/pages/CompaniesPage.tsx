import { useQuery } from '@tanstack/react-query'
import { type Company, api } from '@/lib/api'

export function CompaniesPage({ onOpen }: { onOpen: (c: Company) => void }) {
  const companies = useQuery({ queryKey: ['companies'], queryFn: api.companies })

  return (
    <div className="grid gap-4">
      <h1 className="text-xl font-semibold">Companies</h1>
      {companies.isPending && <p className="text-muted-foreground">Loading…</p>}
      {companies.isError && <p className="text-destructive">Could not load the companies.</p>}
      {companies.data?.length === 0 && (
        <p className="text-muted-foreground">No companies yet. Add one with the create-company command.</p>
      )}
      <ul className="grid gap-2">
        {companies.data?.map((c) => (
          <li key={c.id}>
            <button
              type="button"
              onClick={() => onOpen(c)}
              className="w-full rounded-md border p-3 text-left hover:bg-muted"
            >
              <span className="font-medium">{c.legalName}</span>
              <span className="ml-3 text-sm text-muted-foreground">GSTIN {c.gstins.join(', ')}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
