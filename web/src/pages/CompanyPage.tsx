import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { CalendarView } from '@/components/CalendarView'
import { CompanyDetailsForm } from '@/components/CompanyDetailsForm'
import { DocumentsList } from '@/components/DocumentsList'
import { FindingsTable } from '@/components/FindingsTable'
import { FormsList } from '@/components/FormsList'
import { OnboardingForm } from '@/components/OnboardingForm'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { type Company, api } from '@/lib/api'

// lastDay returns the last date of a "YYYY-MM" month as "YYYY-MM-DD".
function lastDay(month: string): string {
  const [y, m] = month.split('-').map(Number)
  return `${month}-${String(new Date(y, m, 0).getDate()).padStart(2, '0')}`
}

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

type Tab = 'details' | 'questions' | 'forms' | 'calendar' | 'documents' | 'gstr1'

export function CompanyPage({ company, onBack }: { company: Company; onBack: () => void }) {
  const [tab, setTab] = useState<Tab>('details')
  const tabs: { id: Tab; label: string }[] = [
    { id: 'details', label: 'Details' },
    { id: 'questions', label: 'Onboarding questions' },
    { id: 'forms', label: 'Forms' },
    { id: 'calendar', label: 'Calendar' },
    { id: 'documents', label: 'Documents' },
    { id: 'gstr1', label: 'GSTR-1 reconciliation' },
  ]
  return (
    <div className="grid gap-6">
      <div>
        <Button variant="link" className="px-0" onClick={onBack}>
          ← Companies
        </Button>
        <h1 className="text-xl font-semibold">{company.legalName}</h1>
        <p className="text-sm text-muted-foreground">PAN {company.pan}</p>
      </div>
      <div role="tablist" className="flex gap-1 border-b">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            onClick={() => setTab(t.id)}
            className={`-mb-px border-b-2 px-3 py-2 text-sm ${tab === t.id ? 'border-primary font-medium' : 'border-transparent text-muted-foreground'}`}
          >
            {t.label}
          </button>
        ))}
      </div>
      {tab === 'details' && <CompanyDetailsForm companyId={company.id} />}
      {tab === 'questions' && <OnboardingForm companyId={company.id} />}
      {tab === 'forms' && <FormsList companyId={company.id} />}
      {tab === 'calendar' && <CalendarView companyId={company.id} />}
      {tab === 'documents' && <DocumentsList companyId={company.id} />}
      {tab === 'gstr1' && <Gstr1Panel company={company} />}
    </div>
  )
}

function Gstr1Panel({ company }: { company: Company }) {
  const queryClient = useQueryClient()
  const [month, setMonth] = useState('')
  const [gstin, setGstin] = useState(company.gstins[0] ?? '')
  const [file, setFile] = useState<File | null>(null)

  const findings = useQuery({ queryKey: ['findings', company.id], queryFn: () => api.findings(company.id) })

  const pull = useMutation({ mutationFn: () => api.tallyPull(company.id, `${month}-01`, lastDay(month)) })
  const upload = useMutation({
    mutationFn: async () => api.uploadFiled(company.id, await file!.text()),
  })
  const reconcile = useMutation({
    mutationFn: () => api.reconcile(company.id, gstin, month),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['findings', company.id] }),
  })

  return (
    <div className="grid gap-6">

      <div className="flex flex-wrap items-end gap-4">
        <div className="grid gap-2">
          <Label htmlFor="month">Month</Label>
          <Input id="month" type="month" value={month} onChange={(e) => setMonth(e.target.value)} className="w-44" />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="gstin">GSTIN</Label>
          <select
            id="gstin"
            value={gstin}
            onChange={(e) => setGstin(e.target.value)}
            className="h-9 rounded-md border bg-transparent px-3 text-sm"
          >
            {company.gstins.map((g) => (
              <option key={g}>{g}</option>
            ))}
          </select>
        </div>
      </div>

      <div className="grid gap-4 md:grid-cols-3">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">1. Pull from Tally</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-3">
            <p className="text-sm text-muted-foreground">TallyPrime must be open with this company loaded.</p>
            <Button disabled={!month || pull.isPending} onClick={() => pull.mutate()}>
              {pull.isPending ? 'Pulling…' : 'Pull sales vouchers'}
            </Button>
            {pull.isSuccess && <p className="text-sm">Pulled {pull.data.voucherCount} sales vouchers.</p>}
            {pull.isError && <p className="text-sm text-destructive">{errorText(pull.error)}</p>}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">2. Upload filed GSTR-1</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-3">
            <Label htmlFor="filed" className="text-sm font-normal text-muted-foreground">
              The GSTR-1 JSON downloaded from the GST portal
            </Label>
            <Input id="filed" type="file" accept=".json,application/json" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
            <Button disabled={!file || upload.isPending} onClick={() => upload.mutate()}>
              {upload.isPending ? 'Uploading…' : 'Upload'}
            </Button>
            {upload.isSuccess && (
              <p className="text-sm">
                Uploaded GSTR-1 for {upload.data.gstin}, {upload.data.period}.
              </p>
            )}
            {upload.isError && <p className="text-sm text-destructive">{errorText(upload.error)}</p>}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">3. Reconcile</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-3">
            <p className="text-sm text-muted-foreground">Compares the books with the filed GSTR-1 for the month.</p>
            <Button disabled={!month || !gstin || reconcile.isPending} onClick={() => reconcile.mutate()}>
              {reconcile.isPending ? 'Reconciling…' : 'Run reconciliation'}
            </Button>
            {reconcile.isError && <p className="text-sm text-destructive">{errorText(reconcile.error)}</p>}
          </CardContent>
        </Card>
      </div>

      <section className="grid gap-3">
        <h2 className="text-lg font-semibold">Findings</h2>
        {findings.isPending && <p className="text-muted-foreground">Loading…</p>}
        {findings.isError && <p className="text-destructive">Could not load the findings.</p>}
        {findings.isSuccess && !findings.data && (
          <p className="text-muted-foreground">No reconciliation has been run for this company yet.</p>
        )}
        {findings.data && <FindingsTable run={findings.data} />}
      </section>
    </div>
  )
}
