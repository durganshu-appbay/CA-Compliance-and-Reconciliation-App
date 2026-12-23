import { useQuery } from '@tanstack/react-query'
import { Shell } from '@/components/Shell'
import { ApiError, api } from '@/lib/api'
import { LoginPage } from '@/pages/LoginPage'

export default function App() {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me })

  if (me.isPending) {
    return <p className="p-8 text-muted-foreground">Loading…</p>
  }
  if (me.error instanceof ApiError && me.error.status === 401) {
    return <LoginPage />
  }
  if (me.isError) {
    return <p className="p-8 text-destructive">Could not reach the server. Check that it is running and reload.</p>
  }
  return <Shell user={me.data} />
}
