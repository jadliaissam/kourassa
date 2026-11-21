import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { useToast } from '../ui/toast-context'
import { classError } from '../workspace/classes-api'
import { decideJoins, pendingQuery } from '../workspace/class-members-api'

// The professor's join queue on the class Overview (M1-T05): the pending
// requests with bulk approve and reject. Live: join.requested refetches it.
// Hidden while nothing waits. Spec: docs/specs/class-members.md. Since
// UX2-T03 the Overview opens it in a dialog from the "À traiter" item
// (`onEmpty`: the dialog closes once it is empty).

export function JoinQueue({ classId, onEmpty, readOnly = false }: { classId: string; onEmpty?: () => void; readOnly?: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const pending = useQuery(pendingQuery(classId))
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const rows = pending.data?.members ?? []
  // Only ids still in the queue count (another tab may have decided some).
  const picked = rows.filter((m) => selected.has(m.id)).map((m) => m.id)
  const decide = useMutation({
    mutationFn: ({ ids, decision }: { ids: string[]; decision: 'approve' | 'reject' }) => decideJoins(queryClient, classId, ids, decision),
    onSuccess: (count, { decision }) => {
      setSelected(new Set())
      toast.push({ kind: 'success', message: t(decision === 'approve' ? 'joinQueue.approved' : 'joinQueue.rejected', { count }) })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(classError(err)?.key ?? errorMessageKey(err)) }),
  })

  const empty = pending.isSuccess && rows.length === 0
  useEffect(() => {
    if (empty) onEmpty?.()
  }, [empty, onEmpty])

  if (pending.isPending || empty) return null
  if (pending.isError) return <FormError testId="join-queue-error" message={t(errorMessageKey(pending.error))} />

  const all = picked.length === rows.length
  const toggle = (id: string, on: boolean) =>
    setSelected((s) => {
      const next = new Set(s)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })
  const run = (decision: 'approve' | 'reject', ids: string[]) => {
    if (!decide.isPending && ids.length > 0) decide.mutate({ ids, decision })
  }

  return (
    <section
      data-testid="join-queue"
      aria-labelledby="join-queue-title"
      className="flex flex-col gap-4"
    >
      <div data-testid="join-queue-head" className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="join-queue-title" data-testid="join-queue-title" className="text-base font-semibold">
          {t('joinQueue.title', { count: rows.length })}
          {pending.data?.next ? '+' : ''}
        </h2>
        <div data-testid="join-queue-actions" className="flex flex-wrap gap-2">
          <Button testId="join-queue-approve" size="sm" disabled={readOnly || decide.isPending} onClick={() => run('approve', picked.length ? picked : rows.map((m) => m.id))}>
            {picked.length ? t('joinQueue.approveSelected', { count: picked.length }) : t('joinQueue.approveAll')}
          </Button>
          <Button testId="join-queue-reject" variant="secondary" size="sm" disabled={readOnly || decide.isPending || picked.length === 0} onClick={() => run('reject', picked)}>
            {t('joinQueue.rejectSelected', { count: picked.length })}
          </Button>
        </div>
      </div>
      <ul data-testid="join-queue-list" className="flex flex-col divide-y divide-border">
        <li data-testid="join-queue-all" className="flex items-center gap-3 pb-2">
          <input
            type="checkbox"
            data-testid="join-queue-select-all"
            aria-label={t('joinQueue.selectAll')}
            checked={all}
            onChange={(e) => setSelected(new Set(e.target.checked ? rows.map((m) => m.id) : []))}
            className="size-4 accent-accent"
          />
          <span data-testid="join-queue-all-label" className="text-sm text-fg-muted">
            {t('joinQueue.selectAll')}
          </span>
        </li>
        {rows.map((m) => (
          <li key={m.id} data-testid={`join-queue-row-${m.id}`} className="flex flex-wrap items-center gap-3 py-2">
            <input
              type="checkbox"
              data-testid={`join-queue-select-${m.id}`}
              aria-label={t('students.select', { name: m.display_name })}
              checked={selected.has(m.id)}
              onChange={(e) => toggle(m.id, e.target.checked)}
              className="size-4 accent-accent"
            />
            <div data-testid={`join-queue-person-${m.id}`} className="flex min-w-0 flex-1 flex-col">
              <span data-testid={`join-queue-name-${m.id}`} className="truncate font-medium">
                {m.display_name}
              </span>
              <span data-testid={`join-queue-email-${m.id}`} dir="ltr" className="truncate text-start text-xs text-fg-muted">
                {m.email}
              </span>
            </div>
            <span data-testid={`join-queue-date-${m.id}`} className="text-xs text-fg-muted">
              {fmt.relative(m.joined_at)}
            </span>
            <div data-testid={`join-queue-row-actions-${m.id}`} className="flex gap-1 pointer-coarse:gap-3">
              <Button testId={`join-queue-approve-${m.id}`} size="sm" variant="secondary" disabled={readOnly || decide.isPending} onClick={() => run('approve', [m.id])}>
                {t('joinQueue.approve')}
              </Button>
              <Button testId={`join-queue-reject-${m.id}`} size="sm" variant="ghost" disabled={readOnly || decide.isPending} onClick={() => run('reject', [m.id])}>
                {t('joinQueue.reject')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}
