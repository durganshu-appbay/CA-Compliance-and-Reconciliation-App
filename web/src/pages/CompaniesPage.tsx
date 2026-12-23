import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Search } from 'lucide-react'
import { useState } from 'react'
import { openNewCompanyForEditing } from '@/components/CompanyDetailsForm'
import { ErrorState, LoadingRows } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { type Company, FieldErrors, api } from '@/lib/api'
import { Link, companyPath } from '@/lib/router'

function NewCompany({ open, onOpenChange, onCreated }: { open: boolean; onOpenChange: (o: boolean) => void; onCreated: (c: Company) => void }) {
  const queryClient = useQueryClient()
  const [legalName, setLegalName] = useState('')
  const [pan, setPan] = useState('')
  const [gstins, setGstins] = useState('')
  // Fields changed since the last try: their old error no longer applies, so it is hidden.
  const [edited, setEdited] = useState<Set<string>>(new Set())
  const edit = (field: string) => setEdited((s) => new Set(s).add(field))
  const create = useMutation({
    mutationFn: () =>
      api.createCompany(
        legalName,
        pan,
        gstins.split(/[\s,]+/).filter((g) => g !== ''),
      ),
    onSuccess: async (c) => {
      openNewCompanyForEditing(c.id)
      await queryClient.invalidateQueries({ queryKey: ['companies'] })
      onCreated(c)
    },
  })
  const all = create.error instanceof FieldErrors ? create.error.errors : {}
  const errors = Object.fromEntries(Object.entries(all).filter(([k]) => !edited.has(k.split('.')[0])))
  const gstinError = Object.entries(errors).find(([k]) => k.startsWith('gstins'))?.[1]

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            setEdited(new Set())
            create.mutate()
          }}
        >
          <DialogHeader>
            <DialogTitle>New company</DialogTitle>
            <DialogDescription>The rest of the details, and the onboarding questions, come next.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="new-legal-name">Legal name</Label>
            <Input id="new-legal-name" value={legalName} onChange={(e) => { setLegalName(e.target.value); edit('legalName') }} placeholder="e.g. Sharma Traders Pvt Ltd" aria-invalid={!!errors.legalName} />
            {errors.legalName && <p className="text-xs text-destructive">{errors.legalName}</p>}
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="new-pan">PAN</Label>
            <Input id="new-pan" value={pan} onChange={(e) => { setPan(e.target.value); edit('pan') }} placeholder="e.g. ABCDE1234F" aria-invalid={!!errors.pan} />
            {errors.pan && <p className="text-xs text-destructive">{errors.pan}</p>}
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="new-gstins">GSTINs (if registered)</Label>
            <Input id="new-gstins" value={gstins} onChange={(e) => { setGstins(e.target.value); edit('gstins') }} placeholder="e.g. 27ABCDE1234F1Z5, separate with commas" aria-invalid={!!gstinError} />
            {gstinError && <p className="text-xs text-destructive">{gstinError}</p>}
          </div>
          {create.isError && !(create.error instanceof FieldErrors) && (
            <p role="alert" className="text-sm text-destructive">Could not add the company. Try again.</p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? 'Adding…' : 'Add company'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function CompaniesPage({ onOpen }: { onOpen: (c: Company) => void }) {
  const companies = useQuery({ queryKey: ['companies'], queryFn: api.companies })
  const [query, setQuery] = useState('')
  const [adding, setAdding] = useState(false)

  const q = query.trim().toLowerCase()
  const shown = (companies.data ?? []).filter(
    (c) => !q || c.legalName.toLowerCase().includes(q) || c.pan.toLowerCase().includes(q) || c.gstins.some((g) => g.toLowerCase().includes(q)),
  )

  return (
    <div className="grid gap-4 p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-[19px] font-semibold tracking-tight">Companies</h1>
        {companies.data && <span className="text-[13px] text-muted-foreground">{companies.data.length}</span>}
        <div className="relative ml-auto w-full max-w-xs">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
          <Input
            type="search"
            aria-label="Search companies"
            placeholder="Search by name, PAN or GSTIN"
            className="bg-card pl-8"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>
        <Button onClick={() => setAdding(true)}>
          <Plus className="size-4" aria-hidden="true" />
          Add company
        </Button>
      </div>

      {companies.isPending && <LoadingRows label="Loading the companies" />}
      {companies.isError && <ErrorState message="Could not load the companies." onRetry={() => companies.refetch()} />}
      {companies.data?.length === 0 && (
        <div className="rounded-lg border bg-card px-4 py-10 text-center">
          <p className="font-medium">No companies yet.</p>
          <p className="mt-1 text-muted-foreground">Add the first client with “Add company”.</p>
        </div>
      )}
      {companies.data && companies.data.length > 0 && (
        <div className="overflow-x-auto rounded-lg border bg-card">
          <table className="w-full border-collapse">
            <thead>
              <tr className="border-b text-left text-xs text-muted-foreground">
                <th className="px-4 py-2 font-medium">Company</th>
                <th className="px-4 py-2 font-medium">PAN</th>
                <th className="px-4 py-2 font-medium">GSTINs</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((c) => (
                <tr key={c.id} className="border-b last:border-b-0 hover:bg-muted">
                  <td className="px-4 py-2">
                    <Link href={companyPath(c.id)} className="font-semibold hover:underline">
                      {c.legalName}
                    </Link>
                  </td>
                  <td className="px-4 py-2 text-[13px] tabular-nums">{c.pan}</td>
                  <td className="px-4 py-2 text-[13px] text-muted-foreground tabular-nums">{c.gstins.join(', ') || '—'}</td>
                </tr>
              ))}
              {shown.length === 0 && (
                <tr>
                  <td colSpan={3} className="px-4 py-8 text-center text-muted-foreground">
                    No companies match “{query.trim()}”.{' '}
                    <button type="button" className="font-medium text-primary underline" onClick={() => setQuery('')}>
                      Clear the search
                    </button>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}

      <NewCompany
        key={adding ? 'open' : 'closed'}
        open={adding}
        onOpenChange={setAdding}
        onCreated={(c) => {
          setAdding(false)
          onOpen(c)
        }}
      />
    </div>
  )
}
