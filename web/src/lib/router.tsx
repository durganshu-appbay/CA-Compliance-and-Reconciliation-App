// A small router on the browser's History API: each page and tab has its own address, so
// refresh, Back and Forward work. The Go server and the Vite dev server both answer any path
// with the app. Paths: /companies and /companies/:id/:tab.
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
  window.history[replace ? 'replaceState' : 'pushState'](null, '', path)
  window.dispatchEvent(new Event(CHANGE))
  window.scrollTo(0, 0)
}

export const companyTabs = ['details', 'questions', 'forms', 'calendar', 'documents', 'gstr1'] as const
export type CompanyTab = (typeof companyTabs)[number]

export type Route =
  | { page: 'companies' }
  | { page: 'company'; id: number; tab: CompanyTab }
  | { page: 'not-found' }

/** matchRoute reads a path; "/" and "/companies/:id" lead to their defaults. */
export function matchRoute(path: string): Route {
  const parts = path.split('/').filter(Boolean)
  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'companies')) return { page: 'companies' }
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
