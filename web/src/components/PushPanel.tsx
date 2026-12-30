import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { DateInput } from '@/components/DateInput'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, type PushEntry, type PushProposal, type PushResult, type PushView } from '@/lib/api'
import { formatDate } from '@/lib/dates'
import { formatRupees, parsePaise } from '@/lib/money'
import { selectClass } from '@/lib/styles'

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

const statusLabels: Record<PushEntry['status'], string> = {
  proposed: 'Waiting for the CA',
  approved: 'Approved, not pushed',
  pushed: 'Pushed, not confirmed yet',
  confirmed: 'In Tally (confirmed)',
  discarded: 'Discarded',
}

// PushPanel is the Push to Tally tab (plan 2.4): anyone proposes an entry on Tally's ledgers; the
// CA reads the exact XML, approves and pushes it; the app logs Tally's answer, pulls the books
// again to confirm it, and reconciles the finding it corrects again. The server enforces who may.
export function PushPanel({ companyId }: { companyId: number }) {
  const view = useQuery({ queryKey: ['push', companyId], queryFn: () => api.pushView(companyId) })
  const me = useQuery({ queryKey: ['me'], queryFn: api.me })
  const isCA = me.data?.role === 'ca'
  if (view.isPending) return <LoadingRows label="Loading the entries for Tally" />
  if (view.isError) return <ErrorState message={errorText(view.error)} onRetry={() => view.refetch()} />
  const v = view.data
  return (
    <div className="grid gap-4">
      <p className="max-w-3xl text-[13px] text-muted-foreground">
        Entries are created in Tally only after the CA approves them. The preview shows exactly what is sent; each voucher
        carries its tag (such as CA-PUSH-1) in the narration so it can be found and reversed in Tally. After a push the
        books are pulled again to confirm it, and the finding it corrects is reconciled again.
        {!isCA && ' Only the CA can approve and push.'}
      </p>
      {v.ledgers.length === 0 ? (
        <p>Sync the books from Tally on the Books tab first: entries use the ledgers Tally has.</p>
      ) : (
        <NewEntry companyId={companyId} v={v} />
      )}
      {v.entries.map((e) => (
        <EntryCard key={e.id} companyId={companyId} e={e} isCA={isCA} findings={v.findings} />
      ))}
    </div>
  )
}

type Row = { ledger: string; debit: string; credit: string }
const emptyRow = (): Row => ({ ledger: '', debit: '', credit: '' })

