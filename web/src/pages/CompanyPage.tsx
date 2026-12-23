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
import { ChevronLeft } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { ErrorState, LoadingRows } from '@/components/States'
import { type Company, api } from '@/lib/api'
import { type CompanyTab, Link, companyPath } from '@/lib/router'

// lastDay returns the last date of a "YYYY-MM" month as "YYYY-MM-DD".
function lastDay(month: string): string {
  const [y, m] = month.split('-').map(Number)
  return `${month}-${String(new Date(y, m, 0).getDate()).padStart(2, '0')}`
}

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

const tabs: { id: CompanyTab; label: string }[] = [
  { id: 'details', label: 'Details' },
  { id: 'questions', label: 'Onboarding questions' },
  { id: 'forms', label: 'Forms' },
  { id: 'calendar', label: 'Calendar' },
  { id: 'documents', label: 'Documents' },
  { id: 'gstr1', label: 'GSTR-1 reconciliation' },
]

// CompanyPage is one company at /companies/:id/:tab: a header that stays in view, and the tab.
export function CompanyPage({ companyId, tab }: { companyId: number; tab: CompanyTab }) {
  const companies = useQuery({ queryKey: ['companies'], queryFn: api.companies })
  const company = companies.data?.find((c) => c.id === companyId)

  if (companies.isPending) {
    return (
      <div className="grid gap-3 p-6" aria-busy="true" aria-label="Loading the company">
        <Skeleton className="h-4 w-24" />
        <Skeleton className="h-6 w-72" />
        <Skeleton className="h-9 w-full max-w-3xl" />
      </div>
    )
  }
  if (companies.isError) {
    return (
      <div className="p-6">
        <p className="text-destructive">Could not load the company. Check that the server is running.</p>
        <Button variant="outline" size="sm" className="mt-2" onClick={() => companies.refetch()}>
          Try again
        </Button>
      </div>
    )
  }
  if (!company) {
    return (
      <div className="p-6">
        <h1 className="text-[19px] font-semibold">Company not found</h1>
        <p className="mt-1 text-muted-foreground">
          It may belong to another firm, or the address may be wrong.{' '}
          <Link href="/companies" className="text-primary underline">
            Go to Companies
          </Link>
          .
        </p>
      </div>
    )
  }

  return (
    <div>
      <header className="sticky top-0 z-10 border-b bg-card px-6 pt-3">
        <Link href="/companies" className="inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
          <ChevronLeft className="size-3.5" /> Companies
        </Link>
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <h1 className="mt-0.5 text-[19px] font-semibold tracking-tight">{company.legalName}</h1>
          <span className="text-[13px] text-muted-foreground">PAN {company.pan}</span>
          {company.gstins.length > 0 && (
            <span className="text-[13px] text-muted-foreground">GSTIN {company.gstins.join(', ')}</span>
          )}
        </div>
        <div role="tablist" aria-label="Company" className="mt-2 flex gap-5 overflow-x-auto">
          {tabs.map((t) => (
            <Link
              key={t.id}
              href={companyPath(company.id, t.id)}
              role="tab"
              aria-selected={tab === t.id}
              className={`-mb-px whitespace-nowrap border-b-2 py-2 ${
                tab === t.id ? 'border-primary font-semibold text-primary' : 'border-transparent text-muted-foreground hover:text-foreground'
              }`}
            >
              {t.label}
            </Link>
          ))}
        </div>
      </header>
      <div className="p-6">
        <TabBody company={company} tab={tab} />
      </div>
    </div>
  )
}

function TabBody({ company, tab }: { company: Company; tab: CompanyTab }) {
  return (
    <div className="grid grid-cols-1 gap-6">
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
    <div className="grid grid-cols-1 gap-6">

      <div className="flex flex-wrap items-end gap-4 rounded-lg border bg-card px-4 py-3">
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
      </div>

      <div className="grid gap-4 md:grid-cols-3">
        <Card>
          <CardHeader>
            <CardTitle className="text-sm font-semibold">1. Pull from Tally</CardTitle>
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
            <CardTitle className="text-sm font-semibold">2. Upload filed GSTR-1</CardTitle>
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
            <CardTitle className="text-sm font-semibold">3. Reconcile</CardTitle>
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
        <h2 className="text-[15px] font-semibold">Findings</h2>
        {findings.isPending && <LoadingRows label="Loading the findings" />}
        {findings.isError && <ErrorState message="Could not load the findings." onRetry={() => findings.refetch()} />}
        {findings.isSuccess && !findings.data && (
          <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">No reconciliation has been run for this company yet.</p>
        )}
        {findings.data && <FindingsTable run={findings.data} />}
      </section>
    </div>
  )
}
