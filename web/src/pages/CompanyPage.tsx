import { useQuery } from '@tanstack/react-query'
import { BooksPanel } from '@/components/BooksPanel'
import { CalendarView } from '@/components/CalendarView'
import { CompanyDetailsForm } from '@/components/CompanyDetailsForm'
import { DocumentsList } from '@/components/DocumentsList'
import { FormsList } from '@/components/FormsList'
import { OnboardingForm } from '@/components/OnboardingForm'
import { LiabilitiesPanel } from '@/components/LiabilitiesPanel'
import { PayrollPanel } from '@/components/PayrollPanel'
import { PushPanel } from '@/components/PushPanel'
import { PortalPanel } from '@/components/PortalPanel'
import { ReconPanel } from '@/components/ReconPanel'
import { ReturnsPanel } from '@/components/ReturnsPanel'
import { TdsPanel } from '@/components/TdsPanel'
import { Button } from '@/components/ui/button'
import { ChevronLeft } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { type Company, api } from '@/lib/api'
import { type CompanyTab, Link, companyPath } from '@/lib/router'

const tabs: { id: CompanyTab; label: string }[] = [
  { id: 'details', label: 'Details' },
  { id: 'questions', label: 'Onboarding questions' },
  { id: 'forms', label: 'Forms' },
  { id: 'calendar', label: 'Calendar' },
  { id: 'documents', label: 'Documents' },
  { id: 'portal', label: 'Portal data' },
  { id: 'books', label: 'Books' },
  { id: 'returns', label: 'Returns' },
  { id: 'liabilities', label: 'Liabilities' },
  { id: 'tds', label: 'TDS' },
  { id: 'payroll', label: 'Payroll' },
  { id: 'push', label: 'Push to Tally' },
  { id: 'gstr1', label: 'Reconciliation' },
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
      {tab === 'portal' && <PortalPanel companyId={company.id} />}
      {tab === 'books' && <BooksPanel companyId={company.id} />}
      {tab === 'returns' && <ReturnsPanel company={company} />}
      {tab === 'liabilities' && <LiabilitiesPanel companyId={company.id} />}
      {tab === 'tds' && <TdsPanel companyId={company.id} />}
      {tab === 'payroll' && <PayrollPanel companyId={company.id} />}
      {tab === 'push' && <PushPanel companyId={company.id} />}
      {tab === 'gstr1' && <ReconPanel company={company} />}
    </div>
  )
}
