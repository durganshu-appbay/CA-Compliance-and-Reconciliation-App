import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, ChevronLeft, ChevronRight, Circle, CircleAlert, CircleCheck, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { DateInput, dateFormatError, isDate } from '@/components/DateInput'
import { ErrorState, LoadingRows } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  type AnswerValue,
  FieldErrors,
  type OnboardingQuestion,
  type OnboardingView,
  type StateCount,
  type State,
  api,
} from '@/lib/api'
import { formatRupees, groupRupees } from '@/lib/money'
import { selectClass } from '@/lib/styles'

// Answers are kept as unsaved drafts until Save (or Next) sends them all at once. Which
// questions show is decided only by the server: while there are drafts, the screen asks it for
// a preview (nothing saved), so a follow-up question appears as soon as its trigger is answered.

type Drafts = Record<string, AnswerValue>
type Change = (q: OnboardingQuestion, value: AnswerValue) => void

// Drafts outlive the tab, so switching to Forms and back keeps unsaved answers.
const draftStore = new Map<number, Drafts>()
// The questions the drafts answer, to send each draft in its type's form.
const typeStore = new Map<number, Record<string, OnboardingQuestion>>()

const savedMoney = (q: OnboardingQuestion) => (q.answer === null ? '' : formatRupees(q.answer as number).replace('₹', ''))

// sameAsSaved is true when a draft says what is already saved, so it is not an unsaved change.
function sameAsSaved(q: OnboardingQuestion, v: AnswerValue): boolean {
  switch (q.type) {
    case 'money':
      return (v as string).trim() === '' ? q.answer === null : groupRupees(v as string) === savedMoney(q)
    case 'integer':
      return (v as string).trim() === '' ? q.answer === null : Number(v) === q.answer
    case 'text':
    case 'date':
      return ((v as string | null) ?? '').trim() === ((q.answer as string | null) ?? '')
    default:
      return JSON.stringify(v ?? null) === JSON.stringify(q.answer ?? null) || (Array.isArray(v) && v.length === 0 && q.answer === null)
  }
}

// toAnswer turns a draft into the value sent to the server.
function toAnswer(q: OnboardingQuestion, v: AnswerValue): AnswerValue {
  switch (q.type) {
    case 'money':
    case 'text':
    case 'date':
      return (v as string).trim() === '' ? null : (v as string).trim()
    case 'integer':
      return (v as string).trim() === '' ? null : Number(v)
    default:
      return Array.isArray(v) && v.length === 0 ? null : v
  }
}

