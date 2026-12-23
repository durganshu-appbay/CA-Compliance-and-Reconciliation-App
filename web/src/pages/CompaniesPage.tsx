import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { type Company, FieldErrors, api } from '@/lib/api'

function NewCompany({ onCreated }: { onCreated: (c: Company) => void }) {
  const queryClient = useQueryClient()
  const [legalName, setLegalName] = useState('')
  const [pan, setPan] = useState('')
  const [gstins, setGstins] = useState('')
  const create = useMutation({
    mutationFn: () =>
      api.createCompany(
        legalName,
        pan,
        gstins.split(/[\s,]+/).filter((g) => g !== ''),
      ),
    onSuccess: (c) => {
      void queryClient.invalidateQueries({ queryKey: ['companies'] })
      onCreated(c)
    },
  })
  const errors = create.error instanceof FieldErrors ? create.error.errors : {}
  const gstinError = Object.entries(errors).find(([k]) => k.startsWith('gstins'))?.[1]

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">New company</CardTitle>
      </CardHeader>
      <CardContent>
        <form
          className="grid items-start gap-3 md:grid-cols-4"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate()
          }}
        >
          <div className="grid gap-1">
            <Label htmlFor="new-legal-name">Legal name</Label>
            <Input id="new-legal-name" value={legalName} onChange={(e) => setLegalName(e.target.value)} />
            {errors.legalName && <p className="text-xs text-destructive">{errors.legalName}</p>}
          </div>
          <div className="grid gap-1">
            <Label htmlFor="new-pan">PAN</Label>
            <Input id="new-pan" value={pan} onChange={(e) => setPan(e.target.value)} />
            {errors.pan && <p className="text-xs text-destructive">{errors.pan}</p>}
          </div>
          <div className="grid gap-1">
            <Label htmlFor="new-gstins">GSTINs (if registered)</Label>
            <Input id="new-gstins" value={gstins} onChange={(e) => setGstins(e.target.value)} placeholder="Separate with commas" />
            {gstinError && <p className="text-xs text-destructive">{gstinError}</p>}
          </div>
          <Button type="submit" className="mt-6" disabled={create.isPending}>
            {create.isPending ? 'Adding…' : 'Add company'}
          </Button>
          {create.isError && !(create.error instanceof FieldErrors) && (
            <p className="text-sm text-destructive md:col-span-4">Could not add the company. Try again.</p>
          )}
        </form>
      </CardContent>
    </Card>
  )
}

export function CompaniesPage({ onOpen }: { onOpen: (c: Company) => void }) {
  const companies = useQuery({ queryKey: ['companies'], queryFn: api.companies })

  return (
    <div className="grid gap-4">
      <h1 className="text-xl font-semibold">Companies</h1>
      {companies.isPending && <p className="text-muted-foreground">Loading…</p>}
      {companies.isError && <p className="text-destructive">Could not load the companies.</p>}
      {companies.data?.length === 0 && <p className="text-muted-foreground">No companies yet.</p>}
      <ul className="grid gap-2">
        {companies.data?.map((c) => (
          <li key={c.id}>
            <button
              type="button"
              onClick={() => onOpen(c)}
              className="w-full rounded-md border p-3 text-left hover:bg-muted"
            >
              <span className="font-medium">{c.legalName}</span>
              <span className="ml-3 text-sm text-muted-foreground">
                {c.gstins.length > 0 ? `GSTIN ${c.gstins.join(', ')}` : `PAN ${c.pan}`}
              </span>
            </button>
          </li>
        ))}
      </ul>
      <NewCompany onCreated={onOpen} />
    </div>
  )
}
