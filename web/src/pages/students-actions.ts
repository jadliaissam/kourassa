import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { classChatQuery } from '../app/chat-api'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { useToast } from '../ui/toast-context'
import type { BulkMessageResult, ClassGroup, GroupKind } from '../workspace/class-members-api'
import { awardPoints, messageStudents, moveStudents, muteStudents, type StudentRow } from '../workspace/students-api'
import { useRiskWritable } from './risk-hooks'

// The bulk actions of the Students list, shared by the desktop table
// (StudentsDesktop) and the phone list (StudentsPhone): one open dialog at a
// time, one request per action, the lists read again on the server's answer.

export type DialogKind = 'move' | 'points' | 'message' | 'remove' | 'mute'
/** An open dialog; `key` is the idempotency key of its action, made once when it opens (a retry or a double click reuses it). */
export type StudentDialog = { kind: DialogKind; ids: string[]; key: string; fromBar: boolean } | null
export const openDialog = (kind: DialogKind, ids: string[], fromBar = false): StudentDialog => ({ kind, ids, key: crypto.randomUUID(), fromBar })

/** The refusals of the bulk requests, in words of this screen. */
const BULK_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_members: 'students.error.invalidMembers',
  no_recipients: 'students.error.noRecipients',
  class_read_only: 'students.error.readOnly',
  invalid_group: 'students.error.invalidGroup',
  chat_disabled: 'students.error.dmDisabled',
  invalid_note: 'students.error.note',
  invalid_tag: 'students.error.points',
  invalid_value: 'students.error.points',
}

export function bulkErrorText(t: TranslateFn, err: unknown): string {
  if (isApiError(err) && err.code === 'rate_limited') return t('chat.error.rateLimited', { seconds: err.retryAfter ?? 10 })
  return t(errorMessageKey(err, BULK_ERRORS))
}

export function useStudentActions(classId: string, rows: StudentRow[], setSelected: Dispatch<SetStateAction<Set<string>>>, onRemoved?: () => void) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [dialog, setDialog] = useState<StudentDialog>(null)
  const [live, setLive] = useState('')
  const [messageResult, setMessageResult] = useState<(BulkMessageResult & { names: Map<string, string> }) | null>(null)
  // Every student name seen so far, by id: the selection may hold students that are not on the page, and a result names them.
  const seen = useRef(new Map<string, string>())
  useEffect(() => {
    for (const r of rows) seen.current.set(r.id, r.display_name)
  }, [rows])

  // Writes are off on an archived class and under impersonation; the mute also needs the class channel writable.
  const writable = useRiskWritable(classId)
  const chat = useQuery(classChatQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const canMute = writable && chat.data?.read_only === ''

  const announce = (kind: 'success' | 'error', message: string) => {
    toast.push({ kind, message })
    setLive(message)
  }
  /** The students an action reached leave the selection: the whole selection after a bar action, only the row's own id after a removal. */
  const settle = (ids: string[]) =>
    setSelected((cur) => {
      const next = new Set(cur)
      for (const id of ids) next.delete(id)
      return next
    })
  /** Runs one bulk action and settles on the bulk response. A refusal says why and leaves the dialog open (its key is kept: a resend is the same action). */
  const run = useMutation({
    mutationFn: ({ job }: { job: () => Promise<unknown>; ok: (r: never) => string }) => job(),
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  const exec = <R,>(job: () => Promise<R>, ok: (r: R) => string, scope: { ids: string[]; clear: boolean; removal?: boolean }) =>
    run.mutate(
      { job, ok: ok as (r: never) => string },
      {
        onSuccess: (r) => {
          announce('success', ok(r as R))
          if (scope.clear) settle(scope.ids)
          setDialog(null)
          if (scope.removal) onRemoved?.()
        },
      },
    )
  const inDialog = (d: NonNullable<StudentDialog>) => ({ ids: d.ids, clear: d.fromBar || d.kind === 'remove', removal: d.kind === 'remove' })
  const move = (ids: string[], to: { group: ClassGroup } | { leave: GroupKind }, scope: { ids: string[]; clear: boolean }) =>
    exec(
      () => moveStudents(queryClient, classId, ids, to),
      (n) => t('students.moved', { count: n }),
      scope,
    )
  const muteOne = useMutation({
    mutationFn: ({ row, muted }: { row: StudentRow; muted: boolean }) => muteStudents(queryClient, classId, [row.id], muted),
    onSuccess: (_n, { row, muted }) => announce('success', t(muted ? 'chat.mute.done' : 'chat.mute.undone', { name: row.display_name })),
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  /** One +1 point at once (the phone sheet's tile); the key is per tap. */
  const plusOne = useMutation({
    mutationFn: ({ row }: { row: StudentRow }) => awardPoints(queryClient, classId, [row.id], 1, '', crypto.randomUUID()),
    onSuccess: (n) => announce('success', t('students.bulk.pointsDone', { count: n })),
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  const send = useMutation({
    mutationFn: ({ ids, body, key }: { ids: string[]; body: string; key: string }) => messageStudents(queryClient, classId, ids, body, key),
    onSuccess: (r, { ids }) => {
      if (dialog?.fromBar) settle(ids)
      if (r.skipped.length === 0) {
        announce('success', t('students.bulk.messaged', { count: r.sent + r.already }))
        setDialog(null)
      } else {
        setMessageResult({ ...r, names: new Map(seen.current) })
        setLive(t('students.bulk.messageResult', { sent: t('students.bulk.sent', { count: r.sent + r.already }), skipped: t('students.bulk.skipped', { count: r.skipped.length }) }))
      }
    },
    onError: (err) => announce('error', bulkErrorText(t, err)),
  })
  const dmOff = chat.data
    ? !chat.data.dm_enabled
      ? t('chat.dm.offNotice')
      : chat.data.read_only === 'class_archived'
        ? t('chat.readOnly.archived')
        : chat.data.read_only !== ''
          ? t('chat.readOnly.class')
          : impersonating
            ? t('chat.readOnly.impersonation')
            : null
    : null
  return { dialog, setDialog, live, announce, writable, canMute, run, exec, inDialog, move, muteOne, plusOne, send, dmOff, messageResult, setMessageResult }
}

export type StudentActions = ReturnType<typeof useStudentActions>

const AVERAGE_KEY = 'kourassa.students.average'

/** Whether the list shows its average: a per-browser choice, off until turned on (storage may be blocked). */
export function readAverage(): boolean {
  try {
    return localStorage.getItem(AVERAGE_KEY) === '1'
  } catch {
    return false
  }
}

export function writeAverage(on: boolean) {
  try {
    localStorage.setItem(AVERAGE_KEY, on ? '1' : '0')
  } catch {
    // storage blocked: the choice lasts for this visit
  }
}

export const ATTENDANCE_LOW = 70
export const attendanceTone = (pct: number): 'danger' | 'warning' | 'success' => (pct < ATTENDANCE_LOW ? 'danger' : pct < 80 ? 'warning' : 'success')
