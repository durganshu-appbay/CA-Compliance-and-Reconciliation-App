import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { PortalResult } from '@/components/PortalResult'
import { ErrorState, LoadingRows, Panel } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { type CsiFile, FieldErrors, type TdsChallan, type TdsDeductor, type TdsSettings, api, sendFile } from '@/lib/api'
import { formatDate } from '@/lib/dates'
import { formatRupees, parsePaise } from '@/lib/money'

const selectClass = 'h-9 rounded-md border border-input bg-card px-3 text-sm'

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong.'
}

// TdsPanel is the TDS tab: each TDS ledger's section, the deductor's details, the challans, and
// the quarterly statement Form 140 (old 26Q) with its FVU check.
export function TdsPanel({ companyId }: { companyId: number }) {
  const status = useQuery({ queryKey: ['tally', companyId], queryFn: () => api.tallyStatus(companyId) })
  const [fy, setFy] = useState<string | null>(null)
  const year = fy ?? status.data?.synced[0] ?? ''
  const settings = useQuery({ queryKey: ['tds', companyId, year], queryFn: () => api.tdsSettings(companyId, year), enabled: !!year })

  if (status.isPending) return <LoadingRows label="Loading TDS" />
  if (status.isError) return <ErrorState message="Could not load the books." onRetry={() => status.refetch()} />
  if (status.data.synced.length === 0) {
    return <p className="rounded-lg border bg-card px-4 py-8 text-center text-muted-foreground">Sync a year on the Books tab first.</p>
  }
  return (
    <div className="grid gap-4">
      <div className="flex items-end gap-4 rounded-lg border bg-card px-4 py-3">
        <div className="grid gap-1.5">
          <Label htmlFor="tds-fy">Tax year</Label>
          <select id="tds-fy" className={selectClass} value={year} onChange={(e) => setFy(e.target.value)}>
            {status.data.synced.map((y) => (
              <option key={y}>{y}</option>
            ))}
          </select>
        </div>
        <p className="max-w-2xl text-[13px] text-muted-foreground">
          Form 140 (old 26Q) for tax year 2026-27 onwards, built from the books. What Tally does not hold is entered here. Section
          codes and rates need CA check.
        </p>
      </div>
      {settings.isPending && <LoadingRows label="Loading TDS" />}
      {settings.isError && <ErrorState message={settings.error.message} onRetry={() => settings.refetch()} />}
      {settings.data && (
        <>
          <Sections companyId={companyId} s={settings.data} />
          <DeductorForm key={JSON.stringify(settings.data.deductor)} companyId={companyId} s={settings.data} />
          <Challans companyId={companyId} s={settings.data} />
          <Statement companyId={companyId} fy={year} fvu={settings.data.fvu} />
        </>
      )}
    </div>
  )
}

function Sections({ companyId, s }: { companyId: number; s: TdsSettings }) {
  const queryClient = useQueryClient()
  const save = useMutation({
    mutationFn: ({ guid, section }: { guid: string; section: string }) => api.setTdsSection(companyId, guid, section),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['tds', companyId] }),
  })
  return (
    <Panel title="TDS ledgers and their sections">
      <div className="grid gap-2 p-4">
        {s.ledgers.length === 0 && <p>No ledger has the TDS category. Choose it for the TDS ledgers on the Books tab.</p>}
        {s.ledgers.map((l) => (
          <div key={l.guid} className="flex flex-wrap items-center gap-3">
            <Label htmlFor={`sec-${l.guid}`} className="w-56">
              {l.name}
            </Label>
            <select
              id={`sec-${l.guid}`}
              className={`${selectClass} max-w-xl ${l.section ? '' : 'border-caution-line bg-caution-soft'}`}
              value={l.section}
              onChange={(e) => save.mutate({ guid: l.guid, section: e.target.value })}
            >
              <option value="">Choose the section</option>
              {s.sections.map((o) => (
                <option key={o.code} value={o.code}>
                  {o.label}
                </option>
              ))}
            </select>
          </div>
        ))}
        {save.isError && <p className="text-destructive">{errorText(save.error)}</p>}
      </div>
    </Panel>
  )
}

const field = (label: string, value: string, onChange: (v: string) => void, id: string) => (
  <div className="grid gap-1.5" key={id}>
    <Label htmlFor={id}>{label}</Label>
    <Input id={id} value={value} onChange={(e) => onChange(e.target.value)} />
  </div>
)

