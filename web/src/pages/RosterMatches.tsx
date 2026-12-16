import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  confirmMatch,
  decideReview,
  matchesQuery,
  mergePrepared,
  prepareAccounts,
  reviewsQuery,
  type IdentityReview,
  type Match,
  type MatchLoginEmail,
  type MatchMember,
  type PreparedMember,
  type UnclaimedEntry,
} from '../workspace/roster-api'

// The Students tab's "Correspondances" view (M1-T09): the students' requests
// to change a confirmed ID, the suggested roster matches to confirm, and the
// students with no match. Spec: docs/specs/roster.md.

const ERRORS = {
  entry_claimed: 'matches.error.entryClaimed',
  member_claimed: 'matches.error.memberClaimed',
  no_match: 'matches.error.noMatch',
  review_changed: 'matches.error.reviewChanged',
  not_prepared: 'matches.error.notPrepared',
  merge_conflict: 'matches.error.mergeConflict',
  account_not_active: 'matches.error.notActive',
} as const

function errorKey(err: unknown) {
  return (isApiError(err) && ERRORS[err.code as keyof typeof ERRORS]) || errorMessageKey(err)
}

function Section({ testId, title, count, children }: { testId: string; title: string; count: number; children: ReactNode }) {
  return (
    <section data-testid={testId} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-5">
      <h3 data-testid={`${testId}-title`} className="flex items-center gap-2 font-semibold">
        {title}
        <Badge testId={`${testId}-count`}>{String(count)}</Badge>
      </h3>
      {children}
    </section>
  )
}

const idText = (id: string | null) => id ?? '—'

// A note on the entry's email after a confirmation (the other outcomes say nothing).
const LOGIN_EMAIL = {
  added: { kind: 'info', key: 'matches.loginEmail.added' },
  taken: { kind: 'error', key: 'matches.loginEmail.taken' },
  limit: { kind: 'error', key: 'matches.loginEmail.limit' },
} as const

