// A small router on the browser's History API: each page and tab has its own address, so
// refresh, Back and Forward work. The Go server and the Vite dev server both answer any path
// with the app. Paths: /companies, /companies/:id/:tab , /settings/compliance-values and /settings/ai-model.
import { type AnchorHTMLAttributes, type MouseEvent, useSyncExternalStore } from 'react'

const CHANGE = 'app:navigate'

function subscribe(onChange: () => void) {
  window.addEventListener('popstate', onChange)
  window.addEventListener(CHANGE, onChange)
  return () => {
    window.removeEventListener('popstate', onChange)
    window.removeEventListener(CHANGE, onChange)
  }
}

/** usePath returns the current path, re-rendering when it changes. */
export function usePath(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname)
}

/** navigate goes to a path; replace swaps the history entry instead of adding one. */
export function navigate(path: string, replace = false) {
  if (path === window.location.pathname) return
  if (guard?.()) {
    pending = { path, replace }
    window.dispatchEvent(new Event(PENDING))
    return
  }
  go(path, replace)
}

function go(path: string, replace: boolean) {
  window.history[replace ? 'replaceState' : 'pushState'](null, '', path)
  shownPath = path
  window.dispatchEvent(new Event(CHANGE))
  window.scrollTo(0, 0)
}

// Leaving with unsaved changes. A screen with changes sets a guard; while it says there are
// changes, navigate holds the move as "pending" until the person confirms or stays.
const PENDING = 'app:leave-pending'
let guard: (() => boolean) | null = null
let pending: { path: string; replace: boolean } | null = null
let shownPath = window.location.pathname

/** setLeaveGuard registers (or, with null, removes) the check for unsaved changes. */
export function setLeaveGuard(g: (() => boolean) | null) {
  guard = g
}

// Back and Forward change the address before anyone can ask: put the shown page back, and
// hold the move like any other.
window.addEventListener('popstate', () => {
  const to = window.location.pathname
  if (to !== shownPath && guard?.()) {
    window.history.pushState(null, '', shownPath)
    pending = { path: to, replace: false }
    window.dispatchEvent(new Event(PENDING))
    return
  }
  shownPath = to
})

function subscribePending(onChange: () => void) {
  window.addEventListener(PENDING, onChange)
  return () => window.removeEventListener(PENDING, onChange)
}

/** usePendingLeave is true while a move waits for the person to confirm leaving. */
export function usePendingLeave(): boolean {
  return useSyncExternalStore(subscribePending, () => pending !== null)
}

/** leave makes the pending move, dropping the unsaved changes; stay cancels it. */
export function leave() {
  const p = pending
  pending = null
  guard = null
  window.dispatchEvent(new Event(PENDING))
  if (p) go(p.path, p.replace)
}
export function stay() {
  pending = null
  window.dispatchEvent(new Event(PENDING))
}

export const companyTabs = ['details', 'questions', 'forms', 'calendar', 'documents', 'portal', 'books', 'returns', 'liabilities', 'tds', 'payroll', 'push', 'gstr1'] as const
export type CompanyTab = (typeof companyTabs)[number]

export type Route =
  | { page: 'companies' }
  | { page: 'company'; id: number; tab: CompanyTab }
  | { page: 'compliance-values' }
  | { page: 'ai-model' }
  | { page: 'not-found' }

/** matchRoute reads a path; "/" and "/companies/:id" lead to their defaults. */
export function matchRoute(path: string): Route {
  const parts = path.split('/').filter(Boolean)
  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'companies')) return { page: 'companies' }
  if (path === '/settings/compliance-values') return { page: 'compliance-values' }
  if (path === '/settings/ai-model') return { page: 'ai-model' }
  if (parts[0] === 'companies' && /^\d+$/.test(parts[1] ?? '')) {
    const tab = (parts[2] ?? 'details') as CompanyTab
    if (parts.length <= 3 && companyTabs.includes(tab)) return { page: 'company', id: Number(parts[1]), tab }
  }
  return { page: 'not-found' }
}

export const companyPath = (id: number, tab: CompanyTab = 'details') => `/companies/${id}/${tab}`

/** Link is an ordinary link (open in new tab, copy address) that navigates in place on a plain click. */
export function Link({ href, onClick, ...props }: AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) {
  return (
    <a
      href={href}
      onClick={(e: MouseEvent<HTMLAnchorElement>) => {
        onClick?.(e)
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        navigate(href)
      }}
      {...props}
    />
  )
}
