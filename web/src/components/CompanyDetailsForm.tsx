import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Children, type ReactNode, createContext, isValidElement, useContext, useEffect, useRef, useState } from 'react'
import { Check, CircleCheck, Pencil, Square } from 'lucide-react'
import { Controller, type FieldPath, type UseFormReturn, get, useFieldArray, useForm } from 'react-hook-form'
import { DateInput, dateFormatError, isDate } from '@/components/DateInput'
import { ErrorState, LoadingRows } from '@/components/States'
import { selectClass } from '@/lib/styles'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError, type CompanyDetails, FieldErrors, api, roleLabels } from '@/lib/api'
import { formatDate } from '@/lib/dates'
import { setLeaveGuard } from '@/lib/router'

// The server checks every format and returns errors keyed by field path ("directors.0.din"),
// which are the same names this form uses, so each error shows next to its field.

type Form = UseFormReturn<CompanyDetails>

// The tab opens read-only; Edit turns every field into an input. Fields read this to choose.
const Editing = createContext(false)

// A company just added opens in edit mode: the Companies page marks it here.
const newCompanies = new Set<number>()
export function openNewCompanyForEditing(id: number) {
  newCompanies.add(id)
}

// ReadValue shows a field as plain text, or "Not entered" when it is empty.
function ReadValue({ label, text }: { label: string; text: string }) {
  return (
    <div className="grid content-start gap-1">
      <span className="text-sm leading-none font-medium">{label}</span>
      <p className={`py-2 text-sm break-words ${text ? '' : 'text-muted-foreground'}`}>{text || 'Not entered'}</p>
    </div>
  )
}

// optionText finds the label of the option with the given value among select children.
function optionText(children: ReactNode, value: string): string {
  let found = ''
  const walk = (nodes: ReactNode) =>
    Children.forEach(nodes, (n) => {
      if (found || !isValidElement<{ value?: unknown; children?: ReactNode }>(n)) return
      if (n.type === 'option') {
        if (String(n.props.value) === value && value !== '') found = Children.toArray(n.props.children).join('')
      } else walk(n.props.children)
    })
  walk(children)
  return found
}

// errorAt returns the error message for a field path, if any.
function errorAt(form: Form, name: string): string | undefined {
  return (get(form.formState.errors, name) as { message?: string } | undefined)?.message
}

