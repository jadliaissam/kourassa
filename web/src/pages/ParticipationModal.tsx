import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { addMark, deleteMark, marksQuery, MINUS_TAGS, NOTE_MAX, PLUS_TAGS, type Mark, type Tag } from '../workspace/participation-api'

// A student's participation (M1-T16), from the live roster: one tap gives a
// +1 or −1 (bare or with a quick tag, and the note if one is typed), the
// toast offers "Annuler"; below, the student's marks in this class with
// delete. Professor-only. Spec: docs/specs/participation.md.

const ERRORS: Record<string, MessageKey> = {
  invalid_member: 'participation.error.member',
  invalid_note: 'participation.error.note',
  class_read_only: 'class.error.readOnly',
}

/** Mounted with the page and opened for a student (null: closed), so the browser gives the focus back to the row on close. */
export function ParticipationModal({
  classId,
  sessionId,
  member,
  onClose,
}: {
  classId: string
  sessionId?: string
  member: { id: string; name: string } | null
  onClose: () => void
}) {
  const { t } = useI18n()
  return (
    <Modal testId="participation" open={member !== null} onClose={onClose} title={member ? t('participation.title', { name: member.name }) : ''} closeLabel={t('common.close')}>
      {member && <ParticipationBody key={member.id} classId={classId} sessionId={sessionId} member={member} onClose={onClose} />}
    </Modal>
  )
}

/** A mark as written, kept left to right in Arabic too ("+1", not "1+"). */
const markText = (value: 1 | -1) => (value === 1 ? '+1' : '−1')

function ParticipationBody({
  classId,
  sessionId,
  member,
  onClose,
}: {
  classId: string
  sessionId?: string
  member: { id: string; name: string }
  onClose: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState('')
  const marks = useQuery(marksQuery(classId, member.id))
  const tagLabel = (tag: Tag) => t(`participation.tag.${tag}`)
  const add = useMutation({
    mutationFn: ({ value, tag }: { value: 1 | -1; tag?: Tag }) =>
      addMark(qc, classId, { member_id: member.id, value, tag, note: note.trim() || undefined, session_id: sessionId }),
    onSuccess: (m) => {
      onClose()
      toast.push({
        kind: 'success',
        // U+2066…U+2069 keep the mark left to right inside an Arabic sentence.
        message: t('participation.added', { mark: `\u2066${markText(m.value)}\u2069`, name: member.name, tag: m.tag ? ` · ${tagLabel(m.tag)}` : '' }),
        action: {
          label: t('participation.undo'),
          onClick: () =>
            void deleteMark(qc, classId, m.id).then(
              () => toast.push({ kind: 'info', message: t('participation.undone') }),
              // Already deleted (from the history, another screen): undone all the same.
              (err: unknown) =>
                isApiError(err) && err.status === 404
                  ? toast.push({ kind: 'info', message: t('participation.undone') })
                  : toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
            ),
        },
      })
    },
  })
  const remove = useMutation({
    mutationFn: (id: string) => deleteMark(qc, classId, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('participation.deleted') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const err = add.error ? ((isApiError(add.error) && ERRORS[add.error.code]) || errorMessageKey(add.error)) : null
  const busy = add.isPending

  const group = (value: 1 | -1, tags: readonly Tag[]) => {
    const sign = value === 1 ? 'plus' : 'minus'
    return (
      <div data-testid={`participation-${sign}`} className="flex flex-col gap-2">
        <Button testId={`participation-${sign}-bare`} variant={value === 1 ? 'primary' : 'danger'} disabled={busy} onClick={() => add.mutate({ value })}>
          <bdi data-testid={`participation-${sign}-bare-text`} dir="ltr">
            {markText(value)}
          </bdi>
        </Button>
        <div data-testid={`participation-${sign}-tags`} className="flex flex-wrap gap-1.5">
          {tags.map((tag) => (
            <Button key={tag} testId={`participation-${sign}-tag-${tag}`} size="sm" variant="secondary" disabled={busy} onClick={() => add.mutate({ value, tag })}>
              <bdi data-testid={`participation-${sign}-tag-${tag}-sign`} dir="ltr">
                {value === 1 ? '+' : '−'}
              </bdi>{' '}
              {tagLabel(tag)}
            </Button>
          ))}
        </div>
      </div>
    )
  }

  return (
      <div data-testid="participation-content" className="flex flex-col gap-4">
        <div data-testid="participation-actions" className="grid gap-4 sm:grid-cols-2">
          {group(1, PLUS_TAGS)}
          {group(-1, MINUS_TAGS)}
        </div>
        <Textarea
          testId="participation-note"
          label={t('participation.note')}
          hint={t('participation.noteHint', { max: NOTE_MAX })}
          maxLength={NOTE_MAX}
          rows={2}
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
        {err && <FormError testId="participation-error" message={t(err)} />}
        <section data-testid="participation-history" aria-labelledby="participation-history-title">
          <h3 data-testid="participation-history-title" id="participation-history-title" className="mb-2 text-sm font-semibold">
            {t('participation.history')}
          </h3>
          {marks.isPending ? (
            <SkeletonText testId="participation-history-loading" lines={2} />
          ) : marks.isError ? (
            <FormError testId="participation-history-error" message={t(errorMessageKey(marks.error))} />
          ) : marks.data.length === 0 ? (
            <p data-testid="participation-history-empty" className="text-sm text-fg-muted">
              {t('participation.none')}
            </p>
          ) : (
            <ul data-testid="participation-history-list" className="flex flex-col divide-y divide-border">
              {marks.data.map((m: Mark) => (
                <li key={m.id} data-testid={`participation-mark-${m.id}`} className="flex items-start justify-between gap-3 py-2">
                  <div data-testid={`participation-mark-${m.id}-text`} className="min-w-0 text-sm">
                    <Badge testId={`participation-mark-${m.id}-value`} tone={m.value === 1 ? 'success' : 'danger'}>
                      <bdi data-testid={`participation-mark-${m.id}-value-text`} dir="ltr">
                        {markText(m.value)}
                      </bdi>
                      {m.tag && ` · ${tagLabel(m.tag)}`}
                    </Badge>
                    <span data-testid={`participation-mark-${m.id}-when`} className="ms-2 text-fg-muted">
                      {fmt.dateTime(m.created_at)}
                    </span>
                    {m.note && (
                      <p data-testid={`participation-mark-${m.id}-note`} className="mt-1 break-words">
                        {m.note}
                      </p>
                    )}
                  </div>
                  <Button
                    testId={`participation-mark-${m.id}-delete`}
                    variant="ghost"
                    size="icon"
                    aria-label={t('participation.delete')}
                    loading={remove.isPending && remove.variables === m.id}
                    onClick={() => remove.mutate(m.id)}
                  >
                    <Icon testId={`participation-mark-${m.id}-delete-icon`} name="close" className="size-4" />
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
  )
}
