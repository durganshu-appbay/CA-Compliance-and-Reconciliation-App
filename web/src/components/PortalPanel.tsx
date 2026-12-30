import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import {
  type Form26asSummary,
  type Gstr1Summary,
  type Gstr2bSummary,
  type Gstr3bCell,
  type Gstr3bSummary,
  type PortalRead,
  type PortalTaxes,
  FieldErrors,
  api,
} from '@/lib/api'
import { formatDate, monthYear } from '@/lib/dates'
import { Link, companyPath } from '@/lib/router'
import { formatRupees, parsePaise } from '@/lib/money'
import { selectClass } from '@/lib/styles'

const kindTitle: Record<PortalRead['kind'], string> = {
  gstr2b: 'GSTR-2B',
  gstr1: 'Filed GSTR-1',
  gstr3b: 'Filed GSTR-3B',
  form26as: 'Annual tax statement',
  salary_register: 'Salary register',
  itr: 'Filed ITR-6',
  not_read: 'Not read',
}

const yearlyCodes = new Set(['FORM168_AIS', 'ITR_FILED', 'ANNUAL_FILED'])

// periodLabel shows "2026-04" as a month and "2025-26" as a financial year.
function periodLabel(r: PortalRead): string {
  return yearlyCodes.has(r.code) ? `Financial year ${r.period}` : monthYear(r.period)
}

// PortalPanel is the Portal data tab: what was read from the portal downloads uploaded on the
// Documents tab, newest period first. Nothing here is compared with the books.
export function PortalPanel({ companyId }: { companyId: number }) {
  const reads = useQuery({ queryKey: ['portal', companyId], queryFn: () => api.portal(companyId) })
  if (reads.isPending) return <LoadingRows label="Loading the portal data" />
  if (reads.isError) return <ErrorState message="Could not load the portal data." onRetry={() => reads.refetch()} />
  if (reads.data.length === 0) {
    return (
      <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">
        No portal downloads have been uploaded yet. Upload GSTR-2B, the filed GSTR-1 and GSTR-3B, and Form 26AS or Form 168 on
        the{' '}
        <Link href={companyPath(companyId, 'documents')} className="text-primary underline">
          Documents tab
        </Link>
        ; they are read here as soon as they are uploaded.
      </p>
    )
  }
  return (
    <div className="grid gap-4">
      {reads.data.map((r) => (
        <Panel
          key={r.id}
          title={`${r.kind === 'form26as' ? `Form ${r.summary.form}` : kindTitle[r.kind]} · ${periodLabel(r)}`}
          aside={`${r.fileName} · read ${formatDate(r.readAt.slice(0, 10))} by ${r.readBy}`}
        >
          <div className="grid gap-3 p-4" data-testid={`portal-${r.kind}`}>
            {r.gstin && <p className="text-muted-foreground">GSTIN {r.gstin}</p>}
            {r.pan && <p className="text-muted-foreground">PAN {r.pan}</p>}
            {r.kind === 'gstr2b' && <Gstr2b summary={r.summary} />}
            {r.kind === 'gstr1' && <Gstr1 summary={r.summary} />}
            {r.kind === 'gstr3b' && <Gstr3bCheckSection companyId={companyId} read={r} />}
            {r.kind === 'gstr3b' && <Gstr3b summary={r.summary} />}
            {r.kind === 'form26as' && <Form26as summary={r.summary} />}
            {r.kind === 'salary_register' && (
              <p>
                {plural(r.summary.employees, 'employee')}, gross wages {money(r.summary.grossPaise)}. The ECR and ESIC files are on the Payroll tab.
              </p>
            )}
            {r.kind === 'itr' && <Itr summary={r.summary} />}
            {r.kind === 'not_read' && <p>This file is stored but not read. {r.summary.reason}</p>}
          </div>
        </Panel>
      ))}
    </div>
  )
}

const money = (p: number) => formatRupees(p)

const itrLabels: Record<string, string> = {
  revenue_from_operations: 'Revenue from operations',
  purchases: 'Purchases',
  profit_before_tax: 'Profit before tax',
  total_assets: 'Total assets',
}

// Itr shows the figures read from a filed ITR-6 (whole rupees); the Reconciliation tab compares them with the books.
function Itr({ summary }: { summary: { assessmentYear: string; pan: string; rupees: Record<string, number> } }) {
  return (
    <div className="grid gap-2">
      <p>
        Assessment year {summary.assessmentYear}, PAN {summary.pan}. Compared with the trial balance on the Reconciliation tab.
      </p>
      <Table data-testid="itr-figures">
        <TableBody>
          {Object.entries(itrLabels)
            .filter(([k]) => k in summary.rupees)
            .map(([k, label]) => (
              <TableRow key={k}>
                <TableCell>{label}</TableCell>
                <TableCell className="text-right tabular-nums">{money(summary.rupees[k] * 100)}</TableCell>
              </TableRow>
            ))}
        </TableBody>
      </Table>
    </div>
  )
}