function NewEntry({ companyId, v }: { companyId: number; v: PushView }) {
  const queryClient = useQueryClient()
  const [findingId, setFindingId] = useState('')
  const [type, setType] = useState('Journal')
  const [date, setDate] = useState('')
  const [reference, setReference] = useState('')
  const [referenceDate, setReferenceDate] = useState('')
  const [party, setParty] = useState('')
  const [narration, setNarration] = useState('')
  const [rows, setRows] = useState<Row[]>([emptyRow(), emptyRow()])

  // Each row is a debit or a credit; the line's amount is signed as Tally signs it.
  const lines = rows.map((r) => {
    const dr = r.debit.trim() ? parsePaise(r.debit) : 0
    const cr = r.credit.trim() ? parsePaise(r.credit) : 0
    return { ledger: r.ledger, dr, cr }
  })
  const unreadable = lines.some((l) => l.dr === null || l.cr === null)
  const totalDr = lines.reduce((s, l) => s + (l.dr ?? 0), 0)
  const totalCr = lines.reduce((s, l) => s + (l.cr ?? 0), 0)

  const propose = useMutation({
    mutationFn: () => {
      const p: PushProposal = {
        findingId: findingId ? Number(findingId) : null,
        type,
        date,
        reference,
        referenceDate,
        party,
        narration,
        lines: lines.filter((l) => l.ledger).map((l) => ({ ledger: l.ledger, paise: (l.cr ?? 0) - (l.dr ?? 0) })),
      }
      return api.proposePush(companyId, p)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['push', companyId] })
      setRows([emptyRow(), emptyRow()])
      setReference('')
      setReferenceDate('')
      setNarration('')
      setFindingId('')
    },
  })
  const setRow = (i: number, k: keyof Row, value: string) => setRows(rows.map((r, j) => (j === i ? { ...r, [k]: value } : r)))

  return (
    <Panel title="Propose an entry for Tally">
      <form
        className="grid gap-4 p-4"
        onSubmit={(e) => {
          e.preventDefault()
          propose.mutate()
        }}
      >
        <div className="grid gap-1.5">
          <Label htmlFor="push-finding">Finding it corrects</Label>
          <select id="push-finding" className={selectClass} value={findingId} onChange={(e) => setFindingId(e.target.value)}>
            <option value="">None</option>
            {v.findings.map((f) => (
              <option key={f.id} value={f.id}>
                {f.period} · {f.message}
              </option>
            ))}
          </select>
        </div>
        <div className="grid gap-3 md:grid-cols-3">
          <div className="grid gap-1.5">
            <Label htmlFor="push-type">Voucher type</Label>
            <select id="push-type" className={selectClass} value={type} onChange={(e) => setType(e.target.value)}>
              {v.voucherTypes.map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="push-date">Date</Label>
            <DateInput id="push-date" value={date} onChange={setDate} label="the date" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="push-party">Party ledger</Label>
            <select id="push-party" className={selectClass} value={party} onChange={(e) => setParty(e.target.value)}>
              <option value="">None</option>
              {v.ledgers.map((l) => (
                <option key={l}>{l}</option>
              ))}
            </select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="push-ref">Reference (supplier's invoice number)</Label>
            <Input id="push-ref" value={reference} onChange={(e) => setReference(e.target.value)} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="push-refdate">Reference date</Label>
            <DateInput id="push-refdate" value={referenceDate} onChange={setReferenceDate} label="the reference date" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="push-narration">Narration</Label>
            <Input id="push-narration" value={narration} onChange={(e) => setNarration(e.target.value)} />
          </div>
        </div>
        <Table data-testid="push-lines">
          <TableHeader>
            <TableRow>
              <TableHead>Ledger</TableHead>
              <TableHead className="w-44">Debit (₹)</TableHead>
              <TableHead className="w-44">Credit (₹)</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((r, i) => (
              <TableRow key={i}>
                <TableCell>
                  <select
                    aria-label={`Ledger of line ${i + 1}`}
                    className={selectClass}
                    value={r.ledger}
                    onChange={(e) => setRow(i, 'ledger', e.target.value)}
                  >
                    <option value="">Choose the ledger</option>
                    {v.ledgers.map((l) => (
                      <option key={l}>{l}</option>
                    ))}
                  </select>
                </TableCell>
                <TableCell>
                  <Input aria-label={`Debit of line ${i + 1}`} inputMode="decimal" value={r.debit} onChange={(e) => setRow(i, 'debit', e.target.value)} />
                </TableCell>
                <TableCell>
                  <Input aria-label={`Credit of line ${i + 1}`} inputMode="decimal" value={r.credit} onChange={(e) => setRow(i, 'credit', e.target.value)} />
                </TableCell>
              </TableRow>
            ))}
            <TableRow>
              <TableCell className="text-muted-foreground">
                {unreadable
                  ? 'An amount is not a number.'
                  : totalDr === totalCr
                    ? 'Debits and credits agree.'
                    : `Debits and credits differ by ${formatRupees(Math.abs(totalDr - totalCr))}.`}
              </TableCell>
              <TableCell className="tabular-nums">{formatRupees(totalDr)}</TableCell>
              <TableCell className="tabular-nums">{formatRupees(totalCr)}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <div className="flex flex-wrap items-center gap-3">
          <Button type="button" variant="outline" onClick={() => setRows([...rows, emptyRow()])}>
            Add a line
          </Button>
          <Button type="submit" disabled={propose.isPending}>
            Propose the entry
          </Button>
          {propose.isError && <p className="text-destructive">{errorText(propose.error)}</p>}
        </div>
      </form>
    </Panel>
  )
}