function DeductorForm({ companyId, s }: { companyId: number; s: TdsSettings }) {
  const queryClient = useQueryClient()
  const [d, setD] = useState<TdsDeductor>(s.deductor)

  const save = useMutation({
    mutationFn: () => api.saveTdsDeductor(companyId, d),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['tds', companyId] })
      queryClient.invalidateQueries({ queryKey: ['tds-statement', companyId] })
    },
  })
  const set = (k: keyof TdsDeductor) => (v: string) => setD({ ...d, [k]: v })
  const states = (id: string, value: string, onChange: (v: string) => void, label: string) => (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <select id={id} className={selectClass} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Choose</option>
        {s.states.map((o) => (
          <option key={o.code} value={o.code}>
            {o.label}
          </option>
        ))}
      </select>
    </div>
  )
  return (
    <Panel title="Deductor and person responsible" aside={d.saved ? 'Saved' : 'Filled from the company details; not saved yet'}>
      <form
        className="grid gap-4 p-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <div className="grid gap-3 md:grid-cols-3">
          <div className="grid gap-1.5">
            <Label htmlFor="ded-type">Deductor type</Label>
            <select id="ded-type" className={selectClass} value={d.type} onChange={(e) => set('type')(e.target.value)}>
              <option value="">Choose</option>
              <option value="K">Company</option>
              <option value="M">Branch or division of a company</option>
              <option value="F">Firm</option>
              <option value="Q">Individual or HUF</option>
              <option value="P">Association of persons</option>
              <option value="T">Association of persons (trust)</option>
              <option value="B">Body of individuals</option>
              <option value="J">Artificial juridical person</option>
            </select>
          </div>
          {[0, 1, 2, 3, 4].map((i) =>
            field(`Address line ${i + 1}`, d.address[i], (v) => {
              const a = [...d.address] as TdsDeductor['address']
              a[i] = v
              setD({ ...d, address: a })
            }, `ded-addr-${i}`),
          )}
          {states('ded-state', d.state, set('state'), 'State')}
          {field('PIN code', d.pincode, set('pincode'), 'ded-pin')}
          {field('Email', d.email, set('email'), 'ded-email')}
          {field('Phone (digits)', d.phone, set('phone'), 'ded-phone')}
        </div>
        <div className="grid gap-3 md:grid-cols-3">
          {field('Responsible person', d.respName, set('respName'), 'resp-name')}
          {field('Designation', d.respDesignation, set('respDesignation'), 'resp-desig')}
          {field('Their PAN', d.respPan, set('respPan'), 'resp-pan')}
          {field('Their address', d.respAddress, set('respAddress'), 'resp-addr')}
          {states('resp-state', d.respState, set('respState'), 'Their state')}
          {field('Their PIN code', d.respPincode, set('respPincode'), 'resp-pin')}
          {field('Their email', d.respEmail, set('respEmail'), 'resp-email')}
          {field('Their phone (digits)', d.respPhone, set('respPhone'), 'resp-phone')}
        </div>
        <div className="flex items-center gap-3">
          <Button type="submit" disabled={save.isPending}>
            Save details
          </Button>
          {save.isSuccess && <span role="status">Saved</span>}
          {save.isError && <span className="text-destructive">{errorText(save.error)}</span>}
        </div>
      </form>
    </Panel>
  )
}

function Challans({ companyId, s }: { companyId: number; s: TdsSettings }) {
  return (
    <Panel title="Challans (TDS payments in the books)">
      {s.challans.length === 0 ? (
        <p className="p-4">The books have no TDS payment in this year.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Payment</TableHead>
              <TableHead>Ledger</TableHead>
              <TableHead className="text-right">Tax paid</TableHead>
              <TableHead>BSR code, serial, interest, fee, others</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {s.challans.map((c) => (
              <ChallanRow key={c.voucherGuid} companyId={companyId} c={c} />
            ))}
          </TableBody>
        </Table>
      )}
    </Panel>
  )
}

