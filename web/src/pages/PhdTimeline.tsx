// PhD timeline (M13-T05b): the card on the student and the professor PhD detail
// pages. Events are newest first, as the server sends them; a type this screen
// does not know is not shown.
// Spec: docs/specs/phd.md "Timeline (M13-T05a)".
import { useInfiniteQuery } from '@tanstack/react-query'
import { FormError } from '../admin/period-ui'
import { api } from '../api/client'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { SkeletonText } from '../ui/Skeleton'
import {
  PHD_COMMENT_TARGETS,
  PHD_DELIVERABLE_KINDS,
  PHD_DELIVERABLE_STATUSES,
  myPhdKeys,
  phdError,
  phdKeys,
  type PhdParty,
} from '../workspace/phd-api'

const EVENT_TYPES = [
  'record_created',
  'report_submitted',
  'deliverable_added',
  'stage_completed',
  'report_reviewed',
  'comment_posted',
] as const
type EventType = (typeof EVENT_TYPES)[number]

const EXCERPT_MAX = 280

export interface PhdTimelineEvent {
  type: string
  at: string
  source_id: string
  title: string
  kind: string
  status: string
  target_id: string | null
  excerpt: string
  actor_name: string
  actor_role: string
}

type KnownEvent = PhdTimelineEvent & { type: EventType }

const isKnown = (e: PhdTimelineEvent): e is KnownEvent => (EVENT_TYPES as readonly string[]).includes(e.type)

/** `value` if it is one of `list`, so an unknown value never becomes a message key. */
const oneOf = <T extends string>(list: readonly T[], value: string): T | undefined => list.find((v) => v === value)

const ROLE_KEY = {
  supervisor: 'phd.role.supervisor',
  cosupervisor: 'phd.role.cosupervisor',
  student: 'phd.comments.authorStudent',
} as const

function TimelineEvent({ prefix, event }: { prefix: string; event: KnownEvent }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `${event.type}-${event.source_id}`
  const role = oneOf(['supervisor', 'cosupervisor', 'student'] as const, event.actor_role)
  const deliverable = event.type === 'deliverable_added'
  const kind = deliverable ? oneOf(PHD_DELIVERABLE_KINDS, event.kind) : undefined
  const status = deliverable ? oneOf(PHD_DELIVERABLE_STATUSES, event.status) : undefined
  const target = event.type === 'comment_posted' ? oneOf(PHD_COMMENT_TARGETS, event.kind) : undefined

  return (
    <li data-testid={`${prefix}-event-${id}`} className="space-y-1 py-3 first:pt-0 last:pb-0">
      <div data-testid={`${prefix}-head-${id}`} className="flex flex-wrap items-center justify-between gap-2">
        <div data-testid={`${prefix}-what-${id}`} className="flex flex-wrap items-center gap-2">
          <h3 data-testid={`${prefix}-type-${id}`} className="text-body-sm font-medium text-fg">
            {t(`phd.timeline.event.${event.type}`)}
          </h3>
          {target && (
            <Badge testId={`${prefix}-target-${id}`} tone="neutral" shape="tag">
              {t(`phd.timeline.target.${target}`)}
            </Badge>
          )}
          {kind && (
            <Badge testId={`${prefix}-kind-${id}`} tone="neutral" shape="tag">
              {t(`phd.deliverables.kind.${kind}`)}
            </Badge>
          )}
          {status && (
            <Badge testId={`${prefix}-status-${id}`} tone="accent" shape="tag">
              {t(`phd.deliverables.status.${status}`)}
            </Badge>
          )}
        </div>
        <time data-testid={`${prefix}-time-${id}`} dateTime={event.at} className="text-caption tabular-nums text-fg-muted">
          {fmt.dateTime(event.at)}
        </time>
      </div>
      {event.title && (
        <p data-testid={`${prefix}-title-${id}`} dir="auto" className="text-body-sm wrap-anywhere text-fg">
          {event.title}
        </p>
      )}
      {event.excerpt && (
        <p data-testid={`${prefix}-excerpt-${id}`} dir="auto" className="text-body-sm wrap-anywhere whitespace-pre-wrap text-fg-secondary">
          {event.excerpt}
          {/* The server cuts at EXCERPT_MAX characters. */}
          {[...event.excerpt].length >= EXCERPT_MAX && '…'}
        </p>
      )}
      {(event.actor_name || role) && (
        <p data-testid={`${prefix}-actor-${id}`} className="flex flex-wrap gap-2 text-caption text-fg-muted">
          {event.actor_name && <bdi data-testid={`${prefix}-actor-name-${id}`}>{event.actor_name}</bdi>}
          {role && <span data-testid={`${prefix}-actor-role-${id}`}>{t(ROLE_KEY[role])}</span>}
        </p>
      )}
    </li>
  )
}

export function PhdTimelineCard({ side, phdId }: { side: PhdParty; phdId: string }) {
  const { t } = useI18n()
  const student = side === 'student'
  const prefix = student ? 'student-phd-timeline' : 'phd-timeline'

  const list = useInfiniteQuery({
    queryKey: student ? myPhdKeys.timeline(phdId) : phdKeys.timeline(phdId),
    queryFn: ({ pageParam, signal }) =>
      api.get<{ events: PhdTimelineEvent[]; next: string }>(
        `/app${student ? '/me' : ''}/phd/${encodeURIComponent(phdId)}/timeline${pageParam ? `?cursor=${encodeURIComponent(pageParam)}` : ''}`,
        { signal },
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const events = list.data?.pages.flatMap((pg) => pg.events).filter(isKnown) ?? []

  return (
    <Card testId={`${prefix}-card`} as="section">
      <CardHeader testId={`${prefix}-header`} title={t('phd.timeline.title')} className="mb-3" />

      {list.isPending ? (
        <SkeletonText testId={`${prefix}-loading`} lines={3} />
      ) : (
        <div data-testid={`${prefix}-body`} className="flex flex-col gap-3">
          {events.length > 0 ? (
            <ol data-testid={`${prefix}-list`} className="divide-y divide-divider">
              {events.map((e) => (
                <TimelineEvent key={`${e.type}-${e.source_id}`} prefix={prefix} event={e} />
              ))}
            </ol>
          ) : (
            list.data &&
            !list.hasNextPage && (
              <p data-testid={`${prefix}-empty`} className="text-body-sm text-fg-muted">
                {t('phd.timeline.empty')}
              </p>
            )
          )}
          {/* A failed later page or refresh keeps the events already shown. */}
          {list.isError && <FormError testId={`${prefix}-error`} message={t(phdError(list.error).key)} />}
          {list.hasNextPage && (
            <Button
              testId={`${prefix}-load-more`}
              variant="secondary"
              size="sm"
              className="self-start"
              loading={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              {t('pagination.showMore')}
            </Button>
          )}
        </div>
      )}
    </Card>
  )
}
