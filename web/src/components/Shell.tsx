import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { type Company, type Role, type User, api, roleLabels } from '@/lib/api'
import { CompaniesPage } from '@/pages/CompaniesPage'
import { CompanyPage } from '@/pages/CompanyPage'

type NavItem = { label: string; roles: Role[] }

// Each later step adds its screens here with the roles that may see them.
// The server still checks the role on every request; hiding a link is only a convenience.
const nav: NavItem[] = [{ label: 'Companies', roles: ['ca', 'manager', 'trainee', 'admin'] }]

export function Shell({ user }: { user: User }) {
  const queryClient = useQueryClient()
  const [company, setCompany] = useState<Company | null>(null)
  const logout = useMutation({
    mutationFn: api.logout,
    onSettled: () => queryClient.resetQueries({ queryKey: ['me'] }),
  })

  return (
    <div className="flex min-h-screen flex-col">
      <header className="flex items-center justify-between border-b px-6 py-3">
        <span className="font-semibold">CA Compliance</span>
        <div className="flex items-center gap-4 text-sm">
          <span>
            {user.name} <span className="text-muted-foreground">({roleLabels[user.role]})</span>
          </span>
          <Button variant="outline" size="sm" onClick={() => logout.mutate()} disabled={logout.isPending}>
            Sign out
          </Button>
        </div>
      </header>
      <div className="flex flex-1">
        <nav className="w-48 border-r p-4">
          <ul className="grid gap-1 text-sm">
            {nav
              .filter((item) => item.roles.includes(user.role))
              .map((item) => (
                <li key={item.label}>
                  <button
                    type="button"
                    onClick={() => setCompany(null)}
                    className="w-full rounded-md bg-muted px-3 py-2 text-left font-medium"
                  >
                    {item.label}
                  </button>
                </li>
              ))}
          </ul>
        </nav>
        <main className="flex-1 p-6">
          {company ? (
            <CompanyPage company={company} onBack={() => setCompany(null)} />
          ) : (
            <CompaniesPage onOpen={setCompany} />
          )}
        </main>
      </div>
    </div>
  )
}
