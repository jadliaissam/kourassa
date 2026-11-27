import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { formatPercent } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { memberProgressQuery } from '../workspace/materials-api'
import { memberDetailsKey, memberDetailsQuery, memberGradesQuery, NOTE_MAX, saveNote, type MemberAttempt, type MemberDetails, type MemberGradeCell, type MemberGrades } from '../workspace/member-details-api'
import { engagementKeys } from '../engagement/engagement-event'
import { classKeys, classQuery } from '../workspace/classes-api'
import { riskQuery } from '../workspace/risk-api'
import { BADGES, classPointsQuery, engagementQuery, removeBadge, type BadgeKind, type EarnedBadge, type MemberPoints } from '../workspace/engagement-api'
import { Modal } from '../ui/Modal'
import { marksQuery } from '../workspace/participation-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { changesChannel, chatErrorText, chatNotice, classChatKey, classChatQuery, dmListKey, openDm, type ChatChannel, type ClassChat } from '../app/chat-api'
import { meQuery } from '../auth/session'
import { Icon } from '../ui/Icon'
import { ChatConversation } from './ChatConversation'
import { EngagementBreakdown } from './EngagementBreakdown'
import { FlagView, SnoozedView } from './RiskFlags'
import { useRiskWritable } from './risk-hooks'
import { ParticipationModal } from './ParticipationModal'
import { JustificationsPanel } from './Justifications'
import { MemberDeleteSection } from './MemberDeleteDialog'
import { StudentDataRequests } from './StudentDataRequests'
import { studentProfileQuery, type StudentProfile } from '../workspace/student-profile-api'
import { ActivityFeed, AlertBanner, AttendanceStrip, CourseProgress, DiscussionStats, ProfileHeader, ProfileKpis, ProfileLoadError, ReminderHint, RemindButton, SectionNav, SensitiveZone, StudentNav } from './StudentProfileParts'
import { sectionId, type ProfileSection } from './profile-sections'

// The professor's page for one student of a class (M1-T20): identity and
// profile, attendance with rates, participation (net, history, +/− without a
// session) and a private note. Spec: docs/specs/class-members.md. The
// released materials the student marked done (M2-T08,
// docs/specs/materials.md). Grades and quiz attempts, with the device log
// (M3-T17). "Écrire" opens the student's DM in a panel here (M8-T02b,
// docs/specs/chat.md).

const SECTIONS: readonly ProfileSection[] = ['summary', 'attendance', 'grades', 'progress', 'identity', 'note']
// Tailwind sees whole class names only: the phone order of a section in the single column.
const PHONE_ORDER = ['', 'max-md:order-1', 'max-md:order-2', 'max-md:order-3', 'max-md:order-4', 'max-md:order-5', 'max-md:order-6', 'max-md:order-7', 'max-md:order-8', 'max-md:order-9', 'max-md:order-10', 'max-md:order-11', 'max-md:order-12', 'max-md:order-13', 'max-md:order-14', 'max-md:order-15']

/** A section's place: its phone order, and the anchor the section nav scrolls to. */
function Slot({ name, order, anchor, children }: { name: string; order: number; anchor?: ProfileSection; children: ReactNode }) {
  return (
    <div data-testid={`student-details-slot-${name}`} id={anchor ? sectionId(anchor) : undefined} className={cn('min-w-0 scroll-mt-28 empty:hidden', PHONE_ORDER[order])}>
      {children}
    </div>
  )
}

const route = getRouteApi('/workspace/$orgId/classes/$classId/students/$memberId')

export function StudentDetailsPage() {
  const { t } = useI18n()
  const { orgId, classId, memberId } = route.useParams()
  const details = useQuery(memberDetailsQuery(classId, memberId))
  // The class's chat settings (M8-T02b "Écrire") are read with the details,
  // so the header's actions are drawn once and never shift; a refusal reads as off.
  const chat = useQuery(classChatQuery(classId))
  // The profile (UX4-T05s) extends the member page; a member who is not active has none (404) and the page shows the member read alone.
  const profile = useQuery(studentProfileQuery(classId, memberId))
  // After a 404 (the member left) the profile read before is stale: it is not shown.
  const profileGone = profile.isError && isApiError(profile.error) && profile.error.status === 404
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <div data-testid="student-details-page" className="flex flex-col gap-3 md:gap-4">
      <div data-testid="student-details-topbar" className="flex flex-wrap items-center justify-between gap-3 [&>a]:mb-0">
        <BackLink testId="student-details-back" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'students' }}>
          {t('details.back')}
        </BackLink>
        <StudentNav orgId={orgId} classId={classId} memberId={memberId} />
      </div>
      {details.isPending || chat.isPending ? (
        <SkeletonText testId="student-details-loading" lines={6} />
      ) : details.isError ? (
        isApiError(details.error) && details.error.status === 404 ? (
          <EmptyState testId="student-details-missing" icon="me" title={t('details.missing')} />
        ) : (
          <FormError testId="student-details-error" message={t(errorMessageKey(details.error))} />
        )
      ) : (
        <Details key={memberId} orgId={orgId} classId={classId} d={details.data} chat={chat.data} profile={profileGone ? undefined : profile.data} profilePending={profile.isPending} profileFailed={profile.isError && !profileGone} onRetry={() => void profile.refetch()} />
      )}
      </div>
    </ProfessorShell>
  )
}

