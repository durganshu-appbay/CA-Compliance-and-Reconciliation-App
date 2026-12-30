// Rates arrive from the server as whole basis points (1% = 100). They are shown and read by
// splitting digits, never by dividing, so no floating-point rounding can creep in (CLAUDE.md rule 1).

/** formatPercent shows basis points as a percentage: 833 -> "8.33%", 1800 -> "18%". */
export function formatPercent(bp: number): string {
  if (!Number.isSafeInteger(bp) || bp < 0) throw new Error(`not whole basis points: ${bp}`)
  const digits = String(bp).padStart(3, '0')
  const fraction = digits.slice(-2).replace(/0+$/, '')
  return `${digits.slice(0, -2)}${fraction ? `.${fraction}` : ''}%`
}

/** parsePercent reads "8.33", "8.33%" or "18" into basis points; null if it is not a rate with at most two decimals. */
export function parsePercent(text: string): number | null {
  const m = /^(\d+)(?:\.(\d{1,2}))?\s*%?$/.exec(text.trim())
  if (!m) return null
  const bp = Number(m[1].replace(/^0+(?=\d)/, '') + (m[2] ?? '').padEnd(2, '0'))
  return Number.isSafeInteger(bp) ? bp : null
}
