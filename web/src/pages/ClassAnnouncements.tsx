// The class's "Annonces" tab for the professor (M7-T02b): the announcements
// (scheduled and published, latest date first), a Markdown form to write one
// to the whole class or one group, now or at a date (the org's wall clock),
// to edit it (a published one keeps its group and date) and to delete it
// after a confirmation. Read only on an archived class and under
// impersonation. Spec: docs/specs/announcements.md.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import {
  ANNOUNCEMENT_BODY_MAX,
  ANNOUNCEMENT_ERRORS,
  ANNOUNCEMENT_TITLE_MAX,
  announcementsKey,
  announcementsQuery,
  createAnnouncement,
  deleteAnnouncement,
  updateAnnouncement,
  type Announcement,
  groupLabel as labelOf,
} from '../app/announcements-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { wallClock } from '../workspace/attendance-api'
import { groupsQuery } from '../workspace/class-members-api'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))

/** The group select's value for the whole class. */
const WHOLE = 'all'

export function AnnouncementsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const groupLabel = (g: Parameters<typeof labelOf>[1]) => labelOf(t, g)
  // A read-only impersonation reads; it writes nothing.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const list = useInfiniteQuery(announcementsQuery(classId))
  const items = list.data?.pages.flatMap((p) => p.announcements) ?? []
  // The form: null closed, 'new', or the announcement being edited.
  const [editing, setEditing] = useState<'new' | Announcement | null>(null)
  const [deleting, setDeleting] = useState<Announcement | null>(null)
  return (
    <section data-testid="announcements" aria-labelledby="announcements-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="announcements-heading" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="announcements-heading-text">
          <h2 data-testid="announcements-title" id="announcements-title" className="text-base font-semibold">
            {t('announcements.title')}
          </h2>
          <p data-testid="announcements-hint" className="text-sm text-fg-muted">
            {t('announcements.hint')}
          </p>
        </div>
        {!readOnly && (
          // While a form is open, nothing else opens one: a draft is never silently dropped.
          <Button testId="announcements-new" size="sm" disabled={editing !== null} onClick={() => setEditing('new')}>
            <Icon testId="announcements-new-icon" name="plus" className="size-4" />
            {t('announcements.new')}
          </Button>
        )}
      </div>
      {!readOnly && editing !== null && (
        <AnnouncementForm
          key={editing === 'new' ? 'new' : editing.id}
          classId={classId}
          existing={editing === 'new' ? null : editing}
          onDone={() => setEditing(null)}
        />
      )}
      {list.isPending ? (
        <SkeletonText testId="announcements-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="announcements-error" message={t(errorMessageKey(list.error))} />
      ) : items.length === 0 ? (
        <EmptyState testId="announcements-empty" icon="inbox" title={t('announcements.empty')} description={readOnly ? undefined : t('announcements.emptyHint')} />
      ) : (
        <ul data-testid="announcements-list" className="flex flex-col divide-y divide-border">
          {items.map((a) => {
            const id = `announcements-a-${a.id}`
            const scheduled = a.state === 'scheduled'
            return (
              <li key={a.id} data-testid={id} className="flex flex-col gap-2 py-3">
                <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                  <span data-testid={`${id}-title`} dir="auto" className="min-w-0 flex-1 basis-48 font-medium">
                    {a.title}
                  </span>
                  <Badge testId={`${id}-state`} tone={scheduled ? 'warning' : 'success'}>
                    {t(`announcements.state.${a.state}`)}
                  </Badge>
                  <Badge testId={`${id}-group`} tone={a.group ? 'brand' : 'neutral'}>
                    {groupLabel(a.group)}
                  </Badge>
                </div>
                <p data-testid={`${id}-meta`} className="text-xs text-fg-muted">
                  {t(scheduled ? 'announcements.scheduledFor' : 'announcements.publishedOn', { date: fmt.dateTime(a.publish_at, 'short') })}
                  {a.edited_at && (
                    <span data-testid={`${id}-edited`} title={fmt.dateTime(a.edited_at, 'short')}>
                      {` · ${t('announcements.edited')}`}
                    </span>
                  )}
                </p>
                {a.body_md.trim() !== '' && (
                  <Suspense fallback={<SkeletonText testId={`${id}-body-loading`} lines={2} />}>
                    <Markdown testId={`${id}-body`} source={a.body_md} />
                  </Suspense>
                )}
                {!readOnly && (
                  <div data-testid={`${id}-actions`} className="flex flex-wrap gap-2">
                    <Button testId={`${id}-edit`} variant="secondary" size="sm" disabled={editing !== null} aria-label={t('announcements.editLabel', { title: a.title })} onClick={() => setEditing(a)}>
                      {t('common.edit')}
                    </Button>
                    <Button testId={`${id}-delete`} variant="ghost" size="sm" disabled={editing !== null} aria-label={t('announcements.deleteLabel', { title: a.title })} onClick={() => setDeleting(a)}>
                      {t('common.delete')}
                    </Button>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {list.hasNextPage && (
        <div data-testid="announcements-more-row" className="flex justify-center">
          <Button testId="announcements-more" variant="secondary" size="sm" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('announcements.more')}
          </Button>
        </div>
      )}
      {list.isFetchNextPageError && <FormError testId="announcements-more-error" message={t(errorMessageKey(list.error))} />}
      {!readOnly && (
        <DeleteDialog
          classId={classId}
          announcement={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={(a) => {
            setDeleting(null)
            // The form of a deleted one closes.
            if (editing !== null && editing !== 'new' && editing.id === a.id) setEditing(null)
          }}
        />
      )}
    </section>
  )
}

/** Writes one: a new one, or edits `existing` (published: its title and text only). */
function AnnouncementForm(props: { classId: string; existing: Announcement | null; onDone: () => void }) {
  // A scheduled date is the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="announcements-form">{(tz) => <AnnouncementFormIn {...props} tz={tz} />}</WithTimeZone>
}

function AnnouncementFormIn({ classId, existing, onDone, tz }: { classId: string; existing: Announcement | null; onDone: () => void; tz: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const groupLabel = (g: Parameters<typeof labelOf>[1]) => labelOf(t, g)
  const groups = useQuery(groupsQuery(classId))
  const published = existing?.state === 'published'
  const [title, setTitle] = useState(existing?.title ?? '')
  const [body, setBody] = useState(existing?.body_md ?? '')
  const [group, setGroup] = useState(existing?.group?.id ?? WHOLE)
  const [when, setWhen] = useState<'now' | 'scheduled'>(existing?.state === 'scheduled' ? 'scheduled' : 'now')
  // A scheduled one's date, as the org's wall clock (sent back unchanged, the server keeps it).
  const [date, setDate] = useState(existing?.state === 'scheduled' ? wallClock(existing.publish_at, tz) : '')
  // Opened: brought into view, the title focused (the list may be long).
  const formRef = useRef<HTMLFormElement>(null)
  useEffect(() => {
    formRef.current?.scrollIntoView?.({ block: 'start' })
    formRef.current?.querySelector<HTMLInputElement>('[data-testid="announcements-form-name"]')?.focus({ preventScroll: true })
  }, [])
  const save = useMutation({
    mutationFn: () => {
      const input = {
        title,
        body_md: body,
        group_id: group === WHOLE ? null : group,
        // A published one: '' is "no change" to its date.
        publish_at: !published && when === 'scheduled' ? date : '',
      }
      return existing ? updateAnnouncement(qc, classId, existing.id, input) : createAnnouncement(qc, classId, input)
    },
    onSuccess: (a) => {
      toast.push({
        kind: 'success',
        // A scheduled one saved for now (or whose date came) is published, as on create.
        message:
          existing && (existing.state === 'published' || a.state === 'scheduled')
            ? t('announcements.saved')
            : a.state === 'scheduled'
              ? t('announcements.scheduled', { date: fmt.dateTime(a.publish_at, 'short') })
              : t('announcements.published'),
      })
      onDone()
    },
    // The list may be stale (the sweeper published it, another tab deleted it).
    onError: () => void qc.invalidateQueries({ queryKey: announcementsKey(classId) }),
  })
  const ready = title.trim() !== '' && (published || when === 'now' || date !== '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }
  // The class's groups, and the announcement's own even if the list lacks it.
  const groupOptions = [
    { value: WHOLE, label: t('attendance.wholeClass') },
    ...(groups.data ?? []).map((g) => ({ value: g.id, label: groupLabel(g) })),
    ...(existing?.group && !(groups.data ?? []).some((g) => g.id === existing.group!.id) ? [{ value: existing.group.id, label: groupLabel(existing.group) }] : []),
  ]
  return (
    <form
      ref={formRef}
      data-testid="announcements-form"
      aria-labelledby="announcements-form-title"
      noValidate
      onSubmit={submit}
      className="flex flex-col gap-4 rounded-xl border border-border bg-canvas p-4"
    >
      <h3 data-testid="announcements-form-title" id="announcements-form-title" className="font-semibold">
        {existing ? t('announcements.editTitle') : t('announcements.new')}
      </h3>
      <Input
        testId="announcements-form-name"
        label={t('announcements.field.title')}
        dir="auto"
        value={title}
        maxLength={ANNOUNCEMENT_TITLE_MAX}
        required
        onChange={(e) => setTitle(e.target.value)}
      />
      <Suspense fallback={<SkeletonText testId="announcements-form-body-loading" lines={6} />}>
        <MarkdownEditor testId="announcements-form-body" label={t('announcements.field.body')} value={body} maxLength={ANNOUNCEMENT_BODY_MAX} rows={8} onChange={setBody} />
      </Suspense>
      <div data-testid="announcements-form-audience" className="grid gap-4 sm:grid-cols-3 sm:items-start">
        <Select
          testId="announcements-form-group"
          label={t('announcements.field.group')}
          value={group}
          disabled={published}
          options={groupOptions}
          onChange={(e) => setGroup(e.target.value)}
        />
        <Select
          testId="announcements-form-when"
          label={t('announcements.field.when')}
          value={published ? 'now' : when}
          disabled={published}
          options={[
            { value: 'now', label: t(published ? 'announcements.when.published' : 'announcements.when.now') },
            { value: 'scheduled', label: t('announcements.when.scheduled') },
          ]}
          onChange={(e) => setWhen(e.target.value as 'now' | 'scheduled')}
        />
        {!published && when === 'scheduled' && (
          <Input
            testId="announcements-form-date"
            label={t('announcements.field.date', { zone: tz })}
            type="datetime-local"
            value={date}
            required
            onChange={(e) => setDate(e.target.value)}
          />
        )}
      </div>
      {published && (
        <p data-testid="announcements-form-locked" className="text-sm text-fg-muted">
          {t('announcements.locked', { date: fmt.dateTime(existing.publish_at, 'short') })}
        </p>
      )}
      {save.isError && <FormError testId="announcements-form-error" message={t(errorMessageKey(save.error, ANNOUNCEMENT_ERRORS))} />}
      <div data-testid="announcements-form-actions" className="flex flex-wrap gap-2">
        <Button testId="announcements-form-submit" type="submit" disabled={!ready} loading={save.isPending}>
          {existing ? t('common.save') : when === 'scheduled' ? t('announcements.schedule') : t('announcements.publish')}
        </Button>
        <Button testId="announcements-form-cancel" variant="ghost" disabled={save.isPending} onClick={onDone}>
          {t('common.cancel')}
        </Button>
      </div>
    </form>
  )
}

/** "Supprimer l'annonce ?": gone for the students; a scheduled one is never published. */
function DeleteDialog({
  classId,
  announcement: a,
  onClose,
  onDeleted,
}: {
  classId: string
  announcement: Announcement | null
  onClose: () => void
  onDeleted: (a: Announcement) => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const remove = useMutation({
    mutationFn: (x: Announcement) => deleteAnnouncement(qc, classId, x.id),
    onSuccess: (_, x) => {
      toast.push({ kind: 'success', message: t('announcements.deleted') })
      remove.reset()
      onDeleted(x)
    },
    onError: () => void qc.invalidateQueries({ queryKey: announcementsKey(classId) }),
  })
  const close = () => {
    remove.reset()
    onClose()
  }
  return (
    <Modal
      testId="announcements-delete"
      open={a !== null}
      onClose={close}
      busy={remove.isPending}
      title={t('announcements.deleteTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="announcements-delete-cancel" variant="ghost" disabled={remove.isPending} onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="announcements-delete-confirm" variant="danger" loading={remove.isPending} onClick={() => a && remove.mutate(a)}>
            {t('common.delete')}
          </Button>
        </>
      }
    >
      {a && (
        <div data-testid="announcements-delete-content" className="flex flex-col gap-3 p-5">
          <p data-testid="announcements-delete-name" dir="auto" className="font-medium">
            {a.title}
          </p>
          <p data-testid="announcements-delete-text" className="text-sm text-fg-muted">
            {t(a.state === 'published' ? 'announcements.deleteBodyPublished' : 'announcements.deleteBodyScheduled')}
          </p>
          {remove.isError && <FormError testId="announcements-delete-error" message={t(errorMessageKey(remove.error, ANNOUNCEMENT_ERRORS))} />}
        </div>
      )}
    </Modal>
  )
}
