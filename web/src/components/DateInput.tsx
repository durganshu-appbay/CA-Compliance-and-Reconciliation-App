import { CalendarDays } from 'lucide-react'
import { useRef, useState } from 'react'
import { Input } from '@/components/ui/input'
import { fromDMY, toDMY } from '@/lib/dates'

export const dateFormatError = 'Enter the date as DD-MM-YYYY, for example 14-06-2019.'

/**
 * DateInput is a free-text date box (DD-MM-YYYY) with a calendar button beside it that opens
 * the browser's own date picker. value and onChange use "YYYY-MM-DD", as the server does; text
 * that is not a real date is passed on as typed, and isDate tells the two apart.
 */
export function DateInput({ id, value, onChange, onBlur, max, invalid, label }: {
  id: string
  value: string
  onChange: (value: string) => void
  onBlur?: () => void
  max?: string
  invalid?: boolean
  label?: string
}) {
  const picker = useRef<HTMLInputElement>(null)
  const [text, setText] = useState(toDMY(value))
  // Follow a value set from outside (the picker, or a reset), without fighting the typing.
  const [seen, setSeen] = useState(value)
  if (value !== seen) {
    setSeen(value)
    if (fromDMY(text) !== value) setText(toDMY(value))
  }
  const typed = (t: string) => {
    setText(t)
    const iso = t.trim() === '' ? '' : fromDMY(t)
    const next = iso ?? t
    setSeen(next)
    onChange(next)
  }
  return (
    <div className="relative flex gap-1.5">
      <Input
        id={id}
        value={text}
        className="bg-card"
        placeholder="DD-MM-YYYY"
        inputMode="numeric"
        autoComplete="off"
        aria-invalid={invalid}
        onChange={(e) => typed(e.target.value)}
        onBlur={() => {
          const iso = fromDMY(text)
          if (iso) setText(toDMY(iso))
          onBlur?.()
        }}
      />
      <button
        type="button"
        aria-label={`Pick ${label ?? 'a date'} from a calendar`}
        className="grid size-9 flex-none place-items-center rounded-md border border-input bg-card text-muted-foreground hover:bg-muted"
        onClick={() => picker.current?.showPicker()}
      >
        <CalendarDays className="size-4" aria-hidden="true" />
      </button>
      {/* The browser's picker, opened by the button; it never takes focus itself. */}
      <input
        ref={picker}
        type="date"
        tabIndex={-1}
        aria-hidden="true"
        max={max}
        value={isDate(value) ? value : ''}
        onChange={(e) => {
          setText(toDMY(e.target.value))
          setSeen(e.target.value)
          onChange(e.target.value)
        }}
        className="pointer-events-none absolute right-0 bottom-0 size-px opacity-0"
      />
    </div>
  )
}

/** isDate is true for "" (no date) and for a real "YYYY-MM-DD" date. */
export function isDate(v: string): boolean {
  return v === '' || (/^\d{4}-\d{2}-\d{2}$/.test(v) && fromDMY(toDMY(v)) === v)
}
