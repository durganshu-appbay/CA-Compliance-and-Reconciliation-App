import type { ReactNode } from 'react'
import { createColumnHelper, tableFeatures, useTable } from '@tanstack/react-table'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { Finding, RunWithFindings } from '@/lib/api'
import { formatRupees } from '@/lib/money'

const kindLabels: Record<string, string> = {
  b2b_differs: 'B2B invoice differs',
  b2b_not_filed: 'B2B invoice not in filed return',
  b2b_not_in_books: 'B2B invoice not in books',
  unreg_differs: 'Unregistered sales differ',
  unreg_not_filed: 'Unregistered sales not in filed return',
  unreg_not_in_books: 'Unregistered sales not in books',
  total_differs: 'Month total differs',
  itc_differs: 'Purchase differs from GSTR-2B',
  itc_not_in_2b: 'Purchase not in GSTR-2B',
  itc_not_in_books: 'GSTR-2B document not in books',
  itc_probable_match: 'Probable match, number differs',
  itc_rejected: 'Rejected in IMS',
  itc_not_available: 'ITC not available in GSTR-2B',
  itc_total_differs: 'Month ITC differs',
  itc_unregistered: 'ITC from a party without GSTIN',
  return_differs: 'Return cell differs',
  return_not_filed: 'Not in the filed return',
  prepared_differs: 'Differs from the books now',
  liability_shortfall: 'Tax short on the due date',
  tds_rate_differs: 'TDS differs from the section rate',
  form168_differs: 'TDS differs from Form 168',
  itr_differs: 'ITR figure differs from the books',
  form168_not_in_books: 'In Form 168, not in books',
  form168_not_in_168: 'In books, not in Form 168',
  form168_total_differs: 'Year TDS differs',
}

const stateLabels: Record<string, string> = { new: 'New', open: 'Still open', reopened: 'Reopened' }

// otherSide names the side the books are compared with.
const otherSide: Record<string, string> = {
  gstr1: 'Filed',
  gstr2b: 'GSTR-2B',
  gstr3b: 'Filed',
  prepared_gstr1: 'Prepared',
  prepared_gstr3b: 'Prepared',
  liability: 'Paid by due date',
  tds_rates: 'At section rate',
  form168: 'Form 168',
}

const fieldLabels: Record<string, string> = {
  taxable: 'Taxable value',
  igst: 'IGST',
  cgst: 'CGST',
  sgst: 'SGST',
  cess: 'Cess',
  value: 'Invoice value',
  date: 'Date',
  tax: 'Tax',
  number: 'Number',
  payable: 'Tax payable',
  inter: 'Inter-State',
  intra: 'Intra-State',
}

// percent shows basis points as a percentage by splitting digits: "1800" -> "18", "250" -> "2.5".
function percent(bp: string): string {
  const d = bp.padStart(3, '0')
  const frac = d.slice(-2).replace(/0+$/, '')
  return d.slice(0, -2) + (frac ? `.${frac}` : '')
}

// describeKey turns "GSTIN|NUMBER", "POS|RATE_BP" or "month" into words.
function describeKey(f: Finding): string {
  if (f.key === 'month') return 'Whole month'
  const [a, b] = f.key.split('|')
  if (f.kind.startsWith('b2b')) return `${b}, customer ${a}`
  if (f.kind.startsWith('unreg')) return `Place of supply ${a}, rate ${percent(b)}%`
  return f.message
}

const money = (p: number | null) => (p === null ? '—' : formatRupees(p))

// Amount right-aligns money with figures of equal width, so the columns line up.
function Amount({ children }: { children: ReactNode }) {
  return <div className="text-right tabular-nums">{children}</div>
}

