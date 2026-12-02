// The admin's "merge duplicate student accounts" screen of one org (M10-T07b;
// spec docs/specs/student-merge.md). Look up the account to keep and the one
// to absorb, read the preview (what moves, what is dropped, what blocks), then
// confirm with the admin's password. The merge cannot be undone.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, FormError } from '../admin/period-ui'
import {
  COUNT_KINDS,
  MIN_QUERY,
  isMergeConflict,
  mergeErrorKey,
  mergePreviewQuery,
  mergeStudents,
  studentSearchQuery,
  type MergeAccount,
  type MergeResult,
  type StudentHit,
  type StudentStatus,
} from '../admin/student-merge-api'
import { GoogleReauthButton } from '../auth/GoogleSignIn'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId/student-merge')

type Side = 'keep' | 'absorb'

const STATUS_TONE = { active: 'success', disabled: 'warning', pending_deletion: 'danger' } as const
const CLASS_STATUS: Record<string, MessageKey> = {
  active: 'details.status.active',
  pending: 'details.status.pending',
  rejected: 'details.status.rejected',
  removed: 'details.status.removed',
}

/** First-strong isolation: an address or an ID keeps its order inside Arabic text. */
const Isolated = ({ testId, children }: { testId: string; children: string }) => <bdi data-testid={testId}>{children}</bdi>

export function StudentMergePage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const org = useQuery(orgQuery(orgId))
  const [keep, setKeep] = useState<StudentHit | null>(null)
  const [absorb, setAbsorb] = useState<StudentHit | null>(null)
  const [result, setResult] = useState<{ result: MergeResult; keep: StudentHit; absorb: StudentHit } | null>(null)

  const reset = () => {
    setKeep(null)
    setAbsorb(null)
    setResult(null)
  }
  const swap = () => {
    setKeep(absorb)
    setAbsorb(keep)
  }

  return (
    <AdminShell active="orgs">
      <BackLink testId="merge-back" to="/admin/orgs/$orgId" params={{ orgId }}>
        {org.data?.name ?? t('org.back')}
      </BackLink>
      <PageHeader testId="merge-header" title={t('merge.title')} description={t('merge.description')} />
      {result ? (
        <MergeDone result={result.result} keep={result.keep} absorb={result.absorb} onAgain={reset} />
      ) : (
        <div data-testid="merge-body" className="flex flex-col gap-5">
          <div data-testid="merge-pickers" className="grid gap-5 lg:grid-cols-2">
            <Picker orgId={orgId} side="keep" chosen={keep} other={absorb} onChoose={setKeep} />
            <Picker orgId={orgId} side="absorb" chosen={absorb} other={keep} onChoose={setAbsorb} />
          </div>
          {keep && absorb && (
            <>
              <div data-testid="merge-swap-row" className="flex justify-center">
                <Button testId="merge-swap" variant="ghost" size="sm" onClick={swap}>
                  {t('merge.swap')}
                </Button>
              </div>
              <TimeZoneProvider timeZone={org.data?.timezone}>
                <Preview
                  key={`${keep.id}/${absorb.id}`}
                  orgId={orgId}
                  keep={keep}
                  absorb={absorb}
                  onDone={(r) => setResult({ result: r, keep, absorb })}
                />
              </TimeZoneProvider>
            </>
          )}
        </div>
      )}
    </AdminShell>
  )
}

function StatusBadge({ testId, status }: { testId: string; status: StudentStatus }) {
  const { t } = useI18n()
  return (
    <Badge testId={testId} tone={STATUS_TONE[status]}>
      {t(`merge.status.${status}`)}
    </Badge>
  )
}

interface PickerProps {
  orgId: string
  side: Side
  chosen: StudentHit | null
  /** The account chosen on the other side: it cannot be picked here. */
  other: StudentHit | null
  onChoose: (s: StudentHit | null) => void
}