function Field({ form, name, label, type = 'text', placeholder }: {
  form: Form
  name: FieldPath<CompanyDetails>
  label: string
  type?: string
  placeholder?: string
}) {
  const error = errorAt(form, name)
  if (!useContext(Editing)) return <ReadValue label={label} text={String(form.getValues(name) ?? '')} />
  return (
    <div className="grid gap-1">
      <Label htmlFor={name}>{label}</Label>
      <Input id={name} type={type} placeholder={placeholder} aria-invalid={!!error}
        {...form.register(name, { onChange: () => form.clearErrors(name) })} />
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

// DateField is a typed DD-MM-YYYY date with a calendar button; a date that is not real is
// caught here, before saving.
function DateField({ form, name, label }: { form: Form; name: FieldPath<CompanyDetails>; label: string }) {
  const error = errorAt(form, name)
  const value = String(form.getValues(name) ?? '')
  if (!useContext(Editing)) return <ReadValue label={label} text={value && isDate(value) ? formatDate(value) : value} />
  return (
    <div className="grid gap-1">
      <Label htmlFor={name}>{label}</Label>
      <Controller
        control={form.control}
        name={name}
        rules={{ validate: (v) => isDate(String(v ?? '')) || dateFormatError }}
        render={({ field }) => (
          <DateInput id={name} label={label} value={String(field.value ?? '')} invalid={!!error}
            onChange={(v) => { form.clearErrors(name); field.onChange(v) }} onBlur={field.onBlur} />
        )}
      />
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

function Select({ form, name, label, children, asNumber }: {
  form: Form
  name: FieldPath<CompanyDetails>
  label: string
  children: ReactNode
  asNumber?: boolean
}) {
  const error = errorAt(form, name)
  if (!useContext(Editing)) return <ReadValue label={label} text={optionText(children, String(form.getValues(name) ?? ''))} />
  return (
    <div className="grid gap-1">
      <Label htmlFor={name}>{label}</Label>
      <select
        id={name}
        aria-invalid={!!error}
        className={selectClass}
        {...form.register(name, {
          onChange: () => form.clearErrors(name),
          ...(asNumber ? { setValueAs: (v: string | number | null) => (v === '' || v === null ? null : Number(v)) } : {}),
        })}
      >
        {children}
      </select>
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  // tabIndex -1: the Still needed checklist can move focus to a section.
  return (
    <section id={id} tabIndex={-1} aria-labelledby={`${id}-title`} className="scroll-mt-40 rounded-lg border bg-card">
      <h2 id={`${id}-title`} className="border-b px-4 py-2.5 text-sm font-semibold">
        {title}
      </h2>
      <div className="grid gap-3 p-4">{children}</div>
    </section>
  )
}

export function CompanyDetailsForm({ companyId }: { companyId: number }) {
  const details = useQuery({ queryKey: ['company', companyId], queryFn: () => api.companyDetails(companyId) })
  const [editing, setEditing] = useState(() => newCompanies.has(companyId))
  const [saved, setSaved] = useState(false)
  useEffect(() => {
    newCompanies.delete(companyId) // only the first opening is in edit mode
  }, [companyId])
  if (details.isPending) return <LoadingRows label="Loading the company's details" rows={8} />
  if (details.isError) return <ErrorState message="Could not load the company's details." onRetry={() => details.refetch()} />
  // key: a fresh form whenever a new version is loaded
  return (
    <DetailsForm
      key={details.data.version}
      details={details.data}
      editing={editing}
      saved={saved}
      edit={() => {
        setSaved(false)
        setEditing(true)
      }}
      done={(wasSaved) => {
        setSaved(wasSaved)
        setEditing(false)
      }}
    />
  )
}

// focusFirstError moves to the first field with an error, in the order the form shows them.
function focusFirstError() {
  const el =
    document.querySelector<HTMLElement>('form [aria-invalid="true"]') ?? document.querySelector<HTMLElement>('form .text-destructive')
  el?.scrollIntoView({ block: 'center' })
  el?.focus({ preventScroll: true })
}

function DetailsForm({ details, editing, saved, edit, done }: {
  details: CompanyDetails
  editing: boolean
  saved: boolean
  edit: () => void
  done: (saved: boolean) => void
}) {
  const queryClient = useQueryClient()
  const people = useQuery({ queryKey: ['people'], queryFn: api.people })
  const states = useQuery({ queryKey: ['states'], queryFn: api.states })
  const form = useForm<CompanyDetails>({ defaultValues: details })
  const gstins = useFieldArray({ control: form.control, name: 'gstins' })
  const registrations = useFieldArray({ control: form.control, name: 'registrations' })
  const directors = useFieldArray({ control: form.control, name: 'directors' })
  const signatories = useFieldArray({ control: form.control, name: 'signatories' })

  // Unsaved changes: ask before leaving by the app's links, and before closing the page.
  // After a failed save, go to the first error once the form has drawn the messages.
  const [errorTick, setErrorTick] = useState(0)
  useEffect(() => {
    if (errorTick > 0) focusFirstError()
  }, [errorTick])

  const dirty = editing && form.formState.isDirty
  const dirtyRef = useRef(dirty)
  useEffect(() => {
    dirtyRef.current = dirty
  })
  useEffect(() => {
    setLeaveGuard(() => dirtyRef.current)
    return () => setLeaveGuard(null)
  }, [])
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const save = useMutation({
    mutationFn: api.updateCompany,
    onSuccess: (saved) => {
      dirtyRef.current = false
      done(true)
      queryClient.setQueryData(['company', saved.id], saved)
      void queryClient.invalidateQueries({ queryKey: ['companies'] })
    },
    onError: (e) => {
      if (e instanceof FieldErrors) {
        for (const [path, message] of Object.entries(e.errors)) {
          form.setError(path as FieldPath<CompanyDetails>, { message })
        }
        setErrorTick((n) => n + 1)
      }
    },
  })

  const stateOptions = (
    <>
      <option value="">Select…</option>
      {states.data?.map((s) => (
        <option key={s.code} value={s.code}>
          {s.name} ({s.code})
        </option>
      ))}
    </>
  )
  const personOptions = (
    <>
      <option value="">Select…</option>
      {people.data?.map((p) => (
        <option key={p.id} value={p.id}>
          {p.name} ({roleLabels[p.role]})
        </option>
      ))}
    </>
  )
  const saveError =
    save.error instanceof FieldErrors
      ? 'Some details need fixing; see the messages next to them.'
      : save.error instanceof ApiError && save.error.status === 409
        ? save.error.message
        : save.error
          ? 'Could not save. Try again.'
          : null

  return (
    <Editing.Provider value={editing}>
    <form className="grid gap-4" onSubmit={form.handleSubmit((d) => save.mutate(d), () => setErrorTick((n) => n + 1))} noValidate>
      {!editing && (
        <div className="-mb-1 flex items-center justify-end gap-3">
          {saved && (
            <p role="status" className="flex items-center gap-1 text-[13px] text-filed">
              <Check className="size-3.5" aria-hidden="true" /> Saved
            </p>
          )}
          <Button type="button" variant="outline" onClick={edit}>
            <Pencil className="size-3.5" aria-hidden="true" /> Edit
          </Button>
        </div>
      )}
      {details.missing.length > 0 ? (
        <section className="rounded-lg border border-backlog-line bg-backlog-soft px-4 py-3" data-testid="missing-details">
          <h2 className="font-semibold">Still needed ({details.missing.length})</h2>
          <ul className="mt-2 grid gap-x-6 gap-y-1 sm:grid-cols-2 xl:grid-cols-3">
            {details.missing.map((m) => (
              <li key={m}>
                <button
                  type="button"
                  onClick={() => {
                    // Switching to edit mode first; the field exists once React has drawn it.
                    if (!editing) edit()
                    setTimeout(() => jumpTo(targetFor(m, details.gstins)))
                  }}
                  className="flex items-center gap-2 text-left text-[13px] hover:underline"
                >
                  <Square className="size-3.5 flex-none text-backlog" aria-hidden="true" />
                  {m}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ) : (
        <p className="flex items-center gap-2 rounded-lg border bg-card px-4 py-3 text-filed" data-testid="missing-details">
          <CircleCheck className="size-4" aria-hidden="true" />
          All required details are filled in.
        </p>
      )}

      <Section id="section-company" title="Company">
        <div className="grid gap-3 md:grid-cols-3">
          <Field form={form} name="legalName" label="Legal name" placeholder="e.g. Sharma Traders Pvt Ltd" />
          <Field form={form} name="tradeName" label="Trade name" placeholder="e.g. Sharma Traders" />
          <div className="grid gap-1">
            <Label>PAN</Label>
            <p className="h-9 py-2 text-sm">{details.pan}</p>
          </div>
          <Field form={form} name="cin" label="CIN (or LLPIN)" placeholder="e.g. U72200MH2019PTC123456 or AAA-1234" />
          <DateField form={form} name="incorporationDate" label="Date of incorporation" />
          <Field form={form} name="tan" label="TAN" placeholder="e.g. PNEA12345B" />
          <Field form={form} name="registeredAddress" label="Registered office address" placeholder="Building, street, city, PIN code" />
          <Select form={form} name="registeredState" label="Registered office state">
            {stateOptions}
          </Select>
          <Field form={form} name="email" label="Email" type="email" placeholder="e.g. accounts@company.in" />
          <Field form={form} name="phone" label="Phone" placeholder="e.g. 02012345678" />
        </div>
      </Section>

      <Section id="section-gstins" title="GST registrations">
        {gstins.fields.map((f, i) => (
          <div key={f.id} className="grid gap-3 md:grid-cols-3">
            <Field form={form} name={`gstins.${i}.gstin`} label="GSTIN" placeholder="e.g. 27ABCDE1234F1Z5" />
            <Select form={form} name={`gstins.${i}.registrationType`} label="Type">
              <option value="">Select…</option>
              <option value="regular">Regular</option>
              <option value="composition">Composition</option>
              <option value="isd">Input service distributor</option>
              <option value="sez">SEZ</option>
              <option value="casual">Casual</option>
              <option value="other">Other</option>
            </Select>
            <Select form={form} name={`gstins.${i}.filingFrequency`} label="Filing frequency">
              <option value="">Select…</option>
              <option value="monthly">Monthly</option>
              <option value="qrmp">QRMP (quarterly)</option>
            </Select>
          </div>
        ))}
        {editing ? (
          <Button type="button" variant="outline" size="sm" className="w-fit"
            onClick={() => gstins.append({ gstin: '', registrationType: '', filingFrequency: '' })}>
            Add GSTIN
          </Button>
        ) : (
          gstins.fields.length === 0 && <p className="text-sm text-muted-foreground">No GSTINs entered.</p>
        )}
        {errorAt(form, 'gstins') && (
          <p className="text-xs text-destructive">{errorAt(form, 'gstins')}</p>
        )}
      </Section>

      <Section id="section-registrations" title="Other registrations">
        {registrations.fields.map((f, i) => (
          <div key={f.id} className="grid items-end gap-3 md:grid-cols-4">
            <Select form={form} name={`registrations.${i}.kind`} label="Registration">
              <option value="pf">PF</option>
              <option value="esic">ESIC</option>
              <option value="pt">Professional tax (PT)</option>
              <option value="lwf">Labour welfare fund (LWF)</option>
              <option value="udyam">Udyam</option>
              <option value="iec">IEC</option>
              <option value="dpiit">DPIIT recognition</option>
            </Select>
            <Field form={form} name={`registrations.${i}.number`} label="Number" placeholder="As on the certificate" />
            <Select form={form} name={`registrations.${i}.stateCode`} label="State (PT and LWF only)">
              {stateOptions}
            </Select>
            {editing && (
              <Button type="button" variant="ghost" size="sm" onClick={() => registrations.remove(i)}>
                Remove
              </Button>
            )}
          </div>
        ))}
        {editing ? (
          <Button type="button" variant="outline" size="sm" className="w-fit"
            onClick={() => registrations.append({ kind: 'pf', number: '', stateCode: '' })}>
            Add registration
          </Button>
        ) : (
          registrations.fields.length === 0 && <p className="text-sm text-muted-foreground">No other registrations entered.</p>
        )}
      </Section>

      <Section id="section-directors" title="Directors">
        {directors.fields.map((f, i) => (
          <div key={f.id} className="grid items-end gap-3 md:grid-cols-7">
            <Field form={form} name={`directors.${i}.name`} label="Name" placeholder="Full name" />
            <Field form={form} name={`directors.${i}.din`} label="DIN" placeholder="8 digits, e.g. 01234567" />
            <Field form={form} name={`directors.${i}.pan`} label="PAN" placeholder="e.g. ABCDE1234F" />
            <Field form={form} name={`directors.${i}.designation`} label="Designation" placeholder="e.g. Director" />
            <Field form={form} name={`directors.${i}.email`} label="Email" type="email" placeholder="e.g. name@company.in" />
            <Field form={form} name={`directors.${i}.mobile`} label="Mobile" placeholder="e.g. 9876543210" />
            {editing && (
              <Button type="button" variant="ghost" size="sm" onClick={() => directors.remove(i)}>
                Remove
              </Button>
            )}
          </div>
        ))}
        {editing ? (
          <Button type="button" variant="outline" size="sm" className="w-fit"
            onClick={() => directors.append({ name: '', din: '', pan: '', designation: '', email: '', mobile: '' })}>
            Add director
          </Button>
        ) : (
          directors.fields.length === 0 && <p className="text-sm text-muted-foreground">No directors entered.</p>
        )}
      </Section>

      <Section id="section-signatories" title="Authorised signatories and DSC holders">
        {signatories.fields.map((f, i) => (
          <div key={f.id} className="grid items-end gap-3 md:grid-cols-5">
            <Field form={form} name={`signatories.${i}.name`} label="Name" placeholder="Full name" />
            {editing ? (
              <>
                <label className="flex h-9 items-center gap-2 text-sm">
                  <input type="checkbox" {...form.register(`signatories.${i}.authorised`)} /> Authorised signatory
                </label>
                <label className="flex h-9 items-center gap-2 text-sm">
                  <input type="checkbox" {...form.register(`signatories.${i}.hasDsc`)} /> Holds a DSC
                </label>
              </>
            ) : (
              <>
                <ReadValue label="Authorised signatory" text={form.getValues(`signatories.${i}.authorised`) ? 'Yes' : 'No'} />
                <ReadValue label="Holds a DSC" text={form.getValues(`signatories.${i}.hasDsc`) ? 'Yes' : 'No'} />
              </>
            )}
            <DateField form={form} name={`signatories.${i}.dscExpiry`} label="DSC expiry" />
            {editing && (
              <Button type="button" variant="ghost" size="sm" onClick={() => signatories.remove(i)}>
                Remove
              </Button>
            )}
          </div>
        ))}
        {editing ? (
          <Button type="button" variant="outline" size="sm" className="w-fit"
            onClick={() => signatories.append({ name: '', authorised: false, hasDsc: false, dscExpiry: '' })}>
            Add signatory
          </Button>
        ) : (
          signatories.fields.length === 0 && <p className="text-sm text-muted-foreground">No signatories entered.</p>
        )}
      </Section>

      <Section id="section-auditor" title="Auditor, books and team">
        <div className="grid gap-3 md:grid-cols-3">
          <Field form={form} name="auditorName" label="Statutory auditor" placeholder="e.g. Mehta & Co" />
          <Field form={form} name="auditorFirmRegNo" label="Auditor's firm registration number" placeholder="e.g. 123456W" />
          <Field form={form} name="auditorEmail" label="Auditor's email" type="email" placeholder="e.g. audit@firm.in" />
          <Select form={form} name="accountingSoftware" label="Accounting software">
            <option value="">Select…</option>
            <option value="tally">Tally</option>
            <option value="other">Other</option>
            <option value="none">None</option>
          </Select>
          <DateField form={form} name="booksUpTo" label="Books maintained up to" />
          <div />
          <Select form={form} name="traineeId" label="Assigned trainee" asNumber>
            {personOptions}
          </Select>
          <Select form={form} name="managerId" label="Assigned manager" asNumber>
            {personOptions}
          </Select>
        </div>
      </Section>

      {/* While editing, the save bar stays at the bottom of the screen while scrolling the sections. */}
      {editing && (
      <div className="sticky bottom-0 z-10 -mx-6 flex items-center gap-3 border-t bg-card px-6 py-3">
        <Button type="submit" disabled={save.isPending}>
          {save.isPending ? 'Saving…' : 'Save details'}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={() => {
            form.reset(details)
            save.reset()
            dirtyRef.current = false
            done(false)
          }}
        >
          Cancel
        </Button>
        {saveError ? (
          <p role="alert" className="text-sm text-destructive">
            {saveError}
          </p>
        ) : (
          <span className="text-[13px] text-muted-foreground">{form.formState.isDirty ? 'Unsaved changes' : ''}</span>
        )}
      </div>
      )}
    </form>
    </Editing.Provider>
  )
}

// targetFor turns a "Still needed" label into the id of the field (or section) it is about.
// The server sends labels, not field names, so they are matched here (see U5).
function targetFor(label: string, gstins: CompanyDetails['gstins']): string {
  const fixed: Record<string, string> = {
    'Trade name': 'tradeName',
    CIN: 'cin',
    LLPIN: 'cin',
    'Date of incorporation': 'incorporationDate',
    'Registered office address': 'registeredAddress',
    'Registered office state': 'registeredState',
    Email: 'email',
    Phone: 'phone',
    'At least one director': 'section-directors',
    'An authorised signatory': 'section-signatories',
    'A DSC holder with expiry date': 'section-signatories',
    'Statutory auditor': 'auditorName',
    'Accounting software': 'accountingSoftware',
    'Books maintained up to': 'booksUpTo',
    'Assigned trainee': 'traineeId',
    'Assigned manager': 'managerId',
    'PF code': 'section-registrations',
    'ESIC code': 'section-registrations',
  }
  if (fixed[label]) return fixed[label]
  if (label.startsWith('TAN')) return 'tan'
  if (label.startsWith('At least one GSTIN')) return 'section-gstins'
  if (label.startsWith('PT or LWF registration')) return 'section-registrations'
  const director = /^Director (\d+): (DIN|PAN|designation|email|mobile)$/.exec(label)
  if (director) return `directors.${Number(director[1]) - 1}.${director[2].toLowerCase()}`
  const gstin = /^GSTIN (\S+): (registration type|filing frequency)$/.exec(label)
  if (gstin) {
    const i = gstins.findIndex((g) => g.gstin === gstin[1])
    if (i >= 0) return `gstins.${i}.${gstin[2] === 'registration type' ? 'registrationType' : 'filingFrequency'}`
  }
  return 'section-company'
}

function jumpTo(id: string) {
  const el = document.getElementById(id)
  if (!el) return
  el.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el.focus({ preventScroll: true })
}
