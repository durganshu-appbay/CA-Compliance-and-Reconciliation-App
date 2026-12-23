import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronLeft, ChevronRight, Circle, CircleCheck } from 'lucide-react'
import { useState } from 'react'
import { ErrorState, LoadingRows } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { type AnswerValue, FieldErrors, type OnboardingQuestion, type StateCount, type State, api } from '@/lib/api'
import { formatRupees } from '@/lib/money'

// Each answer is saved as soon as it is given (on change, or when leaving a text box). The
// server replies with the questions that now show, so conditions live only on the server.

type Save = (key: string, value: AnswerValue) => void

const selectClass = 'h-9 rounded-md border border-input bg-card px-3 text-sm'

export function OnboardingForm({ companyId }: { companyId: number }) {
  const queryClient = useQueryClient()
  const view = useQuery({ queryKey: ['onboarding', companyId], queryFn: () => api.onboarding(companyId) })
  const states = useQuery({ queryKey: ['states'], queryFn: api.states })
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saved, setSaved] = useState<string | null>(null) // the question just saved
  const [current, setCurrent] = useState<string | null>(null) // the section shown

  const save = useMutation({
    mutationFn: ({ key, value }: { key: string; value: AnswerValue }) => api.saveAnswers(companyId, { [key]: value }),
    onSuccess: (v, { key }) => {
      queryClient.setQueryData(['onboarding', companyId], v)
      setSaved(key)
      setErrors((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
    },
    onError: (e, { key }) => {
      setSaved(null)
      setErrors((prev) => ({ ...prev, [key]: e instanceof FieldErrors ? (e.errors[key] ?? e.message) : 'Could not save. Try again.' }))
    },
  })
  const onSave: Save = (key, value) => save.mutate({ key, value })

  if (view.isPending) return <LoadingRows label="Loading the questions" rows={8} />
  if (view.isError) return <ErrorState message="Could not load the questions." onRetry={() => view.refetch()} />

  const sections = view.data.sections
  // A section can disappear when an answer hides it (company law for an LLP): fall back to the first.
  const index = Math.max(0, sections.findIndex((s) => s.key === current))
  const section = sections[index]
  const go = (i: number) => {
    setCurrent(sections[i].key)
    setSaved(null)
    document.getElementById('questions-top')?.scrollIntoView({ block: 'start' })
  }

  return (
    <div className="grid gap-4" id="questions-top">
      <p className="text-[13px] text-muted-foreground" data-testid="answered-count">
        {view.data.answered} of {view.data.total} questions answered. Questions appear as earlier answers make them relevant.
      </p>
      <div className="grid gap-4 md:grid-cols-[220px_1fr] md:items-start">
        <nav aria-label="Sections" className="rounded-lg border bg-card p-1.5 md:sticky md:top-32">
          <ul className="grid gap-0.5">
            {sections.map((s, i) => {
              const answered = s.questions.filter((q) => q.answer !== null).length
              const done = answered === s.questions.length
              return (
                <li key={s.key}>
                  <button
                    type="button"
                    aria-current={i === index ? 'step' : undefined}
                    onClick={() => go(i)}
                    className={`flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-[13px] ${
                      i === index ? 'bg-accent font-semibold text-accent-foreground' : 'hover:bg-muted'
                    }`}
                  >
                    {done ? (
                      <CircleCheck className="size-3.5 flex-none text-filed" aria-label="all answered" />
                    ) : (
                      <Circle className="size-3.5 flex-none text-muted-foreground" aria-hidden="true" />
                    )}
                    <span className="flex-1">{s.title}</span>
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {answered}/{s.questions.length}
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
        </nav>

        <section aria-labelledby="section-title" className="rounded-lg border bg-card">
          <h2 id="section-title" className="border-b px-4 py-2.5 text-sm font-semibold">
            {section.title}
          </h2>
          <div className="grid gap-4 p-4">
            {section.questions.map((q) => (
              <div key={q.key} className="grid gap-1 md:grid-cols-[1fr_minmax(0,22rem)] md:items-start md:gap-4">
                <label id={`label-${q.key}`} htmlFor={`q-${q.key}`} className="pt-2 text-sm">
                  {q.text}
                  {q.help && <span className="block text-xs text-muted-foreground">{q.help}</span>}
                </label>
                <div className="grid gap-1">
                  {/* key: a fresh control whenever the saved answer changes */}
                  <Control key={JSON.stringify(q.answer)} q={q} save={onSave} states={states.data ?? []} />
                  {errors[q.key] && <p className="text-xs text-destructive">{errors[q.key]}</p>}
                  {saved === q.key && !errors[q.key] && (
                    <p className="flex items-center gap-1 text-xs text-filed" role="status">
                      <Check className="size-3" aria-hidden="true" /> Saved
                    </p>
                  )}
                </div>
              </div>
            ))}
          </div>
          <div className="flex items-center justify-between border-t px-4 py-3">
            <Button type="button" variant="outline" disabled={index === 0} onClick={() => go(index - 1)}>
              <ChevronLeft className="size-4" aria-hidden="true" /> Back
            </Button>
            <span className="text-[13px] text-muted-foreground">
              Section {index + 1} of {sections.length}
            </span>
            <Button type="button" disabled={index === sections.length - 1} onClick={() => go(index + 1)}>
              Next <ChevronRight className="size-4" aria-hidden="true" />
            </Button>
          </div>
        </section>
      </div>
    </div>
  )
}

function Control({ q, save, states }: { q: OnboardingQuestion; save: Save; states: State[] }) {
  const id = `q-${q.key}`
  switch (q.type) {
    case 'yes_no':
      return <YesNo id={id} q={q} save={save} />
    case 'single':
      return (
        <select id={id} className={selectClass} defaultValue={(q.answer as string | null) ?? ''}
          onChange={(e) => save(q.key, e.target.value === '' ? null : e.target.value)}>
          <option value="">—</option>
          {q.options?.map((o) => (
            <option key={o.value} value={o.value}>{o.label}</option>
          ))}
        </select>
      )
    case 'multi':
      return <Checkboxes id={id} items={q.options ?? []} value={(q.answer as string[] | null) ?? []} onChange={(v) => save(q.key, v)} />
    case 'states':
      return (
        <Checkboxes id={id} items={states.map((s) => ({ value: s.code, label: s.name }))}
          value={(q.answer as string[] | null) ?? []} onChange={(v) => save(q.key, v)} scroll />
      )
    case 'money':
      return (
        <Input id={id} inputMode="decimal" placeholder="₹"
          defaultValue={q.answer === null ? '' : formatRupees(q.answer as number).replace('₹', '')}
          onBlur={(e) => {
            const text = e.target.value.trim()
            const before = q.answer === null ? '' : formatRupees(q.answer as number).replace('₹', '')
            if (text !== before) save(q.key, text === '' ? null : text)
          }} />
      )
    case 'integer':
      return (
        <Input id={id} type="number" min={0} step={1} defaultValue={q.answer === null ? '' : String(q.answer)}
          onBlur={(e) => {
            const text = e.target.value.trim()
            if (text !== (q.answer === null ? '' : String(q.answer))) save(q.key, text === '' ? null : Number(text))
          }} />
      )
    case 'date':
      return (
        <Input id={id} type="date" defaultValue={(q.answer as string | null) ?? ''}
          onChange={(e) => save(q.key, e.target.value === '' ? null : e.target.value)} />
      )
    case 'text':
      return (
        <Input id={id} defaultValue={(q.answer as string | null) ?? ''}
          onBlur={(e) => {
            const text = e.target.value.trim()
            if (text !== ((q.answer as string | null) ?? '')) save(q.key, text === '' ? null : text)
          }} />
      )
    case 'state_counts':
      return <StateCounts id={id} value={(q.answer as StateCount[] | null) ?? []} states={states} onChange={(v) => save(q.key, v)} />
  }
}

function Checkboxes({ id, items, value, onChange, scroll }: {
  id: string
  items: { value: string; label: string }[]
  value: string[]
  onChange: (v: string[]) => void
  scroll?: boolean
}) {
  // Local state, so a box shows its tick at once; the saved answer replaces it when the server replies.
  const [checked, setChecked] = useState(value)
  const toggle = (item: string, on: boolean) => {
    const next = on ? [...checked, item] : checked.filter((v) => v !== item)
    setChecked(next)
    onChange(next)
  }
  return (
    <div id={id} className={`grid gap-1 text-sm ${scroll ? 'max-h-48 overflow-y-auto rounded-md border p-2' : ''}`}>
      {items.map((it) => (
        <label key={it.value} className="flex items-center gap-2">
          <input type="checkbox" checked={checked.includes(it.value)} onChange={(e) => toggle(it.value, e.target.checked)} />
          {it.label}
        </label>
      ))}
    </div>
  )
}

function StateCounts({ id, value, states, onChange }: {
  id: string
  value: StateCount[]
  states: State[]
  onChange: (v: StateCount[]) => void
}) {
  const [rows, setRows] = useState(value)
  const commit = (next: StateCount[]) => {
    setRows(next)
    if (next.every((r) => r.state !== '')) onChange(next)
  }
  return (
    <div id={id} className="grid gap-2">
      {rows.map((r, i) => (
        <div key={i} className="flex gap-2">
          <select aria-label="State" className={selectClass} value={r.state}
            onChange={(e) => commit(rows.map((x, j) => (j === i ? { ...x, state: e.target.value } : x)))}>
            <option value="">—</option>
            {states.map((s) => (
              <option key={s.code} value={s.code}>{s.name}</option>
            ))}
          </select>
          <Input aria-label="Employees" type="number" min={0} className="w-24" defaultValue={r.count}
            onBlur={(e) => commit(rows.map((x, j) => (j === i ? { ...x, count: Number(e.target.value) } : x)))} />
          <Button type="button" variant="ghost" size="sm" onClick={() => commit(rows.filter((_, j) => j !== i))}>
            Remove
          </Button>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => setRows([...rows, { state: '', count: 0 }])}>
        Add state
      </Button>
    </div>
  )
}

// YesNo is two buttons named by the question. Clicking the chosen one again clears the answer.
function YesNo({ id, q, save }: { id: string; q: OnboardingQuestion; save: Save }) {
  const [value, setValue] = useState(q.answer as boolean | null)
  const pick = (v: boolean) => {
    const next = value === v ? null : v
    setValue(next)
    save(q.key, next)
  }
  return (
    <div id={id} role="group" aria-labelledby={`label-${q.key}`} className="flex w-fit overflow-hidden rounded-md border border-input">
      {[true, false].map((v) => (
        <button
          key={String(v)}
          type="button"
          aria-pressed={value === v}
          onClick={() => pick(v)}
          className={`min-w-16 px-4 py-1.5 text-sm ${v ? '' : 'border-l border-input'} ${
            value === v ? 'bg-primary font-medium text-primary-foreground' : 'bg-card hover:bg-muted'
          }`}
        >
          {v ? 'Yes' : 'No'}
        </button>
      ))}
    </div>
  )
}