function TaxCells({ t }: { t: PortalTaxes }) {
  return (
    <>
      <TableCell className="text-right tabular-nums">{money(t.taxablePaise)}</TableCell>
      <TableCell className="text-right tabular-nums">{money(t.igstPaise)}</TableCell>
      <TableCell className="text-right tabular-nums">{money(t.cgstPaise)}</TableCell>
      <TableCell className="text-right tabular-nums">{money(t.sgstPaise)}</TableCell>
      <TableCell className="text-right tabular-nums">{money(t.cessPaise)}</TableCell>
    </>
  )
}

function TaxHeads() {
  return (
    <>
      <TableHead className="text-right">Taxable value</TableHead>
      <TableHead className="text-right">Integrated tax</TableHead>
      <TableHead className="text-right">Central tax</TableHead>
      <TableHead className="text-right">State/UT tax</TableHead>
      <TableHead className="text-right">Cess</TableHead>
    </>
  )
}

const sectionName: Record<string, string> = {
  b2b: 'B2B invoices',
  b2ba: 'B2B invoices, amended',
  cdnr: 'Credit and debit notes',
  cdnra: 'Credit and debit notes, amended',
  isd: 'ISD credits',
  isda: 'ISD credits, amended',
  impg: 'Import of goods',
  impgsez: 'Import of goods from SEZ',
  ecom: 'E-commerce supplies',
  ecoma: 'E-commerce supplies, amended',
}
const partName: Record<string, string> = { docdata: '', docRejdata: ' (rejected in IMS)', itcrev: ' (ITC reversal)' }

