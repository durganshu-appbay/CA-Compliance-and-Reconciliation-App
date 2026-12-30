import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { PortalResult } from '@/components/PortalResult'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type EsicTemplate, FieldErrors, api, sendFile } from '@/lib/api'
import { selectClass } from '@/lib/styles'
import { formatRupees } from '@/lib/money'

// rupees shows whole rupees (the ECR's unit) by splitting digits.
const rupees = (n: number) => formatRupees(n * 100).replace(/\.00$/, '')

// PayrollPanel is the Payroll tab: the month's EPF ECR and ESIC file from the uploaded salary register.
export function PayrollPanel({ companyId }: { companyId: number }) {
  const [month, setMonth] = useState('')
  const q = useQuery({ queryKey: ['payroll', companyId, month], queryFn: () => api.payroll(companyId, month), enabled: !!month, retry: false })
  const template = useQuery({ queryKey: ['esic-template', companyId], queryFn: () => api.esicTemplate(companyId) })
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
              <PortalResult companyId={companyId} kind="ecr" period={month} />
            </div>
          </Panel>
          <Panel
            title="ESIC monthly contribution"
            aside={`Employee ${formatRupees(q.data.totals.esicEmployee ?? 0)} · employer ${formatRupees(q.data.totals.esicEmployer ?? 0)}`}
          >
            <div className="grid gap-3 p-4">
              <EsicTemplatePanel companyId={companyId} />
              {template.data && (!template.data.fileName || template.data.confirmed) && (
                <div>
                  <Button asChild variant="outline">
                    <a href={api.payrollFileUrl(companyId, month, 'esic')}>
                      {template.data.fileName ? 'Download the filled ESIC template' : 'Download ESIC file'}
                    </a>
                  </Button>
                </div>
              )}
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
              <PortalResult companyId={companyId} kind="esic" period={month} />
            </div>
          </Panel>
        </>
      )}
    </div>
  )
}

// EsicTemplatePanel takes the ESIC portal's current blank template: its columns are matched to the
// app's values once, confirmed by a person, and a copy is filled each month. A template with other
// columns is matched again. Without one, the app's own layout is used.
function EsicTemplatePanel({ companyId }: { companyId: number }) {
  const queryClient = useQueryClient()
  const t = useQuery({ queryKey: ['esic-template', companyId], queryFn: () => api.esicTemplate(companyId) })
  const [fields, setFields] = useState<string[] | null>(null)
  const [error, setError] = useState('')
  const refresh = (v: EsicTemplate) => {
    queryClient.setQueryData(['esic-template', companyId], v)
    setFields(null)
    setError('')
  }
  const fail = (e: Error) => setError(e instanceof FieldErrors ? Object.values(e.errors).join(' ') : e.message)
  const upload = useMutation({
    mutationFn: (file: File) => sendFile(`/companies/${companyId}/payroll/esic-template`, file, () => {}) as unknown as Promise<EsicTemplate>,
    onSuccess: refresh,
    onError: fail,
  })
  const confirm = useMutation({
    mutationFn: (v: { fingerprint: string; fields: string[] }) => api.matchEsicTemplate(companyId, v.fingerprint, v.fields),
    onSuccess: refresh,
    onError: fail,
  })
  if (!t.data) return null
  const v = t.data
  const current = fields ?? v.confirmed ?? v.suggested
  return (
    <div className="grid gap-2 rounded-md border px-3 py-2" data-testid="esic-template">
      {v.fileName ? (
        <p>
          ESIC template: {v.fileName}.{' '}
          {v.confirmed
            ? `Columns confirmed by ${v.confirmedBy}; each month's file is a filled copy of it.`
            : 'Check which column is which, then confirm: the file is made only after that.'}
        </p>
      ) : (
        <p className="text-muted-foreground">
          Upload the ESIC portal's current blank monthly contribution template (saved as .xlsx) to fill it each month.
          Without it, the app's own layout is used: open that file and save it as .xls before uploading to the portal.
        </p>
      )}
      <Input
        type="file"
        accept=".xlsx"
        aria-label="Upload the ESIC template"
        className="w-80"
        disabled={upload.isPending}
        onChange={(e) => {
          const file = e.target.files?.[0]
          if (file) upload.mutate(file)
          e.target.value = ''
        }}
      />
      {v.fileName && (!v.confirmed || fields) && (
        <div className="grid gap-2">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Template column</TableHead>
                <TableHead>The app fills it with</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {v.headers.map((h, i) => (
                <TableRow key={`${i}-${h}`}>
                  <TableCell>{h || `(column ${i + 1}, no header)`}</TableCell>
                  <TableCell>
                    <select
                      aria-label={`Field for column ${h || i + 1}`}
                      className={selectClass}
                      value={current[i] ?? ''}
                      onChange={(e) => setFields(current.map((f, j) => (j === i ? e.target.value : f)))}
                    >
                      <option value="">Leave empty</option>
                      {v.fields.map((f) => (
                        <option key={f.key} value={f.key}>
                          {f.label}
                        </option>
                      ))}
                    </select>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <div>
            <Button type="button" disabled={confirm.isPending} onClick={() => confirm.mutate({ fingerprint: v.fingerprint, fields: current })}>
              Confirm the columns
            </Button>
          </div>
        </div>
      )}
      {v.confirmed && !fields && (
        <div>
          <Button type="button" size="sm" variant="outline" onClick={() => setFields(v.confirmed)}>
            Change the columns
          </Button>
        </div>
      )}
      {error && <p role="alert" className="text-destructive">{error}</p>}
    </div>
  )
}
