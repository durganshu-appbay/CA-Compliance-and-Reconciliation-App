// Dates arrive from the server as "YYYY-MM-DD". They are read as calendar dates (UTC midnight),
// so the computer's time zone cannot shift them a day, and "today" is always the date the server
// sends (the calendar's "as of"), never the computer's clock.

const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const monthsLong = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

function parts(iso: string): [number, number, number] {
  const [y, m, d] = iso.split('-').map(Number)
  return [y, m, d]
}

/** formatDate shows "2026-11-11" as "11 Nov 2026". */
export function formatDate(iso: string): string {
  const [y, m, d] = parts(iso)
  return `${d} ${months[m - 1]} ${y}`
}

/** monthKey is "2026-11"; monthLabel shows it as "November 2026". */
export const monthKey = (iso: string) => iso.slice(0, 7)
export function monthLabel(key: string): string {
  const [y, m] = parts(`${key}-01`)
  return `${monthsLong[m - 1]} ${y}`
}
export const monthName = (key: string) => monthsLong[parts(`${key}-01`)[1] - 1]

/** daysBetween counts whole days from a to b (negative when b is earlier). */
export function daysBetween(a: string, b: string): number {
  const [ay, am, ad] = parts(a)
  const [by, bm, bd] = parts(b)
  return Math.round((Date.UTC(by, bm - 1, bd) - Date.UTC(ay, am - 1, ad)) / 86_400_000)
}

/** dayMonth shows "2026-12-01" as "1 Dec"; monthYear shows "2026-12" as "Dec 2026". */
export function dayMonth(iso: string): string {
  const [, m, d] = parts(iso)
  return `${d} ${months[m - 1]}`
}
export function monthYear(key: string): string {
  const [y, m] = parts(`${key}-01`)
  return `${months[m - 1]} ${y}`
}

/** toDMY shows "2019-06-14" as "14-06-2019", the format people type. */
export function toDMY(iso: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(iso)) return iso
  const [y, m, d] = iso.split('-')
  return `${d}-${m}-${y}`
}

/**
 * fromDMY reads a typed date, "14-06-2019" (or with / or .), as "2019-06-14". It returns null
 * when the text is not a real calendar date, such as 31-02-2026.
 */
export function fromDMY(text: string): string | null {
  const m = /^(\d{1,2})[-/.](\d{1,2})[-/.](\d{4})$/.exec(text.trim())
  if (!m) return null
  const [d, mo, y] = [Number(m[1]), Number(m[2]), Number(m[3])]
  const t = new Date(Date.UTC(y, mo - 1, d))
  if (t.getUTCFullYear() !== y || t.getUTCMonth() !== mo - 1 || t.getUTCDate() !== d) return null
  return `${m[3]}-${String(mo).padStart(2, '0')}-${String(d).padStart(2, '0')}`
}