function ChallanRow({ companyId, c }: { companyId: number; c: TdsChallan }) {
  const queryClient = useQueryClient()
  const [bsr, setBsr] = useState(c.bsr)
  const [serial, setSerial] = useState(c.serial)
  const [money, setMoney] = useState([c.interestPaise, c.feePaise, c.othersPaise].map((p) => formatRupees(p).replace('₹', '')))
  const [bad, setBad] = useState(false)
  const save = useMutation({
    mutationFn: (p: number[]) =>
      api.saveTdsChallan(companyId, c.voucherGuid, { bsr, serial, interestPaise: p[0], feePaise: p[1], othersPaise: p[2] }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['tds', companyId] })
      queryClient.invalidateQueries({ queryKey: ['tds-statement', companyId] })
    },
  })
  const missing = !c.bsr || !c.serial
  return (
    <TableRow className={missing ? 'bg-caution-soft' : undefined}>
      <TableCell>
        {c.voucher}
        <div className="text-xs text-muted-foreground">{formatDate(c.date.slice(0, 10))}</div>
      </TableCell>
      <TableCell>{c.ledger}</TableCell>
      <TableCell className="text-right tabular-nums">{formatRupees(c.amountPaise)}</TableCell>
      <TableCell>
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            const p = money.map(parsePaise)
            setBad(p.some((x) => x === null))
            if (!p.some((x) => x === null)) save.mutate(p as number[])
          }}
        >
          <Input aria-label={`BSR code for ${c.voucher}`} className="h-8 w-24" value={bsr} onChange={(e) => setBsr(e.target.value)} placeholder="BSR" />
          <Input aria-label={`Challan serial for ${c.voucher}`} className="h-8 w-20" value={serial} onChange={(e) => setSerial(e.target.value)} placeholder="Serial" />
          {['Interest', 'Fee', 'Others'].map((l, i) => (
            <Input
              key={l}
              aria-label={`${l} for ${c.voucher}`}
              className="h-8 w-24 text-right"
              value={money[i]}
              onChange={(e) => setMoney(money.map((m, j) => (j === i ? e.target.value : m)))}
            />
          ))}
          <Button type="submit" size="sm" disabled={save.isPending}>
            Save
          </Button>
          {save.isSuccess && <span role="status">Saved</span>}
          {bad && <span className="text-destructive">Amounts such as 0.00</span>}
          {save.isError && <span className="text-destructive">{errorText(save.error)}</span>}
        </form>
      </TableCell>
    </TableRow>
  )
}