export function RosterMatches({ classId }: { classId: string }) {
  const { t } = useI18n()
  const matches = useQuery(matchesQuery(classId))
  const reviews = useQuery(reviewsQuery(classId))
  if (matches.isPending || reviews.isPending) return <SkeletonText testId="matches-loading" lines={4} />
  if (matches.isError || reviews.isError) {
    return <FormError testId="matches-error" message={t(errorMessageKey(matches.error ?? reviews.error))} />
  }
  const { matches: suggested, unmatched, truncated } = matches.data
  const entries = matches.data.unclaimed_entries ?? []
  const prepared = matches.data.prepared ?? []
  if (suggested.length === 0 && unmatched.length === 0 && reviews.data.length === 0 && entries.length === 0 && prepared.length === 0) {
    return (
      <div data-testid="matches-empty-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="matches-empty" icon="check" title={t('matches.emptyTitle')} description={t('matches.emptyHint')} />
      </div>
    )
  }
  return (
    <div data-testid="matches" className="flex flex-col gap-4">
      {truncated && (
        <p data-testid="matches-truncated" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {t('matches.truncated')}
        </p>
      )}
      {reviews.data.length > 0 && (
        <Section testId="matches-reviews" title={t('matches.reviews')} count={reviews.data.length}>
          <ul data-testid="matches-reviews-list" className="divide-y divide-border">
            {reviews.data.map((r) => (
              <ReviewRow key={r.id} classId={classId} review={r} />
            ))}
          </ul>
        </Section>
      )}
      <Section testId="matches-suggested" title={t('matches.suggested')} count={suggested.length}>
        {suggested.length === 0 ? (
          <p data-testid="matches-suggested-none" className="text-sm text-fg-muted">
            {t('matches.noSuggestion')}
          </p>
        ) : (
          <>
            {suggested.some((m) => m.entry.email) && (
              <p data-testid="matches-login-email-hint" className="text-sm text-fg-muted">
                {t('matches.loginEmailHint')}
              </p>
            )}
            <ul data-testid="matches-suggested-list" className="divide-y divide-border">
              {suggested.map((m) => (
                <MatchRow key={`${m.member.id}-${m.entry.id}`} classId={classId} match={m} />
              ))}
            </ul>
          </>
        )}
      </Section>
      {unmatched.length > 0 && (
        <Section testId="matches-unmatched" title={t('matches.unmatched')} count={unmatched.length}>
          <p data-testid="matches-unmatched-hint" className="text-sm text-fg-muted">
            {t('matches.unmatchedHint')}
          </p>
          <ul data-testid="matches-unmatched-list" className="flex flex-col gap-1">
            {unmatched.map((m) => (
              <li key={m.id} data-testid={`matches-unmatched-${m.id}`} className="flex flex-wrap items-center gap-x-2 text-sm">
                <span data-testid={`matches-unmatched-${m.id}-name`} className="font-medium">
                  {m.display_name}
                </span>
                <AltName name={m.alt_name} testId={`matches-unmatched-${m.id}-alt-name`} />
                <span data-testid={`matches-unmatched-${m.id}-id`} dir="ltr" className="text-fg-muted">
                  {m.institutional_id ?? t('matches.noId')}
                </span>
                {prepared.length > 0 && <MergePrepared classId={classId} member={m} prepared={prepared} />}
              </li>
            ))}
          </ul>
        </Section>
      )}
      {entries.length > 0 && <UnclaimedSection classId={classId} entries={entries} />}
      {prepared.length > 0 && (
        <Section testId="matches-prepared" title={t('matches.prepared.title')} count={prepared.length}>
          <p data-testid="matches-prepared-hint" className="text-sm text-fg-muted">
            {t('matches.prepared.hint')}
          </p>
          <ul data-testid="matches-prepared-list" className="flex flex-col gap-1">
            {prepared.map((p) => (
              <li key={p.id} data-testid={`matches-prepared-${p.id}`} className="flex flex-wrap items-baseline gap-x-2 text-sm">
                <span data-testid={`matches-prepared-${p.id}-name`} className="font-medium">
                  {p.display_name}
                </span>
                <AltName name={p.alt_name} testId={`matches-prepared-${p.id}-alt-name`} />
                <span data-testid={`matches-prepared-${p.id}-email`} dir="ltr" className="text-fg-muted">
                  {p.email}
                </span>
                <Badge testId={`matches-prepared-${p.id}-badge`} tone="neutral">
                  {t('matches.prepared.badge')}
                </Badge>
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  )
}

// The list's entries no student claims: the professor creates their
// accounts (name and email required), enrolled in the class (PA-T01s).
function UnclaimedSection({ classId, entries }: { classId: string; entries: UnclaimedEntry[] }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [open, setOpen] = useState(false)
  const ready = entries.filter((e) => e.email)
  const chosen = ready.filter((e) => picked.has(e.id))
  const all = ready.length > 0 && chosen.length === ready.length
  const toggle = (id: string) =>
    setPicked((p) => {
      const n = new Set(p)
      if (n.has(id)) n.delete(id)
      else n.add(id)
      return n
    })
  const create = useMutation({
    mutationFn: () => prepareAccounts(qc, classId, chosen.map((e) => e.id)),
    onSuccess: (r) => {
      setOpen(false)
      setPicked(new Set())
      const done = r.created + r.enrolled
      if (done > 0) toast.push({ kind: 'success', message: t('matches.unclaimed.created', { n: String(done) }) })
      if (r.skipped.length > 0) toast.push({ kind: 'error', message: t('matches.unclaimed.skipped', { n: String(r.skipped.length) }) })
    },
    onError: (err) => {
      setOpen(false)
      toast.push({ kind: 'error', message: t(errorKey(err)) })
    },
  })
  return (
    <Section testId="matches-unclaimed" title={t('matches.unclaimed.title')} count={entries.length}>
      <p data-testid="matches-unclaimed-hint" className="text-sm text-fg-muted">
        {t('matches.unclaimed.hint')}
      </p>
      {ready.length > 0 && (
        <Checkbox
          testId="matches-unclaimed-all"
          label={t('matches.unclaimed.all')}
          checked={all}
          onChange={() => setPicked(all ? new Set() : new Set(ready.map((e) => e.id)))}
        />
      )}
      <ul data-testid="matches-unclaimed-list" className="flex flex-col gap-2">
        {entries.map((e) => (
          <li key={e.id} data-testid={`matches-unclaimed-${e.id}`}>
            <Checkbox
              testId={`matches-unclaimed-${e.id}-pick`}
              label={e.name}
              hint={e.email ? [e.institutional_id, e.email].filter(Boolean).join(' · ') : t('matches.unclaimed.noEmail')}
              disabled={!e.email}
              checked={picked.has(e.id)}
              onChange={() => toggle(e.id)}
            />
          </li>
        ))}
      </ul>
      <div data-testid="matches-unclaimed-actions" className="flex justify-end">
        <Button testId="matches-unclaimed-create" size="sm" disabled={chosen.length === 0} onClick={() => setOpen(true)}>
          {t('matches.unclaimed.create', { n: String(chosen.length) })}
        </Button>
      </div>
      <Dialog
        testId="matches-unclaimed-dialog"
        open={open}
        onClose={() => setOpen(false)}
        busy={create.isPending}
        title={t('matches.unclaimed.dialogTitle', { n: String(chosen.length) })}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="matches-unclaimed-dialog-cancel" variant="ghost" disabled={create.isPending} onClick={() => setOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button testId="matches-unclaimed-dialog-confirm" loading={create.isPending} onClick={() => create.mutate()}>
              {t('matches.unclaimed.confirm')}
            </Button>
          </>
        }
      >
        <p data-testid="matches-unclaimed-dialog-text" className="text-sm">
          {t('matches.unclaimed.dialogText')}
        </p>
      </Dialog>
    </Section>
  )
}

// Merges a prepared account into this student's own account: the student
// signed up with another address, or the list's row went to the wrong one.
function MergePrepared({ classId, member, prepared }: { classId: string; member: MatchMember; prepared: PreparedMember[] }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [pick, setPick] = useState('')
  const key = `matches-unmatched-${member.id}-merge`
  const merge = useMutation({
    mutationFn: () => mergePrepared(qc, classId, pick, member.id),
    onSuccess: () => {
      setOpen(false)
      toast.push({ kind: 'success', message: t('matches.merge.done', { name: member.display_name }) })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorKey(err)) }),
  })
  return (
    <>
      <Button testId={key} variant="ghost" size="sm" onClick={() => setOpen(true)}>
        {t('matches.merge.open')}
      </Button>
      <Dialog
        testId={`${key}-dialog`}
        open={open}
        onClose={() => setOpen(false)}
        busy={merge.isPending}
        title={t('matches.merge.title', { name: member.display_name })}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId={`${key}-cancel`} variant="ghost" disabled={merge.isPending} onClick={() => setOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button testId={`${key}-confirm`} disabled={!pick} loading={merge.isPending} onClick={() => merge.mutate()}>
              {t('matches.merge.confirm')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3" data-testid={`${key}-body`}>
          <Select
            testId={`${key}-select`}
            label={t('matches.merge.label')}
            placeholder={t('matches.merge.placeholder')}
            value={pick}
            onChange={(e) => setPick(e.target.value)}
            options={prepared.map((p) => ({ value: p.id, label: `${p.display_name} · ${p.email}` }))}
          />
          <p data-testid={`${key}-text`} className="text-sm text-fg-muted">
            {t('matches.merge.text')}
          </p>
        </div>
      </Dialog>
    </>
  )
}

function MatchRow({ classId, match: m }: { classId: string; match: Match }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const key = `matches-row-${m.member.id}-${m.entry.id}`
  const confirm = useMutation({
    mutationFn: () => confirmMatch(qc, classId, m.member.id, m.entry.id),
    onSuccess: (loginEmail: MatchLoginEmail) => {
      toast.push({ kind: 'success', message: t('matches.confirmed', { name: m.member.display_name }) })
      const note = loginEmail && m.entry.email ? LOGIN_EMAIL[loginEmail as keyof typeof LOGIN_EMAIL] : undefined
      if (note) toast.push({ kind: note.kind, message: t(note.key, { email: m.entry.email ?? '' }) })
    },
    onError: (err) => {
      toast.push({ kind: 'error', message: t(errorKey(err)) })
      void qc.invalidateQueries({ queryKey: matchesQuery(classId).queryKey })
    },
  })
  return (
    <li data-testid={key} className="flex flex-wrap items-center gap-3 py-3">
      <div data-testid={`${key}-member`} className="min-w-0 flex-1">
        <p data-testid={`${key}-member-name`} className="font-medium">
          {m.member.display_name}
        </p>
        <AltName name={m.member.alt_name} testId={`${key}-member-alt-name`} className="block" />
        <p data-testid={`${key}-member-key`} dir="ltr" className="truncate text-sm text-fg-muted">
          {m.by === 'id' ? idText(m.member.institutional_id) : m.member.institutional_email}
        </p>
      </div>
      <Icon testId={`${key}-arrow`} name="arrowBack" className="size-4 shrink-0 rotate-180 text-fg-muted rtl:rotate-0" />
      <div data-testid={`${key}-entry`} className="min-w-0 flex-1">
        <p data-testid={`${key}-entry-name`} className="font-medium">
          {m.entry.name}
        </p>
        <AltName name={m.entry.alt_name} testId={`${key}-entry-alt-name`} className="block" />
        <p data-testid={`${key}-entry-key`} dir="ltr" className="truncate text-sm text-fg-muted">
          {[m.entry.institutional_id, m.entry.email].filter(Boolean).join(' · ')}
        </p>
        {m.entry.groups.length > 0 && (
          <p data-testid={`${key}-entry-groups`} className="text-xs text-fg-muted">
            {m.entry.groups.map((g) => g.name).join(', ')}
          </p>
        )}
      </div>
      <Badge testId={`${key}-by`} tone="neutral">
        {t(m.by === 'id' ? 'matches.byId' : 'matches.byEmail')}
      </Badge>
      <Button testId={`${key}-confirm`} size="sm" loading={confirm.isPending} onClick={() => confirm.mutate()}>
        {t('matches.confirm')}
      </Button>
    </li>
  )
}

function ReviewRow({ classId, review: r }: { classId: string; review: IdentityReview }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const key = `matches-review-${r.id}`
  const decide = useMutation({
    mutationFn: (decision: 'approve' | 'reject') => decideReview(qc, classId, r, decision),
    onSuccess: (_v, decision) => toast.push({ kind: 'success', message: t(decision === 'approve' ? 'matches.reviewApproved' : 'matches.reviewRejected') }),
    // Changed or decided elsewhere meanwhile: show the request as it is now.
    onError: (err) => {
      toast.push({ kind: 'error', message: t(errorKey(err)) })
      void qc.invalidateQueries({ queryKey: reviewsQuery(classId).queryKey })
    },
  })
  return (
    <li data-testid={key} className="flex flex-wrap items-center gap-3 py-3">
      <div data-testid={`${key}-who`} className="min-w-0 flex-1">
        <p data-testid={`${key}-name`} className="font-medium">
          {r.display_name}
        </p>
        <AltName name={r.alt_name} testId={`${key}-alt-name`} className="block" />
        <p data-testid={`${key}-change`} className="text-sm text-fg-muted">
          {r.new_institutional_id
            ? t('matches.reviewChange', { from: r.old_institutional_id, to: r.new_institutional_id })
            : t('matches.reviewRemoval', { from: r.old_institutional_id })}
        </p>
      </div>
      <div data-testid={`${key}-actions`} className="flex gap-2">
        <Button testId={`${key}-reject`} variant="ghost" size="sm" disabled={decide.isPending} onClick={() => decide.mutate('reject')}>
          {t('matches.reject')}
        </Button>
        <Button testId={`${key}-approve`} size="sm" loading={decide.isPending && decide.variables === 'approve'} onClick={() => decide.mutate('approve')}>
          {t('matches.approve')}
        </Button>
      </div>
    </li>
  )
}
