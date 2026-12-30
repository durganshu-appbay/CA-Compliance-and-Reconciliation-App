import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FieldErrors, type SubmissionResult, api } from '@/lib/api'
import { formatDate } from '@/lib/dates'

const kindName: Record<SubmissionResult['kind'], string> = { ecr: 'ECR', esic: 'ESIC file', tds: 'TDS statement' }

// PortalResult records what the portal said about a file the app made (accepted, or rejected with
// the portal's message), so we learn whether the portals accept the app's files.
export function PortalResult({ companyId, kind, period }: { companyId: number; kind: SubmissionResult['kind']; period: string }) {
  const queryClient = useQueryClient()
  const results = useQuery({ queryKey: ['submission-results', companyId], queryFn: () => api.submissionResults(companyId) })
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  const record = useMutation({
    mutationFn: (result: 'accepted' | 'rejected') => api.recordSubmissionResult(companyId, { kind, period, result, note }),
    onSuccess: () => {
      setNote('')
      setError('')
      void queryClient.invalidateQueries({ queryKey: ['submission-results', companyId] })
    },
    onError: (e) => setError(e instanceof FieldErrors ? Object.values(e.errors).join(' ') : e.message),
  })
  const latest = results.data?.find((r) => r.kind === kind && r.period === period)
  return (
    <div className="grid gap-2 border-t pt-3" data-testid={`portal-result-${kind}`}>
      <p className="text-[13px] font-medium">What did the portal say about this {kindName[kind]}?</p>
      {latest && (
        <p className="text-[13px]">
          {latest.result === 'accepted' ? 'Accepted by portal' : 'Rejected'}
          {latest.note && `: ${latest.note}`} ({latest.recordedBy}, {formatDate(latest.recordedAt.slice(0, 10))})
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={`Portal's message for the ${kindName[kind]}`}
          placeholder="The portal's message (needed when rejected)"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          className="w-96"
        />
        <Button type="button" size="sm" variant="outline" disabled={record.isPending} onClick={() => record.mutate('accepted')}>
          Accepted by portal
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={record.isPending} onClick={() => record.mutate('rejected')}>
          Rejected
        </Button>
      </div>
      {error && <p role="alert" className="text-destructive">{error}</p>}
    </div>
  )
}
