// Amounts arrive from the server as whole paise (integers). They are formatted by splitting
// digits, never by dividing, so no floating-point rounding can creep in (CLAUDE.md rule 1).

/** Formats paise as rupees with Indian digit grouping, e.g. 12345678 -> "₹1,23,456.78". */
export function formatRupees(paise: number): string {
  if (!Number.isSafeInteger(paise)) {
    throw new Error(`not a whole number of paise: ${paise}`)
  }
  const negative = paise < 0
  const digits = String(Math.abs(paise)).padStart(3, '0')
  const whole = digits.slice(0, -2)
  const fraction = digits.slice(-2)

  let head = whole.slice(0, -3)
  const tail = whole.slice(-3)
  const groups: string[] = []
  while (head.length > 2) {
    groups.unshift(head.slice(-2))
    head = head.slice(0, -2)
  }
  if (head) groups.unshift(head)
  const grouped = groups.length > 0 ? `${groups.join(',')},${tail}` : tail

  return `${negative ? '-' : ''}₹${grouped}.${fraction}`
}