/** Look-up of one account by name, email or institutional ID (submitted, not live: 2 to 100 characters). */
function Picker({ orgId, side, chosen, other, onChoose }: PickerProps) {
  const { t } = useI18n()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const hits = useQuery(studentSearchQuery(orgId, q))
  const id = `merge-${side}`
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next = text.trim()
    if (next.length >= MIN_QUERY) setQ(next)
  }

  return (
    <section data-testid={id} className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid={`${id}-title`} className="text-base font-semibold">
        {t(side === 'keep' ? 'merge.keep.title' : 'merge.absorb.title')}
      </h2>
      <p data-testid={`${id}-hint`} className="mb-4 text-sm text-fg-muted">
        {t(side === 'keep' ? 'merge.keep.hint' : 'merge.absorb.hint')}
      </p>
      {chosen ? (
        <div data-testid={`${id}-chosen`} className="flex items-start justify-between gap-3 rounded-xl border border-border-strong bg-canvas p-3">
          <Hit hit={chosen} testId={`${id}-chosen-hit`} />
          <Button testId={`${id}-change`} variant="ghost" size="sm" onClick={() => onChoose(null)}>
            {t('merge.change')}
          </Button>
        </div>
      ) : (
        <>
          <form data-testid={`${id}-form`} className="flex items-end gap-2" onSubmit={submit}>
            <div data-testid={`${id}-query-wrap`} className="min-w-0 flex-1">
              <Input
                testId={`${id}-query`}
                label={t('merge.search.label')}
                hint={t('merge.search.hint')}
                value={text}
                minLength={MIN_QUERY}
                maxLength={100}
                onChange={(e) => setText(e.target.value)}
              />
            </div>
            <Button testId={`${id}-search`} type="submit" variant="secondary" loading={hits.isFetching} disabled={text.trim().length < MIN_QUERY}>
              {t('merge.search.submit')}
            </Button>
          </form>
          <div data-testid={`${id}-results`} className="mt-3" aria-live="polite">
            {q.length < MIN_QUERY ? null : hits.isPending ? (
              <SkeletonText testId={`${id}-loading`} lines={2} />
            ) : hits.isError ? (
              <FormError testId={`${id}-error`} message={t(mergeErrorKey(hits.error))} />
            ) : hits.data.length === 0 ? (
              <p data-testid={`${id}-empty`} className="text-sm text-fg-muted">
                {t('merge.search.empty')}
              </p>
            ) : (
              <ul data-testid={`${id}-list`} className="divide-y divide-border rounded-xl border border-border">
                {hits.data.map((h) => (
                  <li key={h.id} data-testid={`${id}-item-${h.id}`} className="flex items-start justify-between gap-3 p-3">
                    <Hit hit={h} testId={`${id}-hit-${h.id}`} />
                    <Button
                      testId={`${id}-pick-${h.id}`}
                      variant="secondary"
                      size="sm"
                      disabled={other?.id === h.id || (side === 'keep' && h.status !== 'active') || h.status === 'pending_deletion'}
                      title={
                        other?.id === h.id
                          ? t('merge.pick.other')
                          : h.status === 'pending_deletion'
                            ? t('merge.error.pendingDeletion')
                            : side === 'keep' && h.status !== 'active'
                              ? t('merge.error.notActive')
                              : undefined
                      }
                      onClick={() => onChoose(h)}
                    >
                      {t('merge.pick')}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </section>
  )
}

function Hit({ hit, testId }: { hit: StudentHit; testId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <div data-testid={testId} className="flex min-w-0 flex-col gap-0.5 text-sm">
      <div data-testid={`${testId}-head`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${testId}-name`} className="font-medium">
          {hit.display_name}
        </span>
        <AltName name={hit.alt_name} testId={`${testId}-alt-name`} />
        <StatusBadge testId={`${testId}-status`} status={hit.status} />
      </div>
      <Isolated testId={`${testId}-email`}>{hit.email}</Isolated>
      {hit.institutional_id && (
        <span data-testid={`${testId}-apogee`} className="text-fg-muted">
          {t('merge.account.institutionalId')} : <Isolated testId={`${testId}-apogee-value`}>{hit.institutional_id}</Isolated>
        </span>
      )}
      <span data-testid={`${testId}-meta`} className="text-xs text-fg-muted">
        {t('merge.hit.classes', { count: hit.classes })} ·{' '}
        {hit.last_seen_at ? t('merge.account.lastSeen', { date: fmt.date(hit.last_seen_at, 'medium') }) : t('merge.account.neverSeen')}
      </span>
    </div>
  )
}

function AccountCard({ side, account }: { side: Side; account: MergeAccount }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `merge-account-${side}`
  return (
    <div data-testid={id} className="flex min-w-0 flex-col gap-1 rounded-xl border border-border bg-canvas p-4 text-sm">
      <Badge testId={`${id}-role`} tone={side === 'keep' ? 'success' : 'warning'}>
        {t(side === 'keep' ? 'merge.preview.keepRole' : 'merge.preview.absorbRole')}
      </Badge>
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${id}-name`} className="font-medium">
          {account.display_name}
        </span>
        <AltName name={account.alt_name} testId={`${id}-alt-name`} />
        <StatusBadge testId={`${id}-status`} status={account.status} />
      </div>
      <Isolated testId={`${id}-email`}>{account.email}</Isolated>
      <dl data-testid={`${id}-details`} className="mt-1 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-fg-muted">
        <dt data-testid={`${id}-apogee-label`}>{t('merge.account.institutionalId')}</dt>
        <dd data-testid={`${id}-apogee`}>{account.institutional_id ? <Isolated testId={`${id}-apogee-value`}>{account.institutional_id}</Isolated> : '—'}</dd>
        <dt data-testid={`${id}-institutional-email-label`}>{t('merge.account.institutionalEmail')}</dt>
        <dd data-testid={`${id}-institutional-email`}>
          {account.institutional_email ? <Isolated testId={`${id}-institutional-email-value`}>{account.institutional_email}</Isolated> : '—'}
        </dd>
        <dt data-testid={`${id}-created-label`}>{t('merge.account.created')}</dt>
        <dd data-testid={`${id}-created`}>{fmt.date(account.created_at, 'medium')}</dd>
        <dt data-testid={`${id}-seen-label`}>{t('merge.account.lastSeenLabel')}</dt>
        <dd data-testid={`${id}-seen`}>{account.last_seen_at ? fmt.date(account.last_seen_at, 'medium') : t('merge.account.neverSeen')}</dd>
      </dl>
    </div>
  )
}

interface PreviewProps {
  orgId: string
  keep: StudentHit
  absorb: StudentHit
  onDone: (r: MergeResult) => void
}

function Preview({ orgId, keep, absorb, onDone }: PreviewProps) {
  const { t } = useI18n()
  const preview = useQuery(mergePreviewQuery(orgId, keep.id, absorb.id))
  const [confirming, setConfirming] = useState(false)

  if (preview.isPending) return <SkeletonText testId="merge-preview-loading" lines={5} />
  if (preview.isError) return <FormError testId="merge-preview-error" message={t(mergeErrorKey(preview.error))} />
  const p = preview.data
  const blocked = p.conflicts.length > 0
  const moved = COUNT_KINDS.filter((k) => p.counts[k] > 0)

  return (
    <section data-testid="merge-preview" className="flex flex-col gap-5 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="merge-preview-title" className="text-base font-semibold">
        {t('merge.preview.title')}
      </h2>
      <div data-testid="merge-accounts" className="grid gap-4 lg:grid-cols-2">
        <AccountCard side="keep" account={p.keep} />
        <AccountCard side="absorb" account={p.absorb} />
      </div>

      {blocked && (
        <div data-testid="merge-conflicts" role="alert" className="rounded-xl bg-danger-subtle p-4 text-sm text-danger-fg">
          <p data-testid="merge-conflicts-title" className="font-medium">
            {t('merge.conflicts.title')}
          </p>
          <p data-testid="merge-conflicts-body" className="mt-1">
            {t('merge.conflicts.body')}
          </p>
          <ul data-testid="merge-conflicts-list" className="mt-2 list-disc ps-5">
            {p.conflicts.map((c) => (
              <li key={c.class_id} data-testid={`merge-conflict-${c.class_id}`}>
                <Isolated testId={`merge-conflict-${c.class_id}-title`}>{c.title}</Isolated> — {t('merge.conflicts.statuses', { keep: t(CLASS_STATUS[c.keep_status] ?? 'details.status.pending'), absorb: t(CLASS_STATUS[c.absorb_status] ?? 'details.status.pending') })}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div data-testid="merge-moves">
        <h3 data-testid="merge-moves-title" className="mb-2 text-sm font-semibold text-fg-muted">
          {t('merge.moves.title')}
        </h3>
        {moved.length === 0 ? (
          <p data-testid="merge-moves-empty" className="text-sm text-fg-muted">
            {t('merge.moves.empty')}
          </p>
        ) : (
          <ul data-testid="merge-counts" className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2">
            {moved.map((k) => (
              <li key={k} data-testid={`merge-count-${k}`} className="flex justify-between gap-3 border-b border-border py-1">
                <span data-testid={`merge-count-${k}-label`}>{t(`merge.count.${k}`)}</span>
                <span data-testid={`merge-count-${k}-value`} className="tabular-nums font-medium">
                  {p.counts[k]}
                </span>
              </li>
            ))}
          </ul>
        )}
        {p.classes.length > 0 && (
          <ul data-testid="merge-classes" className="mt-3 flex flex-wrap gap-2">
            {p.classes.map((c) => (
              <li key={c.id} data-testid={`merge-class-item-${c.id}`}>
                <Badge testId={`merge-class-${c.id}`} tone="brand">
                  <Isolated testId={`merge-class-${c.id}-title`}>{c.title}</Isolated>
                </Badge>
              </li>
            ))}
          </ul>
        )}
      </div>

      {p.dropped_requests.length > 0 && (
        <div data-testid="merge-dropped" className="text-sm">
          <h3 data-testid="merge-dropped-title" className="mb-1 font-semibold text-fg-muted">
            {t('merge.dropped.title')}
          </h3>
          <p data-testid="merge-dropped-body" className="text-fg-muted">
            {t('merge.dropped.body')}
          </p>
          <ul data-testid="merge-dropped-list" className="mt-1 list-disc ps-5">
            {p.dropped_requests.map((d) => (
              <li key={d.class_id} data-testid={`merge-dropped-${d.class_id}`}>
                <Isolated testId={`merge-dropped-${d.class_id}-title`}>{d.title}</Isolated> — {t(d.side === 'keep' ? 'merge.dropped.keep' : 'merge.dropped.absorb')}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div data-testid="merge-goes" className="rounded-xl bg-surface-muted p-4 text-sm">
        <h3 data-testid="merge-goes-title" className="mb-1 font-semibold">
          {t('merge.goes.title')}
        </h3>
        <p data-testid="merge-goes-body" className="text-fg-muted">
          {t('merge.goes.body')}
        </p>
      </div>

      <div data-testid="merge-actions" className="flex justify-end">
        <Button testId="merge-start" variant="danger" disabled={blocked} title={blocked ? t('merge.conflicts.title') : undefined} onClick={() => setConfirming(true)}>
          <Icon testId="merge-start-icon" name="userPlus" className="size-4" />
          {t('merge.start')}
        </Button>
      </div>

      <ConfirmMerge
        orgId={orgId}
        keep={p.keep}
        absorb={p.absorb}
        open={confirming}
        onClose={() => setConfirming(false)}
        onStale={() => void preview.refetch()}
        onDone={onDone}
      />
    </section>
  )
}

interface ConfirmProps {
  orgId: string
  keep: MergeAccount
  absorb: MergeAccount
  open: boolean
  onClose: () => void
  /** The server's answer changed under the preview: read it again. */
  onStale: () => void
  onDone: (r: MergeResult) => void
}

function ConfirmMerge({ orgId, keep, absorb, open, onClose, onStale, onDone }: ConfirmProps) {
  const { t } = useI18n()
  const toast = useToast()
  const queryClient = useQueryClient()
  const [password, setPassword] = useState('')
  const useGoogle = useQuery(meQuery).data?.has_password === false
  const merge = useMutation({
    mutationFn: () => mergeStudents(orgId, useGoogle ? null : password, keep.id, absorb.id),
    onSuccess: (r) => {
      // The absorbed account is gone: no look-up may still list it.
      queryClient.removeQueries({ queryKey: ['admin', 'student-merge', orgId] })
      setPassword('')
      onClose()
      toast.push({ kind: 'success', message: t('merge.done.toast') })
      onDone(r)
    },
    onError: (err) => {
      setPassword('')
      // The accounts changed since the preview (a join, a deletion request): show the new state.
      if (isMergeConflict(err)) {
        onClose()
        onStale()
      }
    },
  })
  const close = () => {
    setPassword('')
    merge.reset()
    onClose()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if ((useGoogle || password) && !merge.isPending) merge.mutate()
  }

  return (
    <Modal
      testId="merge-confirm"
      open={open}
      onClose={close}
      title={t('merge.confirm.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="merge-confirm-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="merge-confirm-submit" type="submit" form="merge-confirm-form" variant="danger" loading={merge.isPending} disabled={!useGoogle && !password}>
            {t('merge.confirm.submit')}
          </Button>
        </>
      }
    >
      <form id="merge-confirm-form" data-testid="merge-confirm-form" className="flex flex-col gap-4" onSubmit={submit}>
        <p data-testid="merge-confirm-message" className="text-sm text-fg-muted">
          {t('merge.confirm.body', { absorb: `⁨${absorb.display_name}⁩`, keep: `⁨${keep.display_name}⁩` })}
        </p>
        <p data-testid="merge-confirm-irreversible" className="text-sm font-medium text-danger-fg">
          {t('merge.confirm.irreversible')}
        </p>
        {useGoogle ? (
          <GoogleReauthButton testId="merge-confirm-reauth" />
        ) : (
          <Input
            testId="merge-confirm-password"
            label={t('merge.confirm.password')}
            hint={t('merge.confirm.passwordHint')}
            type="password"
            autoComplete="current-password"
            dir="ltr"
            value={password}
            required
            onChange={(e) => setPassword(e.target.value)}
          />
        )}
        {merge.isError && !isMergeConflict(merge.error) && <FormError testId="merge-confirm-error" message={t(mergeErrorKey(merge.error))} />}
      </form>
    </Modal>
  )
}

function MergeDone({ result, keep, absorb, onAgain }: { result: MergeResult; keep: StudentHit; absorb: StudentHit; onAgain: () => void }) {
  const { t } = useI18n()
  const moved = COUNT_KINDS.filter((k) => result.counts[k] > 0)
  return (
    <section data-testid="merge-done" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="merge-done-title" className="text-base font-semibold">
        {t('merge.done.title')}
      </h2>
      <p data-testid="merge-done-body" className="text-sm text-fg-muted">
        {t('merge.done.body', { absorb: `⁨${absorb.display_name}⁩`, keep: `⁨${keep.display_name}⁩` })}
      </p>
      {moved.length > 0 && (
        <ul data-testid="merge-done-counts" className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2">
          {moved.map((k) => (
            <li key={k} data-testid={`merge-done-count-${k}`} className="flex justify-between gap-3 border-b border-border py-1">
              <span data-testid={`merge-done-count-${k}-label`}>{t(`merge.count.${k}`)}</span>
              <span data-testid={`merge-done-count-${k}-value`} className="tabular-nums font-medium">
                {result.counts[k]}
              </span>
            </li>
          ))}
        </ul>
      )}
      <div data-testid="merge-done-actions">
        <Button testId="merge-again" variant="secondary" onClick={onAgain}>
          {t('merge.again')}
        </Button>
      </div>
    </section>
  )
}
