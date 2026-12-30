// RecalcNotice says a prepared form or reconciliation used a compliance value that has since
// changed. Nothing was changed: the person works it out again.
export function RecalcNotice({ reasons, action }: { reasons: string[] | undefined; action: string }) {
  if (!reasons || reasons.length === 0) return null
  return (
    <div role="status" className="rounded-md border border-caution-line bg-caution-soft px-3 py-2" data-testid="recalc-notice">
      <p className="font-medium">A value it used has changed since: {action} to use the new one.</p>
      <ul className="list-disc pl-5">
        {reasons.map((r) => (
          <li key={r}>{r}</li>
        ))}
      </ul>
    </div>
  )
}
