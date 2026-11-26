// "Import from another class" on the TP tab (M4-T08): pick another of the
// professor's classes in this org, tick its labs, import. They come as
// drafts without dates, released marks, answers or grade; their files are
// shared, not duplicated. A live lab needs one of this class's planned or
// open sessions, picked here. Native selects and checkboxes:
// keyboard-accessible as they are.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { currentSessionsQuery } from '../workspace/attendance-api'
import { classesQuery } from '../workspace/classes-api'
import { importLabs, LAB_IMPORT_MAX, labsKey, labsQuery, sessionLabel } from '../workspace/labs-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_source: 'labs.import.error.source',
  invalid_items: 'labs.import.error.items',
  session_required: 'labs.import.error.session',
  invalid_session: 'labs.import.error.session',
  session_closed: 'labs.import.error.session',
  session_cancelled: 'labs.import.error.session',
  too_many: 'labs.import.error.tooMany',
  file_gone: 'labs.import.error.fileGone',
  not_found: 'labs.import.error.gone',
  class_read_only: 'class.error.readOnly',
}

const ID = 'labs-import'

export function ImportLabsDialog({ classId, open, onClose }: { classId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [source, setSource] = useState('')
  // The ticked labs, with the session of this class a live one goes to ('' none yet).
  const [picked, setPicked] = useState<Map<string, string>>(new Map())
  const classes = useInfiniteQuery({ ...classesQuery, enabled: open })
  // Every page: the select offers all the professor's other classes. A page
  // that fails stops the reading (the error is shown), it is not asked again.
  const { hasNextPage, isFetchingNextPage, isError: classesFailed, fetchNextPage } = classes
  useEffect(() => {
    if (open && hasNextPage && !isFetchingNextPage && !classesFailed) void fetchNextPage()
  }, [open, hasNextPage, isFetchingNextPage, classesFailed, fetchNextPage])
  const others = (classes.data?.pages.flatMap((p) => p.classes) ?? []).filter((c) => c.id !== classId)
  const labs = useQuery({ ...labsQuery(source), enabled: open && source !== '' })
  const list = labs.data ?? []
  // This class's planned and open sessions, for the live labs.
  const sessions = useQuery({ ...currentSessionsQuery(classId), enabled: open })
  const choices = (sessions.data ?? []).filter((s) => s.status === 'planned' || s.status === 'open')
  // The ticked labs still in the list: one that went meanwhile is not sent (nor counted).
  // A live lab's session counts only while it is still offered (one closed meanwhile is picked again).
  const offered = (v: string | undefined) => (v && choices.some((s) => s.id === v) ? v : null)
  const chosen = list.filter((l) => picked.has(l.id)).map((l) => ({ id: l.id, session_id: l.kind === 'live' ? offered(picked.get(l.id)) : null, live: l.kind === 'live' }))
  const missingSession = chosen.some((c) => c.live && !c.session_id)
  const run = useMutation({
    mutationFn: () => importLabs(qc, classId, source, chosen.map(({ id, session_id }) => ({ id, session_id }))),
    onSuccess: ({ copied }) => {
      toast.push({ kind: 'success', message: t('labs.import.done', { count: copied.labs }) })
      close()
    },
    // Either list may have changed meanwhile: show both as they are.
    onError: () => {
      void qc.invalidateQueries({ queryKey: labsKey(classId) })
      void qc.invalidateQueries({ queryKey: labsKey(source) })
      void sessions.refetch()
    },
  })
  function close() {
    setSource('')
    setPicked(new Map())
    run.reset()
    onClose()
  }
  const toggle = (id: string) =>
    setPicked((prev) => {
      const next = new Map(prev)
      if (next.has(id)) next.delete(id)
      else next.set(id, '')
      return next
    })
  const setSession = (id: string, session: string) => setPicked((prev) => new Map(prev).set(id, session))
  const tooMany = chosen.length > LAB_IMPORT_MAX
  return (
    <Modal
      testId={ID}
      open={open}
      onClose={close}
      busy={run.isPending}
      title={t('labs.import.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${ID}-cancel`} variant="ghost" disabled={run.isPending} onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${ID}-submit`} disabled={chosen.length === 0 || tooMany || missingSession} loading={run.isPending} onClick={() => run.mutate()}>
            {t('labs.import.submit')}
          </Button>
        </>
      }
    >
      <div data-testid={`${ID}-content`} className="flex flex-col gap-4">
        <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
          {t('labs.import.hint')}
        </p>
        {classes.isError ? (
          <FormError testId={`${ID}-classes-error`} message={t(errorMessageKey(classes.error))} />
        ) : classes.isPending || hasNextPage ? (
          <SkeletonText testId={`${ID}-classes-loading`} lines={1} />
        ) : others.length === 0 ? (
          <p data-testid={`${ID}-no-classes`} className="text-sm text-fg-muted">
            {t('labs.import.noClasses')}
          </p>
        ) : (
          <Select
            testId={`${ID}-source`}
            label={t('labs.import.source')}
            placeholder={t('labs.import.sourcePlaceholder')}
            value={source}
            disabled={run.isPending}
            options={others.map((c) => ({ value: c.id, label: `${c.title} · ${c.course_title} · ${c.semester_label}` }))}
            onChange={(e) => {
              setSource(e.target.value)
              setPicked(new Map())
              run.reset()
            }}
          />
        )}
        {source !== '' &&
          (labs.isPending ? (
            <SkeletonText testId={`${ID}-labs-loading`} lines={3} />
          ) : labs.isError ? (
            <FormError testId={`${ID}-labs-error`} message={t(errorMessageKey(labs.error))} />
          ) : list.length === 0 ? (
            <p data-testid={`${ID}-empty`} className="text-sm text-fg-muted">
              {t('labs.import.empty')}
            </p>
          ) : (
            <fieldset data-testid={`${ID}-labs`} className="flex flex-col gap-2" disabled={run.isPending}>
              <legend data-testid={`${ID}-legend`} className="mb-2 text-sm font-medium">
                {t('labs.import.pick')}
              </legend>
              <ul data-testid={`${ID}-list`} className="flex flex-col gap-3">
                {list.map((l) => {
                  const row = `${ID}-l-${l.id}`
                  return (
                    <li key={l.id} data-testid={`${row}-row`} className="flex flex-col gap-2">
                      <Checkbox
                        testId={row}
                        label={l.title}
                        hint={`${t(`labs.kind.${l.kind}`)} · ${t(`labs.state.${l.state}`)} · ${t('labs.exercisesCount', { count: l.exercises })}`}
                        checked={picked.has(l.id)}
                        onChange={() => toggle(l.id)}
                        dir="auto"
                      />
                      {l.kind === 'live' && picked.has(l.id) && sessions.isError && (
                        <div data-testid={`${row}-sessions-failed`} className="ms-7">
                          <FormError testId={`${row}-sessions-error`} message={t(errorMessageKey(sessions.error))} />
                        </div>
                      )}
                      {l.kind === 'live' && picked.has(l.id) && !sessions.isError && (
                        <div data-testid={`${row}-session-box`} className="ms-7">
                          <Select
                            testId={`${row}-session`}
                            label={t('labs.import.session')}
                            value={offered(picked.get(l.id)) ?? ''}
                            options={[
                              { value: '', label: choices.length ? t('labs.sessionPick') : t('labs.sessionNone') },
                              ...choices.map((s) => ({ value: s.id, label: sessionLabel(s, fmt, t('attendance.wholeClass')) })),
                            ]}
                            onChange={(e) => setSession(l.id, e.target.value)}
                          />
                        </div>
                      )}
                    </li>
                  )
                })}
              </ul>
            </fieldset>
          ))}
        {missingSession && (
          <p data-testid={`${ID}-needs-session`} className="text-sm text-fg-muted">
            {t('labs.import.needsSession')}
          </p>
        )}
        {tooMany && (
          <p data-testid={`${ID}-too-many`} role="alert" className="text-sm text-danger-fg">
            {t('labs.import.pickedTooMany', { count: chosen.length })}
          </p>
        )}
        {run.isError && <FormError testId={`${ID}-error`} message={t(errorMessageKey(run.error, ERRORS))} />}
      </div>
    </Modal>
  )
}
