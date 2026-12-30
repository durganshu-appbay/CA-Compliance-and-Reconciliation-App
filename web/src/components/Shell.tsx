import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Bot, Building2, LogOut, SlidersHorizontal } from 'lucide-react'
import { type ComponentType, useEffect } from 'react'
import { type Role, type User, api, roleLabels } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Link, leave, matchRoute, navigate, stay, usePath, usePendingLeave } from '@/lib/router'
import { AiModelPage } from '@/pages/AiModelPage'
import { CompaniesPage } from '@/pages/CompaniesPage'
import { CompanyPage } from '@/pages/CompanyPage'
import { ComplianceValuesPage } from '@/pages/ComplianceValuesPage'

type NavItem = { label: string; href: string; icon: ComponentType<{ className?: string }>; roles: Role[] }

// Each later step adds its screens here with the roles that may see them.
// The server still checks the role on every request; hiding a link is only a convenience.
const nav: NavItem[] = [
  { label: 'Companies', href: '/companies', icon: Building2, roles: ['ca', 'manager', 'trainee', 'admin'] },
  { label: 'Compliance values', href: '/settings/compliance-values', icon: SlidersHorizontal, roles: ['ca', 'manager', 'trainee', 'admin'] },
  { label: 'AI model', href: '/settings/ai-model', icon: Bot, roles: ['admin'] },
]

export function Shell({ user }: { user: User }) {
  const queryClient = useQueryClient()
  const path = usePath()
  const route = matchRoute(path)
  const logout = useMutation({
    mutationFn: api.logout,
    onSettled: () => queryClient.resetQueries({ queryKey: ['me'] }),
  })

  // "/" and "/companies/:id" show the same page as their full address: write that address.
  useEffect(() => {
    if (route.page === 'companies' && path !== '/companies') navigate('/companies', true)
    if (route.page === 'company' && !path.endsWith(`/${route.tab}`)) navigate(`/companies/${route.id}/${route.tab}`, true)
  }, [path, route])

  return (
    <div className="flex h-screen overflow-hidden">
      {/* Below 1024px (tablets) the sidebar keeps only its icons. */}
      <aside className="flex w-14 flex-none flex-col border-r bg-card px-2 py-4 lg:w-[204px] lg:px-3">
        <div className="px-1.5 pb-4 text-[15px] font-semibold lg:px-2.5">
          <span className="hidden lg:inline">CA Compliance</span>
          <span className="lg:hidden" aria-hidden="true">CA</span>
        </div>
        <nav aria-label="Main">
          <ul className="grid gap-1">
            {nav
              .filter((item) => item.roles.includes(user.role))
              .map((item) => {
                const current = path === item.href || path.startsWith(`${item.href}/`)
                return (
                  <li key={item.href}>
                    <Link
                      href={item.href}
                      aria-current={current ? 'page' : undefined}
                      title={item.label}
                      className={`flex items-center gap-2.5 rounded-md px-2.5 py-2 font-medium ${
                        current ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:bg-muted'
                      }`}
                    >
                      <item.icon className="size-[17px] flex-none" />
                      <span className="max-lg:sr-only">{item.label}</span>
                    </Link>
                  </li>
                )
              })}
          </ul>
        </nav>
        <div className="mt-auto border-t px-1 pt-3 lg:px-2.5">
          <div className="max-lg:sr-only">
            <div className="font-semibold">{user.name}</div>
            <div className="text-[13px] text-muted-foreground">{roleLabels[user.role]}</div>
          </div>
          <button
            type="button"
            onClick={() => logout.mutate()}
            disabled={logout.isPending}
            title="Sign out"
            className="mt-2 flex items-center gap-2 rounded-md px-1.5 py-1 text-muted-foreground hover:text-foreground lg:px-0"
          >
            <LogOut className="size-[15px]" />
            <span className="max-lg:sr-only">Sign out</span>
          </button>
        </div>
      </aside>

      <main className="min-w-0 flex-1 overflow-y-auto">
        {route.page === 'companies' && <CompaniesPage onOpen={(c) => navigate(`/companies/${c.id}/details`)} />}
        {route.page === 'company' && <CompanyPage companyId={route.id} tab={route.tab} />}
        {route.page === 'compliance-values' && <ComplianceValuesPage />}
        {route.page === 'ai-model' && <AiModelPage />}
        {route.page === 'not-found' && (
          <div className="p-6">
            <h1 className="text-[19px] font-semibold">Page not found</h1>
            <p className="mt-1 text-muted-foreground">
              There is nothing at this address. <Link href="/companies" className="text-primary underline">Go to Companies</Link>.
            </p>
          </div>
        )}
      </main>
      <LeaveDialog />
    </div>
  )
}

// LeaveDialog asks before a move would drop unsaved changes (see setLeaveGuard).
function LeaveDialog() {
  const open = usePendingLeave()
  return (
    <Dialog open={open} onOpenChange={(o) => !o && stay()}>
      <DialogContent className="sm:max-w-sm" showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>Discard unsaved changes?</DialogTitle>
          <DialogDescription>Your changes to this company's details have not been saved.</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={stay}>
            Keep editing
          </Button>
          <Button type="button" variant="destructive" onClick={leave}>
            Discard changes
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
