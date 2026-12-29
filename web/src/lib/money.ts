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

/**
 * groupRupees reformats typed rupees ("15000000", "1,50,00,000" or "150000.5") with Indian
 * digit grouping ("1,50,00,000.00"), by splitting digits. Text that is not a plain amount
 * comes back unchanged, so the server can say what is wrong with it.
 */
export function groupRupees(text: string): string {
  const m = /^(\d[\d,]*)(?:\.(\d{1,2}))?$/.exec(text.trim().replace(/^₹\s*/, ''))
  if (!m) return text
  const whole = m[1].replace(/,/g, '').replace(/^0+(?=\d)/, '')
  const paise = Number(whole + (m[2] ?? '').padEnd(2, '0'))
  if (!Number.isSafeInteger(paise)) return text
  return formatRupees(paise).replace('₹', '')
}

/**
 * parsePaise reads typed rupees ("1,500", "-12.5", "₹0") into whole paise by splitting digits,
 * never through floating point. It returns null for text that is not an amount with at most two
 * decimal places.
 */
export function parsePaise(text: string): number | null {
  const m = /^(-)?(\d[\d,]*)(?:\.(\d{1,2}))?$/.exec(text.trim().replace(/^(-?)₹\s*/, '$1'))
  if (!m) return null
  const digits = m[2].replace(/,/g, '').replace(/^0+(?=\d)/, '') + (m[3] ?? '').padEnd(2, '0')
  const paise = Number(digits)
  if (!Number.isSafeInteger(paise)) return null
  return m[1] && paise !== 0 ? -paise : paise
}
