import { CircleAlert, CircleCheck, Clock, History, ShieldQuestion } from 'lucide-react'
import type { CalendarEntry } from '@/lib/api'

type Status = CalendarEntry['status']

// Each status has an icon and a label as well as a colour, so it never depends on colour alone.
export const statusStyle: Record<Status, { label: string; icon: typeof Clock; badge: string; tile: string; text: string }> = {
  overdue: { label: 'Overdue', icon: CircleAlert, badge: 'bg-overdue-soft text-overdue', tile: 'bg-overdue-soft text-overdue', text: 'text-overdue' },
  backlog: { label: 'Backlog', icon: History, badge: 'bg-backlog-soft text-backlog', tile: 'bg-backlog-soft text-backlog', text: 'text-backlog' },
  upcoming: { label: 'Upcoming', icon: Clock, badge: 'bg-upcoming-soft text-upcoming', tile: 'bg-upcoming-soft text-upcoming', text: 'text-upcoming' },
  filed: { label: 'Filed', icon: CircleCheck, badge: 'bg-filed-soft text-filed', tile: 'bg-filed-soft text-filed', text: 'text-filed' },
}

export function StatusBadge({ status }: { status: Status }) {
  const s = statusStyle[status]
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-[5px] px-[7px] py-0.5 text-xs font-medium whitespace-nowrap ${s.badge}`}>
      <s.icon className="size-[13px]" aria-hidden="true" />
      {s.label}
    </span>
  )
}

/** CaCheckBadge marks a result that rests on a rule a CA has not yet confirmed. */
export function CaCheckBadge() {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-[5px] border border-caution-line bg-caution-soft px-[7px] py-px text-xs whitespace-nowrap text-caution">
      <ShieldQuestion className="size-[13px]" aria-hidden="true" />
      needs CA check
    </span>
  )
}