export function OnboardingForm({ companyId }: { companyId: number }) {
  const queryClient = useQueryClient()
  const view = useQuery({ queryKey: ['onboarding', companyId], queryFn: () => api.onboarding(companyId) })
  const states = useQuery({ queryKey: ['states'], queryFn: api.states })
  const [drafts, setDraftsState] = useState<Drafts>(() => draftStore.get(companyId) ?? {})
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [savedKeys, setSavedKeys] = useState<string[]>([]) // the questions in the last save
  const [saveCount, setSaveCount] = useState(0) // resets controls that keep their own rows
  const [current, setCurrent] = useState<string | null>(null) // the section shown

  const setDrafts = (next: Drafts) => {
    draftStore.set(companyId, next)
    setDraftsState(next)
  }
  const draftCount = Object.keys(drafts).length

  // The drafts as the server reads them, a moment after the last change, for the preview.
  const [sent, setSent] = useState<Record<string, AnswerValue>>({})
  const [types, setTypesState] = useState<Record<string, OnboardingQuestion>>(() => typeStore.get(companyId) ?? {})
  const setTypes = (next: Record<string, OnboardingQuestion>) => {
    typeStore.set(companyId, next)
    setTypesState(next)
  }
  useEffect(() => {
    const t = setTimeout(() => {
      const out: Record<string, AnswerValue> = {}
      for (const [k, v] of Object.entries(drafts)) if (types[k]) out[k] = toAnswer(types[k], v)
      setSent(out)
    }, 250)
    return () => clearTimeout(t)
  }, [drafts, types])
  const preview = useQuery({
    queryKey: ['onboarding-preview', companyId, sent],
    queryFn: () => api.previewAnswers(companyId, sent),
    enabled: Object.keys(sent).length > 0 && draftCount > 0,
    placeholderData: keepPreviousData,
  })

  // Closing or reloading the page with unsaved answers asks first.
  useEffect(() => {
    if (draftCount === 0) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [draftCount])

  const save = useMutation({
    mutationFn: (answers: Record<string, AnswerValue>) => api.saveAnswers(companyId, answers),
    onSuccess: (v, answers) => {
      queryClient.setQueryData(['onboarding', companyId], v)
      setDrafts({})
      setErrors({})
      setSavedKeys(Object.keys(answers))
      setSaveCount((n) => n + 1)
    },
    onError: (e) => {
      setSavedKeys([])
      setErrors(e instanceof FieldErrors ? e.errors : { '': 'Could not save. Check the connection and try again.' })
    },
  })

  if (view.isPending) return <LoadingRows label="Loading the questions" rows={8} />
  if (view.isError) return <ErrorState message="Could not load the questions." onRetry={() => view.refetch()} />

  // While there are drafts, show the questions the preview says would appear (answers stay the saved ones).
  const shown = draftCount > 0 && preview.data ? preview.data : view.data
  const sections = shown.sections
  const questions = sections.flatMap((s) => s.questions)
  const unsaved = questions.filter((q) => q.key in drafts).length
  // A section can disappear when an answer hides it (company law for an LLP): fall back to the first.
  const index = Math.max(0, sections.findIndex((s) => s.key === current))
  const section = sections[index]
  const show = (v: OnboardingView, i: number) => {
    setCurrent(v.sections[Math.min(i, v.sections.length - 1)].key)
    document.getElementById('questions-top')?.scrollIntoView({ block: 'start' })
  }

  const change: Change = (q, value) => {
    if (!types[q.key]) setTypes({ ...types, [q.key]: q })
    const next = { ...drafts }
    if (sameAsSaved(q, value)) delete next[q.key]
    else next[q.key] = value
    setDrafts(next)
    setSavedKeys([])
    if (errors[q.key] || errors['']) {
      const rest = { ...errors }
      delete rest[q.key]
      delete rest['']
      setErrors(rest)
    }
  }

  // saveAll sends the drafts of the questions that show, then calls then with the new view.
  // Drafts for questions an answer has hidden are dropped. Dates are checked here first.
  const saveAll = (then?: (v: OnboardingView) => void) => {
    const bad: Record<string, string> = {}
    const answers: Record<string, AnswerValue> = {}
    for (const q of questions) {
      if (!(q.key in drafts)) continue
      if (q.type === 'date' && !isDate(((drafts[q.key] as string) ?? '').trim())) bad[q.key] = dateFormatError
      answers[q.key] = toAnswer(q, drafts[q.key])
    }
    if (Object.keys(bad).length > 0) {
      setErrors(bad)
      return
    }
    if (Object.keys(answers).length === 0) {
      setDrafts({})
      then?.(view.data)
      return
    }
    save.mutate(answers, { onSuccess: (v) => then?.(v) })
  }

  // Progress: answered and saved, plus questions answered here but not saved yet.
  const pending = questions.filter((q) => q.answer === null && q.key in drafts && toAnswer(q, drafts[q.key]) !== null).length
  const total = shown.total
  const errorCount = Object.keys(errors).length

  return (
    <div className="grid gap-4" id="questions-top">
      <div className="grid gap-2">
        <p className="text-[13px] text-muted-foreground" data-testid="answered-count">
          {shown.answered} of {total} questions answered. Questions appear as earlier answers make them relevant.
        </p>
        <div
          role="progressbar"
          aria-label="Questions answered"
          aria-valuemin={0}
          aria-valuemax={total}
          aria-valuenow={shown.answered}
          aria-valuetext={`${shown.answered} saved and ${pending} not saved yet, of ${total}`}
          className="flex h-2 overflow-hidden rounded-full bg-muted ring-1 ring-border ring-inset"
        >
          <div className="bg-primary transition-[width]" style={{ width: `${(shown.answered / total) * 100}%` }} />
          <div
            className="bg-[repeating-linear-gradient(135deg,var(--primary)_0_4px,transparent_4px_8px)] opacity-45 transition-[width]"
            style={{ width: `${(pending / total) * 100}%` }}
          />
        </div>
        <p className="flex gap-4 text-xs text-muted-foreground" aria-hidden="true">
          <span className="flex items-center gap-1.5">
            <span className="size-2.5 rounded-sm bg-primary" /> Saved {shown.answered}
          </span>
          <span className="flex items-center gap-1.5">
            <span className="size-2.5 rounded-sm bg-[repeating-linear-gradient(135deg,var(--primary)_0_2px,transparent_2px_4px)] opacity-60 ring-1 ring-primary/40" />
            Not saved yet {pending}
          </span>
        </p>
      </div>

      <div className="grid gap-4 md:grid-cols-[220px_1fr] md:items-start">
        <nav aria-label="Sections" className="rounded-lg border bg-card p-1.5 md:sticky md:top-32">
          <ul className="grid gap-0.5">
            {sections.map((s, i) => {
              const answered = s.questions.filter((q) => q.answer !== null).length
              const done = answered === s.questions.length
              const hasError = s.questions.some((q) => errors[q.key])
              const hasDraft = s.questions.some((q) => q.key in drafts)
              return (
                <li key={s.key}>
                  <button
                    type="button"
                    aria-current={i === index ? 'step' : undefined}
                    onClick={() => show(shown, i)}
                    className={`flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-[13px] ${
                      i === index ? 'bg-accent font-semibold text-accent-foreground' : 'hover:bg-muted'
                    }`}
                  >
                    {hasError ? (
                      <CircleAlert className="size-3.5 flex-none text-destructive" aria-label="needs fixing" />
                    ) : done ? (
                      <CircleCheck className="size-3.5 flex-none text-filed" aria-label="all answered" />
                    ) : (
                      <Circle className="size-3.5 flex-none text-muted-foreground" aria-hidden="true" />
                    )}
                    <span className="flex-1">{s.title}</span>
                    {hasDraft && <span className="size-1.5 rounded-full bg-primary" title="Unsaved answers" aria-label="unsaved answers" />}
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
                <div className="grid min-w-0 gap-1">
                  <Control
                    key={q.type === 'state_counts' ? `${saveCount}` : undefined}
                    q={q}
                    value={q.key in drafts ? drafts[q.key] : undefined}
                    change={change}
                    states={states.data ?? []}
                    invalid={!!errors[q.key]}
                  />
                  {errors[q.key] && <p className="text-xs text-destructive">{errors[q.key]}</p>}
                  {savedKeys.includes(q.key) && (
                    <p className="flex items-center gap-1 text-xs text-filed" role="status">
                      <Check className="size-3" aria-hidden="true" /> Saved
                    </p>
                  )}
                </div>
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-3 border-t px-4 py-3">
            {index > 0 && (
              <Button type="button" variant="outline" onClick={() => show(shown, index - 1)}>
                <ChevronLeft className="size-4" aria-hidden="true" /> Back
              </Button>
            )}
            <span className="text-[13px] text-muted-foreground">
              Section {index + 1} of {sections.length}
            </span>
            <span className="ml-auto text-[13px]" role="status">
              {errorCount > 0 ? (
                <span className="text-destructive">{errors[''] ?? 'Some answers need fixing; see the messages next to them.'}</span>
              ) : unsaved > 0 ? (
                <span className="text-muted-foreground">
                  {unsaved} unsaved {unsaved === 1 ? 'answer' : 'answers'}
                </span>
              ) : null}
            </span>
            <Button
              type="button"
              variant={index === sections.length - 1 ? 'default' : 'outline'}
              disabled={save.isPending || unsaved === 0}
              onClick={() => saveAll()}
            >
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
            {index < sections.length - 1 && (
              <Button type="button" disabled={save.isPending} onClick={() => saveAll((v) => show(v, index + 1))}>
                Next <ChevronRight className="size-4" aria-hidden="true" />
              </Button>
            )}
          </div>
        </section>
      </div>
    </div>
  )
}

// Control shows one question's input. value is the unsaved draft, or undefined for the saved answer.
function Control({ q, value, change, states, invalid }: {
  q: OnboardingQuestion
  value: AnswerValue | undefined
  change: Change
  states: State[]
  invalid: boolean
}) {
  const id = `q-${q.key}`
  const has = value !== undefined
  switch (q.type) {
    case 'yes_no':
      return <YesNo id={id} q={q} value={has ? (value as boolean | null) : (q.answer as boolean | null)} change={change} />
    case 'single':
      return (
        <select id={id} className={selectClass} aria-invalid={invalid}
          value={((has ? value : q.answer) as string | null) ?? ''}
          onChange={(e) => change(q, e.target.value === '' ? null : e.target.value)}>
          <option value="">Select…</option>
          {q.options?.map((o) => (
            <option key={o.value} value={o.value}>{o.label}</option>
          ))}
        </select>
      )
    case 'multi':
      return <Checkboxes id={id} items={q.options ?? []} value={((has ? value : q.answer) as string[] | null) ?? []} onChange={(v) => change(q, v)} />
    case 'states':
      return (
        <Checkboxes id={id} items={states.map((s) => ({ value: s.code, label: s.name }))}
          value={((has ? value : q.answer) as string[] | null) ?? []} onChange={(v) => change(q, v)} scroll />
      )
    case 'money': {
      const text = has ? (value as string) : savedMoney(q)
      return (
        <div className="relative">
          <span className="pointer-events-none absolute inset-y-0 left-3 flex items-center text-sm text-muted-foreground" aria-hidden="true">
            ₹
          </span>
          <Input id={id} inputMode="decimal" className="pl-7 text-right tabular-nums" placeholder="0.00" aria-invalid={invalid}
            value={text}
            onChange={(e) => change(q, e.target.value)}
            onBlur={() => {
              // Regroup whatever was typed or pasted, e.g. "15000000" -> "1,50,00,000.00".
              const grouped = groupRupees(text)
              if (grouped !== text) change(q, grouped)
            }} />
        </div>
      )
    }
    case 'integer':
      return (
        <Input id={id} type="number" min={0} step={1} aria-invalid={invalid}
          value={has ? (value as string) : q.answer === null ? '' : String(q.answer)}
          onChange={(e) => change(q, e.target.value)} />
      )
    case 'date':
      return (
        <DateInput id={id} label={q.text} invalid={invalid}
          value={((has ? value : q.answer) as string | null) ?? ''}
          onChange={(v) => change(q, v)} />
      )
    case 'text':
      return (
        <Input id={id} aria-invalid={invalid}
          value={((has ? value : q.answer) as string | null) ?? ''}
          onChange={(e) => change(q, e.target.value)} />
      )
    case 'state_counts':
      return (
        <StateCounts id={id} value={((has ? value : q.answer) as StateCount[] | null) ?? []} states={states}
          onChange={(v) => change(q, v)} />
      )
  }
}

function Checkboxes({ id, items, value, onChange, scroll }: {
  id: string
  items: { value: string; label: string }[]
  value: string[]
  onChange: (v: string[]) => void
  scroll?: boolean
}) {
  const toggle = (item: string, on: boolean) => onChange(on ? [...value, item] : value.filter((v) => v !== item))
  return (
    <div id={id} className={`grid gap-1 text-sm ${scroll ? 'max-h-48 overflow-y-auto rounded-md border p-2' : ''}`}>
      {items.map((it) => (
        <label key={it.value} className="flex items-center gap-2">
          <input type="checkbox" checked={value.includes(it.value)} onChange={(e) => toggle(it.value, e.target.checked)} />
          {it.label}
        </label>
      ))}
    </div>
  )
}

// StateCounts keeps its own rows, so a row whose state is not picked yet can exist; the answer
// changes once every row has a state.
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
        <div key={i} className="grid gap-2 rounded-md border p-2">
          <div className="flex gap-2">
            <select aria-label="State" className={selectClass} value={r.state}
              onChange={(e) => commit(rows.map((x, j) => (j === i ? { ...x, state: e.target.value } : x)))}>
              <option value="">Select…</option>
              {states.map((s) => (
                <option key={s.code} value={s.code}>{s.name}</option>
              ))}
            </select>
            <Button type="button" variant="ghost" size="icon" aria-label="Remove" title="Remove"
              className="flex-none text-destructive hover:bg-overdue-soft hover:text-destructive"
              onClick={() => commit(rows.filter((_, j) => j !== i))}>
              <X className="size-4" aria-hidden="true" />
            </Button>
          </div>
          <label className="flex items-center gap-2 text-[13px] text-muted-foreground">
            Employees
            <Input aria-label="Employees" type="number" min={0} className="w-28" value={String(r.count)}
              onChange={(e) => commit(rows.map((x, j) => (j === i ? { ...x, count: Number(e.target.value) } : x)))} />
          </label>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" className="w-fit" onClick={() => setRows([...rows, { state: '', count: 0 }])}>
        Add state
      </Button>
    </div>
  )
}

// YesNo is two buttons named by the question. Clicking the chosen one again clears the answer.
function YesNo({ id, q, value, change }: { id: string; q: OnboardingQuestion; value: boolean | null; change: Change }) {
  return (
    <div id={id} role="group" aria-labelledby={`label-${q.key}`} className="flex w-fit overflow-hidden rounded-md border border-input">
      {[true, false].map((v) => (
        <button
          key={String(v)}
          type="button"
          aria-pressed={value === v}
          onClick={() => change(q, value === v ? null : v)}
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