// Only the core features: no sorting or filtering yet.
const features = tableFeatures({})
const col = createColumnHelper<typeof features, Finding>()
function columnsFor(pair: string) {
  return col.columns([
  col.accessor('kind', {
    header: 'Finding',
    cell: (c) => (
      <div className="grid gap-0.5">
        <span>{kindLabels[c.getValue()] ?? c.getValue()}</span>
        <span className="text-xs text-muted-foreground">{stateLabels[c.row.original.state]}</span>
      </div>
    ),
  }),
  col.display({ id: 'what', header: 'What', cell: (c) => <span className="whitespace-normal">{describeKey(c.row.original)}</span> }),
  col.accessor('field', { header: 'Field', cell: (c) => fieldLabels[c.getValue()] ?? c.getValue() }),
  col.accessor('booksPaise', { header: () => <Amount>Books</Amount>, cell: (c) => <Amount>{money(c.getValue())}</Amount> }),
  col.accessor('filedPaise', { header: () => <Amount>{otherSide[pair] ?? 'Filed'}</Amount>, cell: (c) => <Amount>{money(c.getValue())}</Amount> }),
  col.display({
    id: 'difference',
    header: () => <Amount>Differs by</Amount>,
    cell: (c) => {
      const { booksPaise: b, filedPaise: f } = c.row.original
      if (b === null || f === null) return <Amount>{money(b ?? f)}</Amount>
      return <Amount>{formatRupees(Math.abs(b - f))}</Amount> // whole paise: integer subtraction is exact
    },
  }),
  col.display({
    id: 'sources',
    header: 'Sources',
    cell: (c) => (
      <div className="grid gap-1 text-xs text-muted-foreground">
        {c.row.original.booksSource && <span>Books: {c.row.original.booksSource}</span>}
        {c.row.original.filedSource && <span>{otherSide[pair] ?? 'Filed'}: {c.row.original.filedSource}</span>}
        {c.row.original.affects.length > 0 && <span>Affects: {c.row.original.affects.join('; ')}</span>}
      </div>
    ),
  }),
  ])
}

export function FindingsTable({ run }: { run: RunWithFindings }) {
  const differences = run.findings.filter((f) => f.kind !== 'note')
  const notes = run.findings.filter((f) => f.kind === 'note')
  const table = useTable({ features, columns: columnsFor(run.pair), data: differences })

  return (
    <div className="grid grid-cols-1 gap-4">
      <p className="text-[13px] text-muted-foreground">
        GSTIN {run.gstin}, {run.period}. Run by {run.ranBy} on {new Date(run.ranAt).toLocaleString('en-IN')}.{' '}
        <span className="font-medium text-foreground" data-testid="difference-count">
          {differences.length === 0
            ? run.pair === 'gstr1' ? 'The books and the filed return agree.' : 'No differences.'
            : `${differences.length} difference${differences.length === 1 ? '' : 's'}.`}
        </span>
      </p>

      {run.closed.length > 0 && (
        <div className="rounded-lg border bg-card px-4 py-3 text-[13px]" data-testid="closed-findings">
          <p className="font-medium">Closed since the last run: {run.closed.length}</p>
          <ul className="mt-1 list-disc pl-5">
            {run.closed.map((c, i) => (
              <li key={i}>{c.message}</li>
            ))}
          </ul>
        </div>
      )}

      {notes.length > 0 && (
        <div className="rounded-lg border border-backlog-line bg-backlog-soft px-4 py-3 text-[13px]">
          <p className="font-medium">Not compared — check by hand</p>
          <ul className="mt-1 list-disc pl-5">
            {notes.map((n) => (
              <li key={n.id}>{n.message}</li>
            ))}
          </ul>
        </div>
      )}

      {differences.length > 0 && (
        <div className="rounded-lg border bg-card">
        <Table>
          <TableHeader>
            {table.getHeaderGroups().map((hg) => (
              <TableRow key={hg.id}>
                {hg.headers.map((h) => (
                  <TableHead key={h.id}><table.FlexRender header={h} /></TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {table.getRowModel().rows.map((row) => (
              <TableRow key={row.id} title={row.original.message}>
                {row.getAllCells().map((cell) => (
                  <TableCell key={cell.id} className="align-top">
                    <table.FlexRender cell={cell} />
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
        </div>
      )}
    </div>
  )
}