function EntryCard({ companyId, e, isCA, findings }: { companyId: number; e: PushEntry; isCA: boolean; findings: PushView['findings'] }) {
  const queryClient = useQueryClient()
  const [showXML, setShowXML] = useState(false)
  const [result, setResult] = useState<PushResult | null>(null)
  const preview = useQuery({
    queryKey: ['push-preview', companyId, e.id],
    queryFn: () => api.pushPreview(companyId, e.id),
    enabled: showXML,
  })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['push', companyId] })
  const act = useMutation({
    mutationFn: async (what: 'approve' | 'discard' | 'send') => {
      if (what === 'approve') return api.approvePush(companyId, e.id)
      if (what === 'discard') return api.discardPush(companyId, e.id)
      setResult(await api.sendPush(companyId, e.id))
    },
    onSettled: refresh,
  })
  const finding = findings.find((f) => f.id === e.findingId)
  const open = e.status === 'proposed' || e.status === 'approved'

  return (
    <Panel
      id={`push-${e.id}`}
      title={
        <span className="flex flex-wrap items-center gap-2">
          {e.tag} · {e.type} of {formatDate(e.date)}
          {e.reference && ` · ${e.reference}`}
          <Badge variant={e.status === 'confirmed' ? 'default' : 'outline'}>{statusLabels[e.status]}</Badge>
        </span>
      }
      aside={`Proposed by ${e.proposedBy}${e.approvedBy ? ` · approved by ${e.approvedBy}` : ''}`}
    >
      <div className="grid gap-3 p-4" data-testid={`push-entry-${e.id}`}>
        {e.narration && <p>{e.narration}</p>}
        {e.findingId !== null && <p className="text-muted-foreground">Corrects: {finding ? finding.message : `finding ${e.findingId}`}</p>}
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Ledger</TableHead>
              <TableHead className="text-right">Debit</TableHead>
              <TableHead className="text-right">Credit</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {e.lines.map((l, i) => (
              <TableRow key={i}>
                <TableCell>
                  {l.ledger}
                  {l.ledger === e.party && <span className="text-muted-foreground"> (party)</span>}
                </TableCell>
                <TableCell className="text-right tabular-nums">{l.paise < 0 ? formatRupees(-l.paise) : ''}</TableCell>
                <TableCell className="text-right tabular-nums">{l.paise > 0 ? formatRupees(l.paise) : ''}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <div className="flex flex-wrap items-center gap-2">
          {e.status !== 'discarded' && e.status !== 'confirmed' && (
            <Button variant="outline" onClick={() => setShowXML(!showXML)}>
              {showXML ? 'Hide the preview' : 'Preview what Tally gets'}
            </Button>
          )}
          {isCA && e.status === 'proposed' && (
            <Button onClick={() => act.mutate('approve')} disabled={act.isPending}>
              Approve
            </Button>
          )}
          {isCA && (e.status === 'approved' || e.status === 'pushed') && (
            <Button onClick={() => act.mutate('send')} disabled={act.isPending}>
              {e.status === 'approved' ? 'Push to Tally' : 'Confirm again'}
            </Button>
          )}
          {open && (isCA || e.status === 'proposed') && (
            <Button variant="outline" onClick={() => act.mutate('discard')} disabled={act.isPending}>
              Discard
            </Button>
          )}
          {act.isPending && <span className="text-muted-foreground">Working…</span>}
        </div>
        {act.isError && (
          <p role="alert" className="text-destructive">
            {errorText(act.error)}
          </p>
        )}
        {result && (
          <p role="status">
            {result.confirmed ? 'The voucher is in Tally: the books were pulled again and it is there.' : 'Tally created the voucher, but the books pulled again do not show it yet. Confirm again later.'}
            {result.rerun &&
              ` Reconciled again: ${result.rerun.differences} difference${result.rerun.differences === 1 ? '' : 's'} left; the finding is ${result.findingClosed ? 'closed' : 'still open'}.`}
          </p>
        )}
        {showXML && (
          <div className="grid gap-1.5">
            {preview.isPending && <p className="text-muted-foreground">Preparing the preview…</p>}
            {preview.isError && <p className="text-destructive">{errorText(preview.error)}</p>}
            {preview.data && (
              <pre data-testid="push-preview" className="max-h-96 overflow-auto rounded-md border bg-muted p-3 text-xs">
                {preview.data.xml}
              </pre>
            )}
          </div>
        )}
        {e.log.length > 0 && (
          <div>
            <p className="font-medium">Push log</p>
            <ul className="list-disc pl-5" data-testid="push-log">
              {e.log.map((l, i) => (
                <li key={i}>
                  {new Date(l.at).toLocaleString('en-IN')} · {l.user} · {l.outcome}: {l.reply}
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
    </Panel>
  )
}
