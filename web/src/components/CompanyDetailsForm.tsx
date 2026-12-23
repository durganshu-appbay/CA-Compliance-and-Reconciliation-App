import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { type FieldPath, type UseFormReturn, get, useFieldArray, useForm } from 'react-hook-form'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError, type CompanyDetails, FieldErrors, api, roleLabels } from '@/lib/api'

// The server checks every format and returns errors keyed by field path ("directors.0.din"),
// which are the same names this form uses, so each error shows next to its field.

type Form = UseFormReturn<CompanyDetails>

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
  return (
    <div className="grid gap-1">
      <Label htmlFor={name}>{label}</Label>
      <Input id={name} type={type} placeholder={placeholder} aria-invalid={!!error} {...form.register(name)} />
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
  return (
    <div className="grid gap-1">
      <Label htmlFor={name}>{label}</Label>
      <select
        id={name}
        className="h-9 rounded-md border bg-transparent px-3 text-sm"
        {...form.register(name, asNumber ? { setValueAs: (v: string | number | null) => (v === '' || v === null ? null : Number(v)) } : {})}
      >
        {children}
      </select>
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="grid gap-3 rounded-md border p-4">
      <legend className="px-1 text-sm font-semibold">{title}</legend>
      {children}
    </fieldset>
  )
}

export function CompanyDetailsForm({ companyId }: { companyId: number }) {
  const details = useQuery({ queryKey: ['company', companyId], queryFn: () => api.companyDetails(companyId) })
  if (details.isPending) return <p className="text-muted-foreground">Loading…</p>
  if (details.isError) return <p className="text-destructive">Could not load the company's details.</p>
  // key: a fresh form whenever a new version is loaded
  return <DetailsForm key={details.data.version} details={details.data} />
}