function Gstr2b({ summary }: { summary: Gstr2bSummary }) {
  return (
    <>
      <p>Generated on the portal on {formatDate(summary.generated)}. Totals are the documents' own figures.</p>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Section</TableHead>
            <TableHead className="text-right">Documents</TableHead>
            <TaxHeads />
          </TableRow>
        </TableHeader>
        <TableBody>
          {summary.sections.map((s) => (
            <TableRow key={`${s.part}.${s.section}`}>
              <TableCell>{(sectionName[s.section] ?? s.section) + partName[s.part]}</TableCell>
              <TableCell className="text-right tabular-nums">{s.count}</TableCell>
              <TaxCells t={s} />
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {summary.unread.length > 0 && (
        <p className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
          Not read: {summary.unread.join(', ')}. This app does not know these sections yet.
        </p>
      )}
    </>
  )
}

function Gstr1({ summary }: { summary: Gstr1Summary }) {
  return (
    <>
      <p>
        {plural(summary.b2bInvoices, 'B2B invoice')} and {plural(summary.unregisteredGroups, 'group')} of sales to unregistered
        customers. It is compared with the books on the GSTR-1 reconciliation tab.
      </p>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>B2B invoices</TableHead>
            <TaxHeads />
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow>
            <TableCell>Total</TableCell>
            <TaxCells t={summary.b2b} />
          </TableRow>
        </TableBody>
      </Table>
    </>
  )
}

const tableTitle: Record<string, string> = {
  '3.1': '3.1 Outward supplies and inward supplies liable to reverse charge',
  '3.1.1': '3.1.1 Supplies notified under section 9(5)',
  '3.2': '3.2 Inter-State supplies to unregistered persons, composition taxable persons and UIN holders',
  '4': '4 Eligible ITC',
  '5': '5 Exempt, nil-rated and non-GST inward supplies',
  '5.1': '5.1 Interest and late fee',
  '6.1': '6.1 Payment of tax',
}
const columnName: Record<string, string> = {
  taxable: 'Taxable value',
  igst: 'Integrated tax',
  cgst: 'Central tax',
  sgst: 'State/UT tax',
  cess: 'Cess',
  inter: 'Inter-State',
  intra: 'Intra-State',
  payable: 'Tax payable',
  itc_igst: 'ITC: integrated',
  itc_cgst: 'ITC: central',
  itc_sgst: 'ITC: State/UT',
  itc_cess: 'ITC: cess',
  cash: 'Paid in cash',
  interest: 'Interest',
  late_fee: 'Late fee',
}

function Gstr3b({ summary }: { summary: Gstr3bSummary }) {
  const tables = [...new Set(summary.cells.map((c) => c.table))]
  return (
    <>
      <p className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
        Read from the layout of the notified form. Check these figures against the PDF until the reader has been checked on
        a real filed GSTR-3B.
        {summary.blanks > 0 && ` ${summary.blanks} cells were blank or not found; they are highlighted and left empty.`}
        {summary.notFound.length > 0 && ` Not found in the PDF: ${summary.notFound.join(', ')}.`}
      </p>
      {tables.map((t) => (
        <Gstr3bTable key={t} title={tableTitle[t] ?? t} cells={summary.cells.filter((c) => c.table === t)} />
      ))}
    </>
  )
}

function Gstr3bTable({ title, cells }: { title: string; cells: Gstr3bCell[] }) {
  const columns = [...new Set(cells.map((c) => c.column))]
  const rows = [...new Set(cells.map((c) => `${c.row}|${c.place ?? ''}`))]
  return (
    <div className="grid gap-1">
      <h3 className="text-sm font-semibold">{title}</h3>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Row</TableHead>
            {columns.map((c) => (
              <TableHead key={c} className="text-right">
                {columnName[c] ?? c}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((key) => {
            const [row, place] = key.split('|')
            const inRow = cells.filter((c) => c.row === row && (c.place ?? '') === place)
            const label = inRow.find((c) => c.label)?.label || row
            return (
              <TableRow key={key}>
                <TableCell className="max-w-96 whitespace-normal">{place ? `${label} · ${place}` : label}</TableCell>
                {columns.map((col) => {
                  const cell = inRow.find((c) => c.column === col)
                  if (!cell) return <TableCell key={col} />
                  if (cell.paise === null) {
                    return (
                      <TableCell key={col} className="bg-caution-soft text-right text-caution" data-testid="blank-cell">
                        blank
                      </TableCell>
                    )
                  }
                  return (
                    <TableCell key={col} className="text-right tabular-nums">
                      {money(cell.paise)}
                    </TableCell>
                  )
                })}
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}

function Form26as({ summary }: { summary: Form26asSummary }) {
  const unread = Object.entries(summary.unreadParts)
  return (
    <>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Part</TableHead>
            <TableHead>Deductor or collector</TableHead>
            <TableHead>TAN</TableHead>
            <TableHead className="text-right">Entries</TableHead>
            <TableHead className="text-right">Amount paid or credited</TableHead>
            <TableHead className="text-right">Tax deducted or collected</TableHead>
            <TableHead className="text-right">Deposited</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {summary.deductors.map((d, i) => (
            <TableRow key={i}>
              <TableCell>{d.part === 'I' ? 'I (TDS)' : 'VI (TCS)'}</TableCell>
              <TableCell>{d.name}</TableCell>
              <TableCell>{d.tan}</TableCell>
              <TableCell className="text-right tabular-nums">{d.entries}</TableCell>
              <TableCell className="text-right tabular-nums">{money(d.amountPaise)}</TableCell>
              <TableCell className="text-right tabular-nums">{money(d.taxPaise)}</TableCell>
              <TableCell className="text-right tabular-nums">{money(d.depositedPaise)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {summary.deductors.length === 0 && <p>Parts I and VI have no transactions.</p>}
      {unread.length > 0 && (
        <p className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
          Not read yet: {unread.map(([part, n]) => `Part ${part} (${n} ${n === 1 ? 'line' : 'lines'})`).join(', ')}.
        </p>
      )}
    </>
  )
}

// plural writes a count with its noun: "1 group", "2 groups".
function plural(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? '' : 's'}`
}

const originText = { read: 'read', corrected: 'corrected', typed: 'typed' } as const

// Gstr3bCheckSection: the figures read from a filed GSTR-3B PDF are checked by a person beside
// the PDF before reconciliation uses them; when the layout was not recognised, they are typed in.
// Each figure is recorded as read, corrected or typed.
function Gstr3bCheckSection({ companyId, read }: { companyId: number; read: Extract<PortalRead, { kind: 'gstr3b' }> }) {
  const [open, setOpen] = useState(false)
  const c = read.check
  return (
    <div className="grid gap-2" data-testid="gstr3b-check">
      {read.summary.notRecognised && (
        <p className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
          The PDF's layout was not recognised ({read.summary.notRecognised}). Type the figures in from the PDF.
        </p>
      )}
      <p>
        {c
          ? `Checked by ${c.checkedBy} on ${formatDate(c.checkedAt.slice(0, 10))} for GSTIN ${c.gstin}: ${c.read} as read, ${c.corrected} corrected, ${c.typed} typed.`
          : 'Not checked yet: reconciliation uses these figures only after a person checks them against the PDF.'}
      </p>
      <div>
        <Button type="button" variant="outline" onClick={() => setOpen(!open)}>
          {open ? 'Close the check' : read.summary.notRecognised && !c ? 'Type the figures in' : 'Check the figures beside the PDF'}
        </Button>
      </div>
      {open && <Gstr3bCheckForm companyId={companyId} read={read} onDone={() => setOpen(false)} />}
    </div>
  )
}

function Gstr3bCheckForm({ companyId, read, onDone }: { companyId: number; read: Extract<PortalRead, { kind: 'gstr3b' }>; onDone: () => void }) {
  const queryClient = useQueryClient()
  const start = read.check?.cells ?? read.summary.cells
  const key = (c: Gstr3bCell) => `${c.table}|${c.row}|${c.column}|${c.place ?? ''}`
  const readValue = new Map(read.summary.cells.map((c) => [key(c), c.paise]))
  const [text, setText] = useState<Record<string, string>>(() =>
    Object.fromEntries(start.map((c) => [key(c), c.paise === null ? '' : formatRupees(c.paise).replace('₹', '')])),
  )
  const company = useQuery({ queryKey: ['company', companyId], queryFn: () => api.companyDetails(companyId), enabled: !read.gstin })
  const [gstin, setGstin] = useState(read.check?.gstin ?? '')
  const [error, setError] = useState('')
  const save = useMutation({
    mutationFn: (cells: Gstr3bCell[]) => api.checkGstr3b(companyId, read.id, { gstin, cells }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['portal', companyId] })
      onDone()
    },
    onError: (e) => setError(e instanceof FieldErrors ? Object.values(e.errors).join(' ') : e.message),
  })
  const submit = () => {
    const cells: Gstr3bCell[] = []
    for (const c of read.summary.cells) {
      const t = (text[key(c)] ?? '').trim()
      const paise = t === '' ? null : parsePaise(t)
      if (t !== '' && (paise === null || paise < 0)) {
        setError(`${tableTitle[c.table] ?? c.table}, ${c.label || c.row}, ${columnName[c.column] ?? c.column}: enter rupees such as 1,000.00, or leave it empty.`)
        return
      }
      cells.push({ ...c, paise })
    }
    setError('')
    save.mutate(cells)
  }
  const tables = [...new Set(read.summary.cells.map((c) => c.table))]
  return (
    <div className="grid gap-3 lg:grid-cols-2">
      <iframe
        title="The filed GSTR-3B PDF"
        src={`/api/companies/${companyId}/document-files/${read.documentId}/content`}
        className="h-[75vh] w-full rounded-md border"
      />
      <form className="grid max-h-[75vh] content-start gap-3 overflow-y-auto pr-1" onSubmit={(e) => { e.preventDefault(); submit() }} aria-label="Check the GSTR-3B figures">
        {!read.gstin && (
          <label className="grid gap-1.5">
            <span className="font-medium">GSTIN of this return</span>
            <select className={selectClass} value={gstin} onChange={(e) => setGstin(e.target.value)} aria-label="GSTIN of this return">
              <option value="">Select…</option>
              {company.data?.gstins.map((g) => (
                <option key={g.gstin} value={g.gstin}>
                  {g.gstin}
                </option>
              ))}
            </select>
          </label>
        )}
        {tables.map((t) => (
          <fieldset key={t} className="grid gap-1.5">
            <legend className="text-sm font-semibold">{tableTitle[t] ?? t}</legend>
            {read.summary.cells
              .filter((c) => c.table === t)
              .map((c) => {
                const k = key(c)
                const was = readValue.get(k) ?? null
                const now = (text[k] ?? '').trim() === '' ? null : parsePaise(text[k])
                const origin = was === null ? (now === null ? '' : originText.typed) : now === was ? originText.read : originText.corrected
                const label = `${c.label || c.row}${c.place ? ` · ${c.place}` : ''} — ${columnName[c.column] ?? c.column}`
                return (
                  <label key={k} className="grid grid-cols-[1fr_9rem_5rem] items-center gap-2 text-[13px]">
                    <span>{label}</span>
                    <Input
                      aria-label={`${t} ${label}`}
                      inputMode="decimal"
                      value={text[k] ?? ''}
                      className={was === null && now === null ? 'bg-caution-soft text-right' : 'text-right'}
                      onChange={(e) => setText({ ...text, [k]: e.target.value })}
                    />
                    <span className="text-muted-foreground">{origin}</span>
                  </label>
                )
              })}
          </fieldset>
        ))}
        {error && <p role="alert" className="text-destructive">{error}</p>}
        <div className="sticky bottom-0 bg-card py-2">
          <Button type="submit" disabled={save.isPending}>
            Save the checked figures
          </Button>
        </div>
      </form>
    </div>
  )
}