function Statement({ companyId, fy, fvu }: { companyId: number; fy: string; fvu: boolean }) {
  const [quarter, setQuarter] = useState('Q1')
  const st = useQuery({ queryKey: ['tds-statement', companyId, fy, quarter], queryFn: () => api.tdsStatement(companyId, fy, quarter) })
  const check = useMutation({ mutationFn: () => api.tdsValidate(companyId, fy, quarter) })
  return (
    <Panel title="Form 140 (quarterly TDS statement)">
      <div className="grid gap-3 p-4" data-testid="form140">
        <div className="flex items-end gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="tds-quarter">Quarter</Label>
            <select id="tds-quarter" className={selectClass} value={quarter} onChange={(e) => setQuarter(e.target.value)}>
              {['Q1', 'Q2', 'Q3', 'Q4'].map((q) => (
                <option key={q}>{q}</option>
              ))}
            </select>
          </div>
          {st.data?.ready && (
            <Button asChild variant="outline">
              <a href={api.tdsStatementUrl(companyId, fy, quarter)}>Download Form 140 file</a>
            </Button>
          )}
        </div>
        {st.isPending && <LoadingRows label="Preparing the statement" rows={2} />}
        {st.isError && <ErrorState message={st.error.message} onRetry={() => st.refetch()} />}
        {st.data && st.data.problems.length > 0 && (
          <div className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
            <p className="font-medium">The file waits for:</p>
            <ul className="list-disc pl-5">
              {st.data.problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          </div>
        )}
        {st.data && st.data.notes.length > 0 && (
          <ul className="list-disc pl-5 text-muted-foreground">
            {st.data.notes.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        )}
        {st.data && st.data.lines.length > 0 && (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Deduction</TableHead>
                <TableHead>Deductee</TableHead>
                <TableHead>Section</TableHead>
                <TableHead className="text-right">Amount</TableHead>
                <TableHead className="text-right">TDS</TableHead>
                <TableHead>Paid by</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {st.data.lines.map((l, i) => (
                <TableRow key={i}>
                  <TableCell>{l.voucher}</TableCell>
                  <TableCell>
                    {l.party} <span className="text-muted-foreground">{l.pan || 'no PAN'}</span>
                  </TableCell>
                  <TableCell>{l.section || <span className="text-caution">not chosen</span>}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatRupees(l.amountPaise)}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatRupees(l.taxPaise)}</TableCell>
                  <TableCell>{l.challan}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {st.data && st.data.unpaid.length > 0 && (
          <p className="rounded-md border border-caution-line bg-caution-soft px-3 py-2">
            Not yet paid, so not in this statement:{' '}
            {st.data.unpaid.map((u) => `${u.voucher} (${formatRupees(u.taxPaise)})`).join(', ')}.
          </p>
        )}
        {st.data && <ChallanFile companyId={companyId} fy={fy} quarter={quarter} csi={st.data.csi} howTo={st.data.howToCsi} />}
        {st.data?.ready && (
          <div className="grid gap-2 border-t pt-3">
            {fvu ? (
              <>
                <div className="flex flex-wrap items-center gap-3">
                  <Button variant="outline" disabled={check.isPending} onClick={() => check.mutate()}>
                    {check.isPending ? 'Checking…' : 'Check with FVU'}
                  </Button>
                  <span className="text-muted-foreground">
                    Checks the file with the government's FVU, with the quarter's challan file when it is uploaded.
                  </span>
                </div>
                {check.isError && <p className="text-destructive">{errorText(check.error)}</p>}
                {check.data && (
                  <div role="status" className="grid gap-1 rounded-md border px-3 py-2">
                    {check.data.valid && <p>FVU accepted the file and made the upload file.</p>}
                    {!check.data.valid && (check.data.errors?.length ?? 0) === 0 && <p>{check.data.note}</p>}
                    {check.data.missing && <p className="text-caution">{check.data.missing}</p>}
                    {(check.data.errors?.length ?? 0) > 0 && (
                      <ul className="list-disc pl-5" data-testid="fvu-errors">
                        {check.data.errors!.map((e, i) => (
                          <li key={i}>
                            <span className="text-destructive">{e.plain || e.message}</span>
                            <span className="text-[12px] text-muted-foreground">
                              {' '}
                              ({e.code ? `${e.code}: ` : ''}
                              {e.plain ? e.message : ''}
                              {e.line ? `${e.plain ? '; ' : ''}line ${e.line}` : ''})
                            </span>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </>
            ) : (
              <p className="text-muted-foreground">
                FVU is not set up on this server (CA_FVU_DIR). Check the downloaded file with the government's FVU before filing.
              </p>
            )}
            <PortalResult companyId={companyId} kind="tds" period={`${fy} ${quarter}`} />
          </div>
        )}
      </div>
    </Panel>
  )
}

// ChallanFile is the quarter's challan file (.csi), downloaded from the e-filing portal for the
// company's TAN and uploaded here; FVU checks the statement's challans against it.
function ChallanFile({ companyId, fy, quarter, csi, howTo }: { companyId: number; fy: string; quarter: string; csi: CsiFile | null; howTo: string }) {
  const queryClient = useQueryClient()
  const [error, setError] = useState('')
  const upload = useMutation({
    mutationFn: (file: File) => sendFile(`/companies/${companyId}/tds/csi?fy=${fy}&quarter=${quarter}`, file, () => {}),
    onSuccess: () => {
      setError('')
      void queryClient.invalidateQueries({ queryKey: ['tds-statement', companyId, fy, quarter] })
    },
    onError: (e) => setError(e instanceof FieldErrors ? Object.values(e.errors).join(' ') : errorText(e)),
  })
  return (
    <div className="grid gap-2 border-t pt-3" data-testid="challan-file">
      {csi ? (
        <p>
          Challan file for {quarter}: {csi.name} ({csi.uploadedBy}, {formatDate(csi.uploadedAt.slice(0, 10))}).
        </p>
      ) : (
        <p className="text-caution">No challan file (.csi) is uploaded for {quarter}. {howTo}</p>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Input
          type="file"
          accept=".csi"
          aria-label="Upload the challan file (.csi)"
          className="w-80"
          disabled={upload.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) upload.mutate(file)
            e.target.value = ''
          }}
        />
      </div>
      {error && <p role="alert" className="text-destructive">{error}</p>}
    </div>
  )
}
