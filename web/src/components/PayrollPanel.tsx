import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api } from '@/lib/api'
import { formatRupees } from '@/lib/money'

// rupees shows whole rupees (the ECR's unit) by splitting digits.
const rupees = (n: number) => formatRupees(n * 100).replace(/\.00$/, '')

// PayrollPanel is the Payroll tab: the month's EPF ECR and ESIC file from the uploaded salary register.
export function PayrollPanel({ companyId }: { companyId: number }) {
  const [month, setMonth] = useState('')
  const q = useQuery({ queryKey: ['payroll', companyId, month], queryFn: () => api.payroll(companyId, month), enabled: !!month, retry: false })
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-end gap-4 rounded-lg border bg-card px-4 py-3">
        <div className="grid gap-1.5">
          <Label htmlFor="payroll-month">Month</Label>
          <Input id="payroll-month" type="month" value={month} onChange={(e) => setMonth(e.target.value)} className="w-44" />
        </div>
        <p className="max-w-2xl text-[13px] text-muted-foreground">
          From the salary register uploaded on the Documents tab in the app's CSV template (columns in docs/payroll.md). Rates
          and ceilings are data and need CA check.
        </p>
      </div>
      {!month && <p className="text-muted-foreground">Choose a month.</p>}
      {month && q.isPending && <LoadingRows label="Preparing the payroll returns" />}
      {q.isError && <ErrorState message={q.error.message} hint="Upload the month's salary register on the Documents tab." onRetry={() => q.refetch()} />}
      {q.data && (
        <>
          {q.data.problems.length > 0 && (
            <ul className="list-disc rounded-md border border-caution-line bg-caution-soft py-2 pr-3 pl-7">
              {q.data.problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          )}
          <Panel
            title="EPF ECR"
            aside={`Employee ${rupees(q.data.totals.ecrEEShare ?? 0)} · EPS ${rupees(q.data.totals.ecrEPSShare ?? 0)} · employer ${rupees(q.data.totals.ecrERShare ?? 0)}`}
          >
            <div className="grid gap-3 p-4">
              <div>
                <Button asChild variant="outline">
                  <a href={api.payrollFileUrl(companyId, month, 'ecr')}>Download ECR file</a>
                </Button>
              </div>
              <Table data-testid="ecr">
                <TableHeader>
                  <TableRow>
                    <TableHead>UAN</TableHead>
                    <TableHead>Name</TableHead>
                    <TableHead className="text-right">Gross</TableHead>
                    <TableHead className="text-right">EPF wages</TableHead>
                    <TableHead className="text-right">EPS wages</TableHead>
                    <TableHead className="text-right">Employee 12%</TableHead>
                    <TableHead className="text-right">EPS</TableHead>
                    <TableHead className="text-right">Employer</TableHead>
                    <TableHead className="text-right">NCP days</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {q.data.ecr.map((l) => (
                    <TableRow key={l.uan}>
                      <TableCell>{l.uan}</TableCell>
                      <TableCell>{l.name}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.gross)}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.epfWages)}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.epsWages)}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.eeShare)}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.epsShare)}</TableCell>
                      <TableCell className="text-right tabular-nums">{rupees(l.erShare)}</TableCell>
                      <TableCell className="text-right tabular-nums">{l.ncpDays}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </Panel>
          <Panel
            title="ESIC monthly contribution"
            aside={`Employee ${formatRupees(q.data.totals.esicEmployee ?? 0)} · employer ${formatRupees(q.data.totals.esicEmployer ?? 0)}`}
          >
            <div className="grid gap-3 p-4">
              <p className="text-muted-foreground">The ESIC portal takes Excel 97-2003: open the file and save it as .xls before uploading.</p>
              <div>
                <Button asChild variant="outline">
                  <a href={api.payrollFileUrl(companyId, month, 'esic')}>Download ESIC file</a>
                </Button>
              </div>
              <Table data-testid="esic">
                <TableHeader>
                  <TableRow>
                    <TableHead>IP number</TableHead>
                    <TableHead>Name</TableHead>
                    <TableHead className="text-right">Days</TableHead>
                    <TableHead className="text-right">Wages</TableHead>
                    <TableHead className="text-right">Employee</TableHead>
                    <TableHead className="text-right">Employer</TableHead>
                    <TableHead>Left on</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {q.data.esic.map((l) => (
                    <TableRow key={l.ip}>
                      <TableCell>{l.ip}</TableCell>
                      <TableCell>{l.name}</TableCell>
                      <TableCell className="text-right tabular-nums">{l.days}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatRupees(l.wagesPaise)}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatRupees(l.employeePaise)}</TableCell>
                      <TableCell className="text-right tabular-nums">{formatRupees(l.employerPaise)}</TableCell>
                      <TableCell>{l.lastWorkingDay}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          </Panel>
        </>
      )}
    </div>
  )
}
