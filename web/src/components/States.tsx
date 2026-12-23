import type { ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

/** LoadingRows is a skeleton for a list or table while data loads. */
export function LoadingRows({ label, rows = 6 }: { label: string; rows?: number }) {
  return (
    <div className="grid gap-2 rounded-lg border bg-card p-3" aria-busy="true" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-5 rounded" style={{ width: `${90 - (i % 3) * 15}%` }} />
      ))}
    </div>
  )
}

/** ErrorState says what failed, what to try, and offers a retry. */
export function ErrorState({ message, hint, onRetry }: { message: string; hint?: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="rounded-lg border bg-card p-4">
      <p className="text-destructive">{message}</p>
      <p className="mt-1 text-muted-foreground">{hint ?? 'Check that the server is running, then try again.'}</p>
      {onRetry && (
        <Button variant="outline" size="sm" className="mt-3" onClick={onRetry}>
          Try again
        </Button>
      )}
    </div>
  )
}

/** Panel is a white card with an optional heading row, used for sections on every screen. */
export function Panel({ title, aside, children, id }: { title?: ReactNode; aside?: ReactNode; children: ReactNode; id?: string }) {
  return (
    <section id={id} className="scroll-mt-40 rounded-lg border bg-card">
      {title && (
        <div className="flex items-baseline justify-between gap-3 border-b px-4 py-2.5">
          <h2 className="text-sm font-semibold">{title}</h2>
          {aside && <span className="text-[13px] text-muted-foreground">{aside}</span>}
        </div>
      )}
      <div className="p-4">{children}</div>
    </section>
  )
}
