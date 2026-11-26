// The class's "TP" tab (M4-T01a): its labs newest first with their kind and
// state; a new one is created by its title and kind (a live lab names one of
// the class's planned or open sessions) and opens in its editor. Labs of
// another class are imported as drafts (M4-T08, ImportLabsDialog).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { meQuery } from '../auth/session'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { currentSessionsQuery } from '../workspace/attendance-api'
import { ImportLabsDialog } from './ImportLabsDialog'
import { createLab, LAB_ERRORS, LAB_STATE_TONE, LAB_TITLE_MAX, labsQuery, sessionLabel, type LabKind } from '../workspace/labs-api'

export function LabsTab({ classId, readOnly }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const qc = useQueryClient()
  const navigate = useNavigate()
  const list = useQuery(labsQuery(classId))
  const [title, setTitle] = useState('')
  const [kind, setKind] = useState<LabKind>('normal')
  const [session, setSession] = useState('')
  const [importing, setImporting] = useState(false)
  // A read-only impersonation cannot write: no import.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  // A live lab: one of the class's planned or open sessions.
  const sessions = useQuery({ ...currentSessionsQuery(classId), enabled: !readOnly && kind === 'live' })
  const choices = (sessions.data ?? []).filter((s) => s.status === 'planned' || s.status === 'open')
  const create = useMutation({
    mutationFn: () => createLab(qc, classId, { title, kind, session_id: kind === 'live' ? session : null }),
    onSuccess: (l) => void navigate({ to: '/workspace/$orgId/classes/$classId/labs/$labId', params: { orgId, classId, labId: l.id } }),
  })
  const ready = title.trim() !== '' && (kind === 'normal' || session !== '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !create.isPending) create.mutate()
  }
  return (
    <section data-testid="labs" aria-label={t('class.tab.labs')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      {!readOnly && (
        <form data-testid="labs-new" noValidate onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div data-testid="labs-new-field" className="min-w-0 flex-1 basis-64">
            <Input testId="labs-new-title" label={t('labs.newTitle')} placeholder={t('labs.newPlaceholder')} dir="auto" value={title} maxLength={LAB_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <Select
            testId="labs-new-kind"
            label={t('labs.kind')}
            value={kind}
            options={[
              { value: 'normal', label: t('labs.kind.normal') },
              { value: 'live', label: t('labs.kind.live') },
            ]}
            onChange={(e) => setKind(e.target.value as LabKind)}
          />
          {kind === 'live' && (
            <Select
              testId="labs-new-session"
              label={t('labs.session')}
              value={session}
              options={[{ value: '', label: choices.length ? t('labs.sessionPick') : t('labs.sessionNone') }, ...choices.map((s) => ({ value: s.id, label: sessionLabel(s, fmt, t('attendance.wholeClass')) }))]}
              onChange={(e) => setSession(e.target.value)}
            />
          )}
          <Button testId="labs-new-submit" type="submit" disabled={!ready} loading={create.isPending}>
            <Icon testId="labs-new-icon" name="plus" className="size-4" />
            {t('labs.new')}
          </Button>
          {kind === 'live' && (
            <p data-testid="labs-new-live-hint" className="basis-full text-xs text-fg-muted">
              {t('labs.liveHint')}
            </p>
          )}
          {create.isError && (
            <div data-testid="labs-new-failed" className="basis-full">
              <FormError testId="labs-new-error" message={t(errorMessageKey(create.error, LAB_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {!readOnly && !impersonating && (
        <>
          <div data-testid="labs-import-row" className="flex justify-end">
            <Button testId="labs-import-open" variant="secondary" size="sm" onClick={() => setImporting(true)}>
              {t('labs.import.open')}
            </Button>
          </div>
          <ImportLabsDialog classId={classId} open={importing} onClose={() => setImporting(false)} />
        </>
      )}
      {list.isPending ? (
        <SkeletonText testId="labs-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="labs-error" message={t(errorMessageKey(list.error, LAB_ERRORS))} />
      ) : list.data.length === 0 ? (
        <EmptyState testId="labs-empty" icon="inbox" title={t('labs.empty')} description={t('labs.emptyHint')} />
      ) : (
        <ul data-testid="labs-list" className="flex flex-col divide-y divide-border">
          {list.data.map((l) => {
            const id = `labs-l-${l.id}`
            const when = l.kind === 'live' ? (l.session_at ? fmt.dateTime(l.session_at, 'short') : '') : l.closes_at ? t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') }) : ''
            return (
              <li key={l.id} data-testid={id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
                <Link
                  data-testid={`${id}-open`}
                  to="/workspace/$orgId/classes/$classId/labs/$labId"
                  params={{ orgId, classId, labId: l.id }}
                  dir="auto"
                  className="min-w-0 flex-1 basis-48 truncate text-sm font-medium hover:text-accent"
                >
                  {l.title}
                </Link>
                <Badge testId={`${id}-kind`} tone={l.kind === 'live' ? 'brand' : 'neutral'}>
                  {t(`labs.kind.${l.kind}`)}
                </Badge>
                <Badge testId={`${id}-state`} tone={LAB_STATE_TONE[l.state]}>
                  {t(`labs.state.${l.state}`)}
                </Badge>
                <span data-testid={`${id}-meta`} className="text-xs tabular-nums text-fg-muted">
                  {t('labs.exercisesCount', { count: l.exercises })}
                  {when ? ` · ${when}` : ''}
                  {l.session_status === 'cancelled' ? ` · ${t('labs.sessionCancelled')}` : ''}
                </span>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