function DetailsForm({ details }: { details: CompanyDetails }) {
  const queryClient = useQueryClient()
  const people = useQuery({ queryKey: ['people'], queryFn: api.people })
  const states = useQuery({ queryKey: ['states'], queryFn: api.states })
  const form = useForm<CompanyDetails>({ defaultValues: details })
  const gstins = useFieldArray({ control: form.control, name: 'gstins' })
  const registrations = useFieldArray({ control: form.control, name: 'registrations' })
  const directors = useFieldArray({ control: form.control, name: 'directors' })
  const signatories = useFieldArray({ control: form.control, name: 'signatories' })

  const save = useMutation({
    mutationFn: api.updateCompany,
    onSuccess: (saved) => {
      queryClient.setQueryData(['company', saved.id], saved)
      void queryClient.invalidateQueries({ queryKey: ['companies'] })
    },
    onError: (e) => {
      if (e instanceof FieldErrors) {
        for (const [path, message] of Object.entries(e.errors)) {
          form.setError(path as FieldPath<CompanyDetails>, { message })
        }
      }
    },
  })

  const stateOptions = (
    <>
      <option value="">—</option>
      {states.data?.map((s) => (
        <option key={s.code} value={s.code}>
          {s.name} ({s.code})
        </option>
      ))}
    </>
  )
  const personOptions = (
    <>
      <option value="">—</option>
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
    <form className="grid gap-4" onSubmit={form.handleSubmit((d) => save.mutate(d))} noValidate>
      {details.missing.length > 0 ? (
        <div className="rounded-md border border-backlog-line bg-backlog-soft p-3 text-sm" data-testid="missing-details">
          <p className="font-medium">Still needed ({details.missing.length})</p>
          <p className="mt-1 text-muted-foreground">{details.missing.join(' · ')}</p>
        </div>
      ) : (
        <p className="text-sm text-muted-foreground" data-testid="missing-details">
          All required details are filled in.
        </p>
      )}

      <Section title="Company">
        <div className="grid gap-3 md:grid-cols-3">
          <Field form={form} name="legalName" label="Legal name" />
          <Field form={form} name="tradeName" label="Trade name" />
          <div className="grid gap-1">
            <Label>PAN</Label>
            <p className="h-9 py-2 text-sm">{details.pan}</p>
          </div>
          <Field form={form} name="cin" label="CIN (or LLPIN)" />
          <Field form={form} name="incorporationDate" label="Date of incorporation" type="date" />
          <Field form={form} name="tan" label="TAN" />
          <Field form={form} name="registeredAddress" label="Registered office address" />
          <Select form={form} name="registeredState" label="Registered office state">
            {stateOptions}
          </Select>
          <Field form={form} name="email" label="Email" type="email" />
          <Field form={form} name="phone" label="Phone" />
        </div>
      </Section>

      <Section title="GST registrations">
        {gstins.fields.map((f, i) => (
          <div key={f.id} className="grid gap-3 md:grid-cols-3">
            <Field form={form} name={`gstins.${i}.gstin`} label="GSTIN" />
            <Select form={form} name={`gstins.${i}.registrationType`} label="Type">
              <option value="">—</option>
              <option value="regular">Regular</option>
              <option value="composition">Composition</option>
              <option value="isd">Input service distributor</option>
              <option value="sez">SEZ</option>
              <option value="casual">Casual</option>
              <option value="other">Other</option>
            </Select>
            <Select form={form} name={`gstins.${i}.filingFrequency`} label="Filing frequency">
              <option value="">—</option>
              <option value="monthly">Monthly</option>
              <option value="qrmp">QRMP (quarterly)</option>
            </Select>
          </div>
        ))}
        <Button type="button" variant="outline" size="sm" className="w-fit"
          onClick={() => gstins.append({ gstin: '', registrationType: '', filingFrequency: '' })}>
          Add GSTIN
        </Button>
        {errorAt(form, 'gstins') && (
          <p className="text-xs text-destructive">{errorAt(form, 'gstins')}</p>
        )}
      </Section>

      <Section title="Other registrations">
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
            <Field form={form} name={`registrations.${i}.number`} label="Number" />
            <Select form={form} name={`registrations.${i}.stateCode`} label="State (PT and LWF only)">
              {stateOptions}
            </Select>
            <Button type="button" variant="ghost" size="sm" onClick={() => registrations.remove(i)}>
              Remove
            </Button>
          </div>
        ))}
        <Button type="button" variant="outline" size="sm" className="w-fit"
          onClick={() => registrations.append({ kind: 'pf', number: '', stateCode: '' })}>
          Add registration
        </Button>
      </Section>

      <Section title="Directors">
        {directors.fields.map((f, i) => (
          <div key={f.id} className="grid items-end gap-3 md:grid-cols-7">
            <Field form={form} name={`directors.${i}.name`} label="Name" />
            <Field form={form} name={`directors.${i}.din`} label="DIN" />
            <Field form={form} name={`directors.${i}.pan`} label="PAN" />
            <Field form={form} name={`directors.${i}.designation`} label="Designation" />
            <Field form={form} name={`directors.${i}.email`} label="Email" type="email" />
            <Field form={form} name={`directors.${i}.mobile`} label="Mobile" />
            <Button type="button" variant="ghost" size="sm" onClick={() => directors.remove(i)}>
              Remove
            </Button>
          </div>
        ))}
        <Button type="button" variant="outline" size="sm" className="w-fit"
          onClick={() => directors.append({ name: '', din: '', pan: '', designation: '', email: '', mobile: '' })}>
          Add director
        </Button>
      </Section>

      <Section title="Authorised signatories and DSC holders">
        {signatories.fields.map((f, i) => (
          <div key={f.id} className="grid items-end gap-3 md:grid-cols-5">
            <Field form={form} name={`signatories.${i}.name`} label="Name" />
            <label className="flex h-9 items-center gap-2 text-sm">
              <input type="checkbox" {...form.register(`signatories.${i}.authorised`)} /> Authorised signatory
            </label>
            <label className="flex h-9 items-center gap-2 text-sm">
              <input type="checkbox" {...form.register(`signatories.${i}.hasDsc`)} /> Holds a DSC
            </label>
            <Field form={form} name={`signatories.${i}.dscExpiry`} label="DSC expiry" type="date" />
            <Button type="button" variant="ghost" size="sm" onClick={() => signatories.remove(i)}>
              Remove
            </Button>
          </div>
        ))}
        <Button type="button" variant="outline" size="sm" className="w-fit"
          onClick={() => signatories.append({ name: '', authorised: false, hasDsc: false, dscExpiry: '' })}>
          Add signatory
        </Button>
      </Section>

      <Section title="Auditor, books and team">
        <div className="grid gap-3 md:grid-cols-3">
          <Field form={form} name="auditorName" label="Statutory auditor" />
          <Field form={form} name="auditorFirmRegNo" label="Auditor's firm registration number" />
          <Field form={form} name="auditorEmail" label="Auditor's email" type="email" />
          <Select form={form} name="accountingSoftware" label="Accounting software">
            <option value="">—</option>
            <option value="tally">Tally</option>
            <option value="other">Other</option>
            <option value="none">None</option>
          </Select>
          <Field form={form} name="booksUpTo" label="Books maintained up to" type="date" />
          <div />
          <Select form={form} name="traineeId" label="Assigned trainee" asNumber>
            {personOptions}
          </Select>
          <Select form={form} name="managerId" label="Assigned manager" asNumber>
            {personOptions}
          </Select>
        </div>
      </Section>

      <div className="flex items-center gap-3">
        <Button type="submit" disabled={save.isPending}>
          {save.isPending ? 'Saving…' : 'Save details'}
        </Button>
        {saveError && (
          <p role="alert" className="text-sm text-destructive">
            {saveError}
          </p>
        )}
      </div>
    </form>
  )
}
