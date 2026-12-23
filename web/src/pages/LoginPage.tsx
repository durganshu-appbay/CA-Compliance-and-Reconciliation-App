import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError, api } from '@/lib/api'

const schema = z.object({
  email: z.email('Enter a valid email'),
  password: z.string().min(1, 'Enter your password'),
})
type Fields = z.infer<typeof schema>

export function LoginPage() {
  const queryClient = useQueryClient()
  const form = useForm<Fields>({ resolver: zodResolver(schema) })
  const login = useMutation({
    mutationFn: (f: Fields) => api.login(f.email, f.password),
    onSuccess: (user) => queryClient.setQueryData(['me'], user),
  })

  const loginError =
    login.error instanceof ApiError && login.error.status === 401
      ? 'Email or password is incorrect.'
      : login.error
        ? 'Could not sign in. Try again.'
        : null

  return (
    <main className="flex min-h-screen items-center justify-center bg-background p-4">
      <Card className="w-full max-w-sm gap-4 rounded-lg py-5 shadow-none">
        <CardHeader className="px-5">
          <CardTitle className="text-[17px]">CA Compliance</CardTitle>
          <p className="text-[13px] text-muted-foreground">Sign in with your firm account.</p>
        </CardHeader>
        <CardContent className="px-5">
          <form className="grid gap-4" onSubmit={form.handleSubmit((f) => login.mutate(f))} noValidate>
            <div className="grid gap-1.5">
              <Label htmlFor="email">Email</Label>
              <Input id="email" type="email" autoComplete="username" {...form.register('email')} />
              {form.formState.errors.email && (
                <p className="text-xs text-destructive">{form.formState.errors.email.message}</p>
              )}
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="password">Password</Label>
              <Input id="password" type="password" autoComplete="current-password" {...form.register('password')} />
              {form.formState.errors.password && (
                <p className="text-xs text-destructive">{form.formState.errors.password.message}</p>
              )}
            </div>
            {loginError && (
              <p role="alert" className="text-sm text-destructive">
                {loginError}
              </p>
            )}
            <Button type="submit" disabled={login.isPending}>
              {login.isPending ? 'Signing in…' : 'Sign in'}
            </Button>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}
