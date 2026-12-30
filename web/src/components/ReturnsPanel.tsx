import { RecalcNotice } from '@/components/RecalcNotice'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type Company, type PreparedDetail, type PreparedField, api } from '@/lib/api'
import { formatDate, monthLabel } from '@/lib/dates'
import { formatRupees, parsePaise } from '@/lib/money'

const selectClass = 'h-9 rounded-md border border-input bg-card px-3 text-sm'
const formNames: Record<string, string> = { GSTR1: 'GSTR-1', GSTR3B: 'GSTR-3B', PMT06: 'PMT-06' }

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

// ReturnsPanel is the Returns tab: GST forms prepared from the synced books and GSTR-2B.
export function ReturnsPanel({ company }: { company: Company }) {
  const queryClient = useQueryClient()
  const [form, setForm] = useState('GSTR1')
  const [gstin, setGstin] = useState(company.gstins[0] ?? '')
  const [month, setMonth] = useState('')
  const [openId, setOpenId] = useState<number | null>(null)
  const list = useQuery({ queryKey: ['prepared', company.id], queryFn: () => api.preparedForms(company.id) })
  const prepare = useMutation({
    mutationFn: () => api.prepareForm(company.id, form, gstin, month),
    onSuccess: (d) => {
      queryClient.invalidateQueries({ queryKey: ['prepared', company.id] })
      queryClient.setQueryData(['prepared-form', company.id, d.id], d)
      setOpenId(d.id)
    },
  })

  if (company.gstins.length === 0) {
    return <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">This company has no GSTIN.</p>
  }
  return (
    <div className="grid gap-4">
      <Panel title="Prepare a GST form">
        <div className="grid gap-3 p-4">
          <p className="text-muted-foreground">
            Prepared from the books as last synced from Tally and the month's GSTR-2B uploaded on the Documents tab. Figures the
            books cannot give are left blank and highlighted, to be entered by hand. Every mapping needs CA check.
          </p>
          <div className="flex flex-wrap items-end gap-4">
            <div className="grid gap-1.5">
              <Label htmlFor="prep-form">Form</Label>
              <select id="prep-form" className={selectClass} value={form} onChange={(e) => setForm(e.target.value)}>
                <option value="GSTR1">GSTR-1</option>
                <option value="GSTR3B">GSTR-3B</option>
                <option value="PMT06">PMT-06</option>
              </select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="prep-gstin">GSTIN</Label>
              <select id="prep-gstin" className={selectClass} value={gstin} onChange={(e) => setGstin(e.target.value)}>
                {company.gstins.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="prep-month">Month</Label>
              <Input id="prep-month" type="month" value={month} onChange={(e) => setMonth(e.target.value)} className="w-44" />
            </div>
            <Button disabled={!month || prepare.isPending} onClick={() => prepare.mutate()}>
              {prepare.isPending ? 'Preparing…' : 'Prepare'}
            </Button>
          </div>
          {prepare.isError && (
            <p role="alert" className="text-destructive">
              {errorText(prepare.error)}
            </p>
          )}
        </div>
      </Panel>

      {list.isPending && <LoadingRows label="Loading the prepared forms" />}
      {list.isError && <ErrorState message="Could not load the prepared forms." onRetry={() => list.refetch()} />}
      {list.data && list.data.length > 0 && (
        <Panel title="Prepared forms">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Form</TableHead>
                <TableHead>GSTIN</TableHead>
                <TableHead>Month</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="text-right">Blank fields</TableHead>
                <TableHead>Prepared</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.data.map((f) => (
                <TableRow key={f.id} data-state={openId === f.id ? 'selected' : undefined}>
                  <TableCell>{formNames[f.form]}</TableCell>
                  <TableCell>{f.gstin}</TableCell>
                  <TableCell>{monthLabel(f.period)}</TableCell>
                  <TableCell>{f.status === 'draft' ? 'Draft' : 'Under review'}</TableCell>
                  <TableCell className="text-right tabular-nums">{f.blanks}</TableCell>
                  <TableCell>
                    {formatDate(f.preparedAt.slice(0, 10))} by {f.preparedBy}
                  </TableCell>
                  <TableCell>
                    <Button variant="outline" size="sm" onClick={() => setOpenId(f.id)}>
                      Open
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
      )}
      {openId !== null && <PreparedView companyId={company.id} formId={openId} />}
    </div>
  )
}

function PreparedView({ companyId, formId }: { companyId: number; formId: number }) {
  const queryClient = useQueryClient()
  const q = useQuery({ queryKey: ['prepared-form', companyId, formId], queryFn: () => api.preparedForm(companyId, formId) })
  const review = useMutation({
    mutationFn: () => api.sendForReview(companyId, formId),
    onSuccess: (d) => {
      queryClient.setQueryData(['prepared-form', companyId, formId], d)
      queryClient.invalidateQueries({ queryKey: ['prepared', companyId] })
    },
  })
  if (q.isPending) return <LoadingRows label="Loading the form" />
  if (q.isError) return <ErrorState message="Could not load the form." onRetry={() => q.refetch()} />
  const d = q.data
  const sections = [...new Set(d.fields.map((f) => f.section))]
  const fileBlocked = d.form === 'GSTR3B' && d.blanks > 0
  return (
    <Panel
      title={`${formNames[d.form]} · ${monthLabel(d.period)} · ${d.gstin}`}
      aside={`${d.status === 'draft' ? 'Draft' : 'Under review'} · ${d.blanks} blank`}
    >
      <div className="grid gap-4 p-4" data-testid="prepared-form">
        <RecalcNotice reasons={d.recalc} action="prepare the form again" />
        <div className="flex flex-wrap items-center gap-3">
          {d.form !== 'PMT06' &&
            (fileBlocked ? (
              <span className="text-muted-foreground">The GSTR-3B file can be downloaded once every blank field is entered.</span>
            ) : (
              <Button asChild variant="outline">
                <a href={api.preparedFileUrl(companyId, formId)}>Download portal JSON</a>
              </Button>
            ))}
          {d.form === 'PMT06' && <span className="text-muted-foreground">PMT-06 has no file: deposit the amounts by challan.</span>}
          {d.status === 'draft' && (
            <Button disabled={review.isPending} onClick={() => review.mutate()}>
              Send for review
            </Button>
          )}
          {review.isError && <span className="text-destructive">{errorText(review.error)}</span>}
        </div>
        {d.notes.length > 0 && (
          <ul className="list-disc rounded-md border border-caution-line bg-caution-soft py-2 pr-3 pl-7">
            {d.notes.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        )}
        {sections.map((s) => (
          <div key={s} className="grid gap-1">
            <h3 className="text-sm font-semibold">{s}</h3>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Field</TableHead>
                  <TableHead className="text-right">Amount</TableHead>
                  <TableHead>How it was worked out</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {d.fields
                  .filter((f) => f.section === s)
                  .map((f) => (
                    <FieldRow key={f.key} companyId={companyId} form={d} field={f} />
                  ))}
              </TableBody>
            </Table>
          </div>
        ))}
      </div>
    </Panel>
  )
}

function FieldRow({ companyId, form, field }: { companyId: number; form: PreparedDetail; field: PreparedField }) {
  const queryClient = useQueryClient()
  const [text, setText] = useState('')
  const [bad, setBad] = useState(false)
  const save = useMutation({
    mutationFn: (paise: number) => api.setPreparedField(companyId, form.id, field.key, paise),
    onSuccess: (d) => {
      queryClient.setQueryData(['prepared-form', companyId, form.id], d)
      queryClient.invalidateQueries({ queryKey: ['prepared', companyId] })
    },
  })
  const editable = form.status === 'draft' && !field.derived && (field.paise === null || !!field.enteredBy)
  const blank = field.paise === null
  return (
    <TableRow className={blank ? 'bg-caution-soft' : undefined} data-testid={blank ? 'blank-field' : undefined}>
      <TableCell className="max-w-96 whitespace-normal">{field.label}</TableCell>
      <TableCell className="text-right tabular-nums">
        {blank && editable ? (
          <form
            className="flex justify-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              const p = parsePaise(text)
              setBad(p === null)
              if (p !== null) save.mutate(p)
            }}
          >
            <Input
              aria-label={`Amount for ${field.label}`}
              value={text}
              onChange={(e) => setText(e.target.value)}
              className="h-8 w-32 text-right"
              placeholder="₹"
            />
            <Button type="submit" size="sm" disabled={save.isPending}>
              Save
            </Button>
          </form>
        ) : blank ? (
          <span className="text-caution">blank</span>
        ) : (
          formatRupees(field.paise!)
        )}
        {bad && <p className="text-destructive">Type an amount such as 1,500.00</p>}
        {save.isError && <p className="text-destructive">{errorText(save.error)}</p>}
      </TableCell>
      <TableCell className="max-w-96 whitespace-normal text-muted-foreground">
        {field.formula}
        {field.enteredBy && ` · entered by ${field.enteredBy}`}
        {field.sources.length > 0 && (
          <details>
            <summary className="cursor-pointer">
              {field.sources.length} {field.sources.length === 1 ? 'source' : 'sources'}
            </summary>
            <ul className="mt-1 list-disc pl-5">
              {field.sources.map((s, i) => (
                <li key={i}>
                  {s.ref}
                  {s.paise !== 0 && ` · ${formatRupees(s.paise)}`}
                </li>
              ))}
            </ul>
          </details>
        )}
      </TableCell>
    </TableRow>
  )
}