function Details({
  orgId,
  classId,
  d,
  chat,
  profile,
  profilePending,
  profileFailed,
  onRetry,
}: {
  orgId: string
  classId: string
  d: MemberDetails
  chat: ClassChat | undefined
  profile: StudentProfile | undefined
  profilePending: boolean
  profileFailed: boolean
  onRetry: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const m = d.member
  const [marking, setMarking] = useState<{ id: string; name: string } | null>(null)
  const [dm, setDm] = useState<ChatChannel | null>(null)
  // The permanent delete (M10-T07c2): never in a read-only class (archived class or org) nor under impersonation; a failed chat read reads as off.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const canDelete = chat?.read_only === '' && !impersonating
  // Writes are off on an archived class and under impersonation; the mute also needs the class channel writable.
  const writable = useRiskWritable(classId)
  const cls = useQuery(classQuery(classId))
  const cause = impersonating ? 'impersonation' : (cls.data !== undefined && cls.data.archived_at !== null) || (chat !== undefined && chat.read_only !== '') ? 'readOnly' : null
  const canMute = writable && chat?.read_only === ''
  const active = m.status === 'active'
  const addNote = () => {
    const el = document.querySelector<HTMLTextAreaElement>('[data-testid="student-details-note-body"]')
    el?.scrollIntoView({ block: 'center' })
    el?.focus()
  }
  return (
    <div data-testid="student-details-stack" className="flex flex-col gap-3 md:gap-4">
      <ProfileHeader
        d={d}
        profile={profile}
        actions={
          <>
            {active && profilePending && <span data-testid="student-details-remind-placeholder" aria-hidden="true" className="inline-block h-8 w-36 animate-pulse rounded-lg bg-neutral-subtle motion-reduce:animate-none" />}
            {profile && active && <RemindButton testId="student-details-remind" classId={classId} memberId={m.member_id} name={m.name} profile={profile} writable={writable} />}
            {active && chat && <WriteButton classId={classId} memberId={m.member_id} chat={chat} onOpen={setDm} />}
            {active && (
              <Button testId="student-details-points-open" size="sm" variant="secondary" icon="star" disabled={!writable} onClick={() => setMarking({ id: m.member_id, name: m.name })}>
                {t('profile.points')}
              </Button>
            )}
            {profile && active && <ReminderHint profile={profile} cause={cause} />}
          </>
        }
      />
      {dm && <DmPanel classId={classId} channel={dm} name={m.name} onClose={() => setDm(null)} />}
      {!active && (
        <p data-testid="student-details-inactive" className="text-sm text-fg-muted">
          {t('profile.notActive')}
        </p>
      )}
      <SectionNav sections={profile ? SECTIONS : SECTIONS.filter((s) => s !== 'progress')} />
      <div data-testid="student-details-summary" id={sectionId('summary')} className="flex scroll-mt-28 flex-col gap-3 md:gap-4">
      {profileFailed && <ProfileLoadError onRetry={onRetry} />}
      {profile && (
        <AlertBanner
          profile={profile}
          actions={
            <>
              <RemindButton testId="student-details-alert-remind" classId={classId} memberId={m.member_id} name={m.name} profile={profile} writable={writable} variant="secondary" />
              <Button testId="student-details-alert-note" size="sm" variant="ghost" icon="pencil" onClick={addNote}>
                {t('profile.addNote')}
              </Button>
            </>
          }
        />
      )}
      {profile ? (
        <ProfileKpis classId={classId} memberId={m.member_id} name={m.name} profile={profile} net={d.participation.net} plus={d.participation.plus} minus={d.participation.minus} writable={writable && active} />
      ) : (
        profilePending && <SkeletonText testId="student-details-profile-loading" lines={3} />
      )}
      </div>
      {/* On a phone the two columns are one list, in the artboard's order (the wrappers' order classes); from 768 px they are the columns. */}
      <div data-testid="student-details-grid" className="grid gap-3 max-md:flex max-md:flex-col md:gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div data-testid="student-details-main" className="flex min-w-0 flex-col gap-3 max-md:contents md:gap-4">
          <Slot name="justifications" order={1}>
            <JustificationsPanel classId={classId} memberId={m.member_id} />
          </Slot>
          <Slot name="attendance" order={2} anchor="attendance">
            <AttendanceSection d={d} profile={profile} />
          </Slot>
          <Slot name="grades" order={3} anchor="grades">
            <GradesSection classId={classId} memberId={m.member_id} profile={profile} />
          </Slot>
          <Slot name="materials" order={5}>
            <ProgressSection classId={classId} memberId={m.member_id} />
          </Slot>
          {canDelete && (
            <Slot name="delete" order={15}>
              <MemberDeleteSection orgId={orgId} classId={classId} memberId={m.member_id} name={m.name} />
            </Slot>
          )}
        </div>
        <div data-testid="student-details-side" className="flex min-w-0 flex-col gap-3 max-md:contents md:gap-4">
          {profile && (
            <Slot name="course" order={4} anchor="progress">
              <CourseProgress profile={profile} />
            </Slot>
          )}
          <Slot name="identity" order={6} anchor="identity">
          <section data-testid="student-details-identity" aria-labelledby="student-details-identity-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
            <h2 data-testid="student-details-identity-title" id="student-details-identity-title" className="mb-3 text-base font-semibold">
              {t('details.identity')}
            </h2>
            <dl data-testid="student-details-identity-list" className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
              {(
                [
                  ['id', m.institutional_id ? `${m.institutional_id} · ${t(m.institutional_id_confirmed ? 'details.confirmed' : 'details.unconfirmed')}` : '–'],
                  ['instEmail', m.institutional_email ?? '–'],
                  ['groups', m.groups.length ? m.groups.map((g) => `${t(`students.kind.${g.kind}`)} ${g.name}`).join(', ') : '–'],
                  ['roster', profile && profile.member.matched === null ? t('profile.identity.noRoster') : t(m.roster_matched ? 'details.rosterMatched' : 'details.rosterNone')],
                  ['joined', fmt.date(m.joined_at, 'long')],
                ] as const
              ).map(([k, v]) => (
                <div key={k} data-testid={`student-details-${k}`} className="contents">
                  <dt data-testid={`student-details-${k}-label`} className="text-fg-muted">
                    {t(`details.field.${k}`)}
                  </dt>
                  <dd data-testid={`student-details-${k}-value`} className="break-words" dir={k === 'instEmail' ? 'ltr' : undefined}>
                    {v}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
          </Slot>
          {profile && (
            <Slot name="discussion" order={7}>
              <DiscussionStats profile={profile} />
            </Slot>
          )}
          <Slot name="participation" order={8}>
          <section data-testid="student-details-participation" aria-labelledby="student-details-participation-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
            <div data-testid="student-details-participation-head" className="mb-2 flex items-center justify-between gap-2">
              <h2 data-testid="student-details-participation-title" id="student-details-participation-title" className="text-base font-semibold">
                {t('details.participation')}
              </h2>
              {active && (
                <Button testId="student-details-participation-open" size="sm" variant="secondary" onClick={() => setMarking({ id: m.member_id, name: m.name })}>
                  {t('details.giveMark')}
                </Button>
              )}
            </div>
            <p data-testid="student-details-participation-totals" className="text-sm">
              <bdi data-testid="student-details-participation-net" dir="ltr" className="text-2xl font-semibold tabular-nums">
                {d.participation.net > 0 ? `+${d.participation.net}` : d.participation.net < 0 ? `−${-d.participation.net}` : '0'}
              </bdi>{' '}
              <span data-testid="student-details-participation-split" className="text-fg-muted">
                {t('details.split', { plus: d.participation.plus, minus: d.participation.minus })}
              </span>
            </p>
            <LatestMarks classId={classId} memberId={m.member_id} />
          </section>
          </Slot>
          {active && (
            <Slot name="points" order={9}>
              <PointsSection classId={classId} memberId={m.member_id} />
            </Slot>
          )}
          {active && (
            <Slot name="risk" order={10}>
              <RiskSection orgId={orgId} classId={classId} memberId={m.member_id} name={m.name} />
            </Slot>
          )}
          <Slot name="note" order={11} anchor="note">
            <NoteSection key={d.note?.updated_at ?? 'none'} classId={classId} memberId={m.member_id} note={d.note} />
          </Slot>
          {profile && (
            <Slot name="activity" order={12}>
              <ActivityFeed profile={profile} />
            </Slot>
          )}
          {profile && active && (
            <Slot name="zone" order={13}>
              <SensitiveZone orgId={orgId} classId={classId} memberId={m.member_id} name={m.name} muted={profile.member.muted} canMute={canMute} canWrite={writable} />
            </Slot>
          )}
          {/* DR-T02: a request names the account, which only the profile (an active member) gives. */}
          {profile && active && (
            <Slot name="data" order={14}>
              <StudentDataRequests orgId={orgId} studentId={profile.member.account_id} name={m.name} accountActive={profile.member.account_active} writable={cause === null && chat?.read_only === ''} />
            </Slot>
          )}
        </div>
      </div>
      <ParticipationModal classId={classId} member={marking} onClose={() => setMarking(null)} />
    </div>
  )
}

const TONE = { present: 'success', late: 'warning', absent: 'danger', excused: 'brand' } as const
const RECORDS_SHOWN = 8

/** Attendance: the strip and the rates (profile) or the rates alone (no profile), then the records, the latest first. */
function AttendanceSection({ d, profile }: { d: MemberDetails; profile: StudentProfile | undefined }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [all, setAll] = useState(false)
  const records = all ? d.attendance.records : d.attendance.records.slice(0, RECORDS_SHOWN)
  return (
    <section data-testid="student-details-attendance" aria-labelledby="student-details-attendance-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <div data-testid="student-details-attendance-head" className="mb-3 flex items-center justify-between gap-2">
        <h2 data-testid="student-details-attendance-title" id="student-details-attendance-title" className="text-base font-semibold">
          {t('details.attendance')}
        </h2>
        {d.attendance.records.length > RECORDS_SHOWN && (
          <Button testId="student-details-records-toggle" variant="ghost" size="sm" onClick={() => setAll((v) => !v)}>
            {all ? t('profile.attendance.showLess') : t('profile.attendance.showAll', { count: d.attendance.records.length })}
          </Button>
        )}
      </div>
      {profile ? (
        <>
          <AttendanceStrip records={d.attendance.records} profile={profile} />
        </>
      ) : (
        <dl data-testid="student-details-rates" className="mb-4 flex flex-wrap gap-3">
          <div data-testid="student-details-rate" className="rounded-xl bg-surface-muted px-3 py-2">
            <dt data-testid="student-details-rate-label" className="text-xs text-fg-muted">
              {t('details.rate')}
            </dt>
            <dd data-testid="student-details-rate-value" className="text-xl font-semibold tabular-nums">
              {d.attendance.rate === null ? '–' : formatPercent(fmt, d.attendance.rate * 100, 1)}
            </dd>
          </div>
          {d.attendance.groups.map((g, i) => (
            <div key={g.group_id} data-testid={`student-details-rate-${i}`} className="rounded-xl border border-border px-3 py-2">
              <dt data-testid={`student-details-rate-${i}-label`} className="text-xs text-fg-muted">
                {`${t(`students.kind.${g.group_kind as 'cours' | 'td' | 'tp'}`)} ${g.group_name}`}
              </dt>
              <dd data-testid={`student-details-rate-${i}-value`} className="text-lg font-semibold tabular-nums">
                {g.rate === null ? '–' : formatPercent(fmt, g.rate * 100, 1)}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {d.attendance.records.length === 0 ? (
        <p data-testid="student-details-records-empty" className="text-sm text-fg-muted">
          {t('details.noRecords')}
        </p>
      ) : (
        <ul data-testid="student-details-records" className="flex flex-col divide-y divide-border">
          {records.map((r) => (
            <li key={r.session_id} data-testid={`student-details-record-${r.session_id}`} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
              <span data-testid={`student-details-record-${r.session_id}-when`}>
                {fmt.dateTime(r.opened_at)} · {r.group_name || t('attendance.wholeClass')}
                {r.correction_reason && (
                  <span data-testid={`student-details-record-${r.session_id}-reason`} className="block text-xs text-fg-muted">
                    {t('details.reason', { reason: r.correction_reason })}
                  </span>
                )}
              </span>
              <Badge testId={`student-details-record-${r.session_id}-status`} tone={TONE[r.status]}>
                {t(`checkIn.status.${r.status}`)}
                {r.session_status === 'open' && ` · ${t('attendance.status.open')}`}
              </Badge>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/**
 * The student's points (M11-T01b), where the class has them on: the total and
 * the events behind it under the class's current rules. Never in grades.
 */
function PointsSection({ classId, memberId }: { classId: string; memberId: string }) {
  const settings = useQuery(engagementQuery(classId))
  const on = settings.data?.enabled === true
  const points = useQuery(classPointsQuery(classId, on))
  const mine = points.data?.find((p) => p.member_id === memberId)
  if (!on || !mine) return null
  return (
    <>
      <PointsCard mine={mine} />
      <BadgesCard classId={classId} memberId={memberId} badges={mine.badges ?? []} optin={mine.leaderboard_optin} leaderboard={settings.data?.leaderboard === true} />
    </>
  )
}

/**
 * The student's at-risk flags (M11-T03b), professor-only: each with its reasons
 * and records, and "Mettre en pause" / "Réactiver" where the class is writable.
 * Nothing shows while the class has the flags off.
 */
function RiskSection({ orgId, classId, memberId, name }: { orgId: string; classId: string; memberId: string; name: string }) {
  const { t } = useI18n()
  const risk = useQuery(riskQuery(classId))
  const canWrite = useRiskWritable(classId)
  if (risk.data?.enabled !== true) return null
  const mine = risk.data.members.find((r) => r.member_id === memberId)
  const prefix = 'student-details-risk'
  return (
    <section data-testid={prefix} aria-labelledby={`${prefix}-title`} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid={`${prefix}-title`} id={`${prefix}-title`} className="text-base font-semibold">
        {t('risk.details.title')}
      </h2>
      <p data-testid={`${prefix}-hint`} className="text-xs text-fg-muted">
        {t('risk.details.hint')}
      </p>
      {!mine || (mine.flags.length === 0 && mine.snoozed.length === 0) ? (
        <p data-testid={`${prefix}-empty`} className="text-sm text-fg-muted">
          {t('risk.details.empty')}
        </p>
      ) : (
        <>
          {mine.flags.map((f) => (
            <FlagView key={f.rule} orgId={orgId} classId={classId} memberId={memberId} name={name} flag={f} prefix={prefix} canSnooze={canWrite} />
          ))}
          {mine.snoozed.map((s) => (
            <SnoozedView key={s.rule} classId={classId} memberId={memberId} name={name} snooze={s} prefix={prefix} canLift={canWrite} />
          ))}
        </>
      )}
    </section>
  )
}

function PointsCard({ mine }: { mine: MemberPoints }) {
  const { t } = useI18n()
  return (
    <section data-testid="student-details-points" aria-labelledby="student-details-points-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="student-details-points-title" id="student-details-points-title" className="mb-2 text-base font-semibold">
        {t('engagement.details.title')}
      </h2>
      <p data-testid="student-details-points-total" className="mb-2 text-2xl font-semibold tabular-nums">
        <bdi data-testid="student-details-points-total-value" dir="ltr">
          {mine.total}
        </bdi>
      </p>
      <p data-testid="student-details-points-hint" className="mb-2 text-xs text-fg-muted">
        {t('engagement.details.hint')}
      </p>
      {mine.breakdown.some((l) => l.count > 0) ? (
        <EngagementBreakdown testId="student-details-points-lines" label={t('engagement.details.breakdown')} lines={mine.breakdown} />
      ) : (
        <p data-testid="student-details-points-empty" className="text-sm text-fg-muted">
          {t('engagement.details.empty')}
        </p>
      )}
    </section>
  )
}

/**
 * The student's badges (M11-T02b), with "Retirer" (the class's owner, a
 * writable class, no impersonation). A removed badge is awarded again by the
 * next sweep when its condition still holds (said in the dialog).
 */
function BadgesCard({ classId, memberId, badges, optin, leaderboard }: { classId: string; memberId: string; badges: EarnedBadge[]; optin: boolean | undefined; leaderboard: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const cls = useQuery(classQuery(classId))
  const canRemove = !impersonating && cls.data?.archived_at === null
  const [removing, setRemoving] = useState<BadgeKind | null>(null)
  const remove = useMutation({
    mutationFn: (badge: BadgeKind) => removeBadge(qc, classId, memberId, badge),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('badges.removed') })
      closeDialog()
    },
    onError: (err) => {
      // 404: already gone (another tab); the class turned read-only: read again.
      if (isApiError(err) && (err.code === 'not_found' || err.code === 'class_read_only')) {
        void qc.invalidateQueries({ queryKey: engagementKeys.points(classId) })
        void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
      }
      // Already gone: nothing left to confirm.
      if (isApiError(err) && err.code === 'not_found') closeDialog()
    },
  })
  const openDialog = (b: BadgeKind) => {
    remove.reset()
    setRemoving(b)
  }
  function closeDialog() {
    remove.reset()
    setRemoving(null)
  }
  const held = new Map(badges.map((b) => [b.badge, b.earned_at]))
  const shown = BADGES.filter((b) => held.has(b))
  return (
    <section data-testid="student-details-badges" aria-labelledby="student-details-badges-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="student-details-badges-title" id="student-details-badges-title" className="mb-2 text-base font-semibold">
        {t('badges.details.title')}
      </h2>
      {leaderboard && optin !== undefined && (
        <p data-testid="student-details-badges-optin" className="mb-2 text-sm text-fg-muted">
          {t(optin ? 'badges.details.optinYes' : 'badges.details.optinNo')}
        </p>
      )}
      {shown.length === 0 ? (
        <p data-testid="student-details-badges-empty" className="text-sm text-fg-muted">
          {t('badges.details.empty')}
        </p>
      ) : (
        <ul data-testid="student-details-badges-list" className="flex flex-col divide-y divide-border text-sm">
          {shown.map((b) => (
            <li key={b} data-testid={`student-details-badge-${b}`} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <span data-testid={`student-details-badge-${b}-text`} className="min-w-0">
                <span data-testid={`student-details-badge-${b}-name`} className="font-medium">
                  {t(`badge.name.${b}`)}
                </span>
                <span data-testid={`student-details-badge-${b}-date`} className="ms-2 text-xs text-fg-muted">
                  {fmt.date(held.get(b) ?? '', 'medium')}
                </span>
              </span>
              {canRemove && (
                <Button testId={`student-details-badge-${b}-remove`} size="sm" variant="ghost" onClick={() => openDialog(b)}>
                  {t('badges.remove')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      <Modal
        testId="student-details-badge-dialog"
        open={removing !== null}
        onClose={() => !remove.isPending && closeDialog()}
        title={removing ? t('badges.removeTitle', { name: t(`badge.name.${removing}`) }) : ''}
        closeLabel={t('common.close')}
        busy={remove.isPending}
        footer={
          <>
            <Button testId="student-details-badge-cancel" variant="ghost" disabled={remove.isPending} onClick={closeDialog}>
              {t('common.cancel')}
            </Button>
            <Button testId="student-details-badge-confirm" variant="danger" loading={remove.isPending} onClick={() => removing && remove.mutate(removing)}>
              {t('badges.remove')}
            </Button>
          </>
        }
      >
        <p data-testid="student-details-badge-dialog-text" className="text-sm">
          {t('badges.removeBody')}
        </p>
        {remove.isError && <FormError testId="student-details-badge-error" message={t(errorMessageKey(remove.error, { class_read_only: 'class.error.readOnly' }))} />}
      </Modal>
    </section>
  )
}

/**
 * "Écrire" (M8-T02b): opens (or makes) the student's DM while the DMs are on
 * and the professor can write (not a read-only class, not an impersonation);
 * the conversation shows in a panel on this page.
 */
function WriteButton({ classId, memberId, chat, onOpen }: { classId: string; memberId: string; chat: ClassChat; onOpen: (c: ChatChannel) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const open = useMutation({
    mutationFn: () => openDm(qc, classId, memberId),
    onSuccess: onOpen,
    onError: (err) => {
      if (!changesChannel(err)) return
      void qc.invalidateQueries({ queryKey: classChatKey(classId) })
      // 404: the member is no longer active (or gone): their page is read again.
      if (isApiError(err) && err.code === 'not_found') void qc.invalidateQueries({ queryKey: memberDetailsKey(classId, memberId), exact: true })
    },
  })
  if (!chat.dm_enabled || chat.read_only !== '' || impersonating) return null
  return (
    <span data-testid="student-details-write-wrap" className="inline-flex flex-col items-end gap-1">
      <Button testId="student-details-write" size="sm" variant="secondary" loading={open.isPending} onClick={() => open.mutate()}>
        <Icon testId="student-details-write-icon" name="message" className="size-4" />
        {t('chat.dm.write')}
      </Button>
      {open.isError && <FormError testId="student-details-write-error" message={chatErrorText(t, open.error)} />}
    </span>
  )
}

/** The student's DM, opened from "Écrire": the shared conversation, closed with "Fermer". */
function DmPanel({ classId, channel, name, onClose }: { classId: string; channel: ChatChannel; name: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const chat = useQuery(classChatQuery(classId))
  // The class's list is fresh after a switch (chat.settings); the open's answer until it is read.
  const live: ChatChannel = chat.data ? { ...channel, enabled: chat.data.dm_enabled, can_send: chat.data.dm_enabled && chat.data.read_only === '' && !impersonating } : channel
  const notice = chat.data ? chatNotice(chat.data, live, impersonating) : null
  return (
    <section data-testid="student-details-dm" aria-labelledby="student-details-dm-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <div data-testid="student-details-dm-head" className="flex items-center justify-between gap-2">
        <h2 data-testid="student-details-dm-title" id="student-details-dm-title" dir="auto" className="text-base font-semibold">
          {t('chat.dm.with', { name })}
        </h2>
        <Button testId="student-details-dm-close" variant="ghost" size="sm" onClick={onClose}>
          {t('chat.dm.close')}
        </Button>
      </div>
      <ChatConversation
        key={channel.id}
        testId="student-details-dm-conversation"
        dm
        channelId={channel.id}
        canSend={live.can_send}
        upload={chat.data?.upload ?? null}
        notice={notice && t(notice)}
        label={t('chat.dm.with', { name })}
        onChannelChanged={() => {
          void qc.invalidateQueries({ queryKey: classChatKey(classId) })
          void qc.invalidateQueries({ queryKey: dmListKey(classId) })
        }}
      />
    </section>
  )
}

/**
 * Grades and attempts (M3-T17), read-only: the student's line of the
 * gradebook as the professor sees it (drafts included), then their attempts
 * at each quiz with the times, the score and the device log.
 */
function GradesSection({ classId, memberId, profile }: { classId: string; memberId: string; profile: StudentProfile | undefined }) {
  const { t } = useI18n()
  const grades = useQuery(memberGradesQuery(classId, memberId))
  return (
    <section data-testid="student-details-grades" aria-labelledby="student-details-grades-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="student-details-grades-title" id="student-details-grades-title" className="mb-3 text-base font-semibold">
        {t('details.gradesTitle')}
      </h2>
      {profile ? (
        <div data-testid="student-details-grades-body-profile" className="flex flex-col gap-4">
          <GradesList
            list={{
              listed: grades.data?.listed ?? true,
              scale: grades.data?.rules.scale ?? 20,
              passMark: profile.alert.pass_mark,
              finalRounded: profile.grades.final_rounded,
              passed: profile.grades.passed,
              categories: profile.grades.categories,
              columns: profile.grades.columns.map((c) => {
                const extra = grades.data?.columns.find((x) => x.id === c.id)
                return { id: c.id, title: c.title, categoryId: c.category_id, replacesId: extra?.replaces_id ?? null, publishedAt: c.published_at, cell: c.cell ?? { status: 'pending', value: null } }
              }),
            }}
          />
          {grades.isPending ? <SkeletonText testId="student-details-grades-loading" lines={2} /> : grades.isError ? <FormError testId="student-details-grades-error" message={t(errorMessageKey(grades.error))} /> : <AttemptsBlock g={grades.data} />}
        </div>
      ) : grades.isPending ? (
        <SkeletonText testId="student-details-grades-loading" lines={3} />
      ) : grades.isError ? (
        <FormError testId="student-details-grades-error" message={t(errorMessageKey(grades.error))} />
      ) : (
        <div data-testid="student-details-grades-body" className="flex flex-col gap-4">
          <GradesList
            list={{
              listed: grades.data.listed,
              scale: grades.data.rules.scale,
              passMark: grades.data.rules.pass_mark,
              finalRounded: grades.data.final_rounded,
              passed: grades.data.passed,
              categories: grades.data.categories,
              columns: grades.data.columns.map((c) => ({ id: c.id, title: c.title, categoryId: c.category_id, replacesId: c.replaces_id, publishedAt: c.published_at, cell: c.cell })),
            }}
          />
          <AttemptsBlock g={grades.data} />
        </div>
      )}
    </section>
  )
}

interface GradesListData {
  listed: boolean
  scale: number
  passMark: number
  finalRounded: number | null
  passed: boolean | null
  categories: { id: string; name: string; weight: number; average: number | null }[]
  columns: { id: string; title: string; categoryId: string | null; replacesId: string | null; publishedAt: string | null; cell: MemberGradeCell }[]
}

/** The student's line of the gradebook: the final grade, each category's average, each column with its cell and Brouillon / Publiée. */
function GradesList({ list: g }: { list: GradesListData }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const scale = num(g.scale)
  const categories = new Map(g.categories.map((k) => [k.id, k.name]))
  if (!g.listed) {
    return (
      <p data-testid="student-details-grades-unlisted" className="text-sm text-fg-muted">
        {t('details.gradesUnlisted')}
      </p>
    )
  }
  if (g.columns.length === 0) {
    return (
      <p data-testid="student-details-grades-empty" className="text-sm text-fg-muted">
        {t('details.gradesEmpty')}
      </p>
    )
  }
  return (
    <>
      <dl data-testid="student-details-grades-summary" className="flex flex-wrap gap-3">
        <div data-testid="student-details-grades-final" className="rounded-xl bg-surface-muted px-3 py-2">
          <dt data-testid="student-details-grades-final-label" className="text-xs text-fg-muted">
            {t('gradebook.finalGrade')}
          </dt>
          <dd data-testid="student-details-grades-final-value" className={cn('text-xl font-semibold tabular-nums', g.passed === false && 'text-danger-fg')}>
            {g.finalRounded === null ? '–' : t('myGrades.grade', { grade: num(g.finalRounded), max: scale })}
          </dd>
        </div>
        {g.categories.map((k) => (
          <div key={k.id} data-testid={`student-details-grades-average-${k.id}`} className="rounded-xl border border-border px-3 py-2">
            <dt data-testid={`student-details-grades-average-${k.id}-label`} dir="auto" className="text-xs text-fg-muted">
              {k.name}
            </dt>
            <dd data-testid={`student-details-grades-average-${k.id}-value`} className="text-lg font-semibold tabular-nums">
              {k.average === null ? '–' : num(k.average)}
            </dd>
          </div>
        ))}
      </dl>
      <ul data-testid="student-details-grades-columns" className="flex flex-col divide-y divide-border">
        {g.columns.map((c) => {
          const id = `student-details-grade-${c.id}`
          const counted = c.cell.counts ?? c.cell.value
          return (
            <li key={c.id} data-testid={id} data-status={c.cell.status} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
              <span data-testid={`${id}-info`} className="min-w-0">
                <span data-testid={`${id}-title`} dir="auto">
                  {c.title}
                </span>
                <span data-testid={`${id}-category`} dir="auto" className="block text-xs text-fg-muted">
                  {c.replacesId ? t('details.gradesRattrapage') : c.categoryId ? (categories.get(c.categoryId) ?? '') : t('myGrades.uncategorized')}
                </span>
                {c.cell.overridden && (
                  <span data-testid={`${id}-override`} dir="auto" className="block text-xs text-fg-muted">
                    {t('gradebook.activeOverride', { reason: c.cell.reason ?? '' })}
                  </span>
                )}
                {c.cell.dropped && (
                  <span data-testid={`${id}-dropped`} title={t('gradebook.droppedNote')} className="inline-flex items-center gap-1 text-xs text-fg-muted">
                    <Icon testId={`${id}-dropped-icon`} name="eyeOff" className="size-3.5" />
                    {t('gradebook.dropped')}
                  </span>
                )}
                {c.cell.counts !== undefined && (
                  <span data-testid={`${id}-counts`} className="block text-xs text-fg-muted">
                    {t('myGrades.counts', { grade: num(c.cell.counts), max: scale })}
                  </span>
                )}
              </span>
              <span data-testid={`${id}-end`} className="flex items-center gap-2">
                {c.cell.value !== null && c.cell.status === 'graded' ? (
                  <bdi
                    data-testid={`${id}-value`}
                    dir="ltr"
                    className={cn('font-semibold tabular-nums', counted !== null && counted < g.passMark && 'text-danger-fg', c.cell.dropped && 'text-fg-muted line-through')}
                  >
                    {t('myGrades.grade', { grade: num(c.cell.value), max: scale })}
                  </bdi>
                ) : (
                  <Badge testId={`${id}-status`} tone={c.cell.status === 'missing' ? 'danger' : 'neutral'}>
                    {t(`myGrades.status.${c.cell.status === 'graded' ? 'pending' : c.cell.status}`)}
                  </Badge>
                )}
                <Badge testId={`${id}-published`} tone={c.publishedAt ? 'success' : 'neutral'}>
                  {t(c.publishedAt ? 'gradebook.publish.published' : 'gradebook.publish.draft')}
                </Badge>
              </span>
            </li>
          )
        })}
      </ul>
    </>
  )
}

/** The student's attempts at each quiz, with the times, the score and the device log. */
function AttemptsBlock({ g }: { g: MemberGrades }) {
  const { t } = useI18n()
  return (
    <div data-testid="student-details-attempts" className="flex flex-col gap-2">
      <h3 data-testid="student-details-attempts-title" className="text-sm font-semibold">
        {t('details.attempts')}
      </h3>
      {g.quizzes.length === 0 ? (
        <p data-testid="student-details-attempts-empty" className="text-sm text-fg-muted">
          {t('details.attemptsEmpty')}
        </p>
      ) : (
        g.quizzes.map((q) => (
          <div key={q.quiz_id} data-testid={`student-details-quiz-${q.quiz_id}`} className="rounded-xl border border-border px-3 py-2">
            <p data-testid={`student-details-quiz-${q.quiz_id}-title`} dir="auto" className="text-sm font-medium">
              {q.title}
            </p>
            <ul data-testid={`student-details-quiz-${q.quiz_id}-attempts`} className="flex flex-col divide-y divide-border">
              {q.attempts.map((a) => (
                <AttemptRow key={a.id} a={a} />
              ))}
            </ul>
          </div>
        ))
      )}
    </div>
  )
}

const ATTEMPT_TONE = { in_progress: 'warning', submitted: 'neutral', grading: 'warning', scored: 'success' } as const

/** One attempt: its number, state, times, score in points, and the devices that took it up. */
function AttemptRow({ a }: { a: MemberAttempt }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (v: number) => fmt.number(v, { maximumFractionDigits: 2 })
  const id = `student-details-attempt-${a.id}`
  return (
    <li data-testid={id} className="flex flex-col gap-1 py-2 text-sm">
      <div data-testid={`${id}-line`} className="flex flex-wrap items-center justify-between gap-2">
        <span data-testid={`${id}-no`} className="font-medium">
          {t('details.attemptNo', { n: a.attempt_no })}
        </span>
        <span data-testid={`${id}-end`} className="flex flex-wrap items-center gap-2">
          {a.score !== null && (
            <bdi data-testid={`${id}-score`} dir="ltr" className="font-semibold tabular-nums">
              {t('details.attemptScore', { score: num(a.score), total: num(a.total) })}
            </bdi>
          )}
          <Badge testId={`${id}-state`} tone={ATTEMPT_TONE[a.state]}>
            {t(`details.attemptState.${a.state}`)}
          </Badge>
          {a.device_switch && (
            <Badge testId={`${id}-switch`} tone="warning">
              {t('details.deviceSwitch')}
            </Badge>
          )}
        </span>
      </div>
      <p data-testid={`${id}-times`} className="text-xs text-fg-muted">
        {t('details.attemptStarted', { date: fmt.dateTime(a.started_at) })}
        {a.submitted_at && ` · ${t('details.attemptSubmitted', { date: fmt.dateTime(a.submitted_at) })}`}
      </p>
      {a.devices.length > 0 && (
        <ol data-testid={`${id}-devices`} aria-label={t('details.devices')} className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-fg-muted">
          {a.devices.map((d, i) => (
            <li key={i} data-testid={`${id}-device-${i}`}>
              {t('details.deviceVisit', { n: d.device, time: fmt.dateTime(d.at) })}
            </li>
          ))}
        </ol>
      )}
    </li>
  )
}

/** The released items of the class's course, each done (with its date) or not, and the count. */
function ProgressSection({ classId, memberId }: { classId: string; memberId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const progress = useQuery(memberProgressQuery(classId, memberId))
  return (
    <section data-testid="student-details-progress" aria-labelledby="student-details-progress-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <div data-testid="student-details-progress-head" className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h2 data-testid="student-details-progress-title" id="student-details-progress-title" className="text-base font-semibold">
          {t('details.progress')}
        </h2>
        {progress.data && progress.data.released > 0 && (
          <span data-testid="student-details-progress-count" className="text-sm text-fg-muted tabular-nums">
            {t('details.progressCount', { done: progress.data.done, total: progress.data.released })}
          </span>
        )}
      </div>
      {progress.isPending ? (
        <SkeletonText testId="student-details-progress-loading" lines={3} />
      ) : progress.isError ? (
        <FormError testId="student-details-progress-error" message={t(errorMessageKey(progress.error))} />
      ) : progress.data.items.length === 0 ? (
        <p data-testid="student-details-progress-empty" className="text-sm text-fg-muted">
          {t('details.progressEmpty')}
        </p>
      ) : (
        <ul data-testid="student-details-progress-items" className="flex flex-col divide-y divide-border">
          {progress.data.items.map((it) => (
            <li key={it.id} data-testid={`student-details-progress-${it.id}`} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
              <span data-testid={`student-details-progress-${it.id}-title`} dir="auto" className="min-w-0">
                {it.title}
                <span data-testid={`student-details-progress-${it.id}-section`} dir="auto" className="block text-xs text-fg-muted">
                  {it.section_title}
                </span>
              </span>
              <Badge testId={`student-details-progress-${it.id}-status`} tone={it.done_at ? 'success' : 'neutral'}>
                {it.done_at ? t('details.progressDone', { date: fmt.date(it.done_at) }) : t('details.progressTodo')}
              </Badge>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/** The latest marks (the page shows 5; the dialog has the history with delete). */
function LatestMarks({ classId, memberId }: { classId: string; memberId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const marks = useQuery(marksQuery(classId, memberId)).data ?? []
  if (marks.length === 0) return null
  return (
    <ul data-testid="student-details-marks" className="mt-3 flex flex-col gap-1 text-sm">
      {marks.slice(0, 5).map((mk) => (
        <li key={mk.id} data-testid={`student-details-mark-${mk.id}`} className="flex flex-wrap items-baseline gap-2">
          <bdi data-testid={`student-details-mark-${mk.id}-value`} dir="ltr" className={mk.value === 1 ? 'font-semibold text-success-fg' : 'font-semibold text-danger-fg'}>
            {mk.value === 1 ? '+1' : '−1'}
          </bdi>
          <span data-testid={`student-details-mark-${mk.id}-text`}>
            {mk.tag ? t(`participation.tag.${mk.tag}`) : ''}
            {mk.note ? `${mk.tag ? ' · ' : ''}${mk.note}` : ''}
          </span>
          <span data-testid={`student-details-mark-${mk.id}-when`} className="text-xs text-fg-muted">
            {fmt.dateTime(mk.created_at)}
          </span>
        </li>
      ))}
    </ul>
  )
}

function NoteSection({ classId, memberId, note }: { classId: string; memberId: string; note: MemberDetails['note'] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [body, setBody] = useState(note?.body ?? '')
  const save = useMutation({
    mutationFn: () => saveNote(qc, classId, memberId, body),
    onSuccess: () => toast.push({ kind: 'success', message: t('details.noteSaved') }),
  })
  const changed = body.trim() !== (note?.body ?? '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (changed && !save.isPending) save.mutate()
  }
  return (
    <section data-testid="student-details-note" aria-labelledby="student-details-note-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="student-details-note-title" id="student-details-note-title" className="text-base font-semibold">
        {t('details.note')}
      </h2>
      <p data-testid="student-details-note-hint" className="mb-3 text-xs text-fg-muted">
        {t('details.noteHint')}
      </p>
      <form data-testid="student-details-note-form" onSubmit={submit} className="flex flex-col gap-3">
        <Textarea
          testId="student-details-note-body"
          label={t('details.note')}
          hint={note ? t('details.noteUpdated', { when: fmt.relative(note.updated_at) }) : t('details.noteMax', { max: NOTE_MAX })}
          maxLength={NOTE_MAX}
          rows={5}
          value={body}
          onChange={(e) => setBody(e.target.value)}
        />
        {save.isError && <FormError testId="student-details-note-error" message={t(errorMessageKey(save.error))} />}
        <div data-testid="student-details-note-actions" className="flex justify-end">
          <Button testId="student-details-note-save" type="submit" disabled={!changed} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
    </section>
  )
}
