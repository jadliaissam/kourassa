// The professor's switches for the notification emails to the class's
// students (M7-T01d4; ROADMAP §2.9 rule 12): one per student category, all
// off by default. A student is emailed about a class event only when the
// class's switch and the student's own (their "Me" page) are on. The bell
// is unchanged. Read-only on an archived class and under impersonation (the
// server refuses both too). Spec: docs/specs/notifications.md (Email).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Input } from '../ui/Input'
import { useToast } from '../ui/toast-context'
import {
  ABSENCE_LIMIT_MAX,
  ABSENCE_LIMIT_MIN,
  CLASS_EMAIL_CATEGORIES,
  classKeys,
  setAbsenceLimit,
  setClassEmail,
  type ClassEmailCategory,
  type SchoolClass,
} from '../workspace/classes-api'

const LABELS: Record<ClassEmailCategory, { label: MessageKey; hint: MessageKey }> = {
  announcements: { label: 'classEmail.announcements', hint: 'classEmail.announcementsHint' },
  grades: { label: 'classEmail.grades', hint: 'classEmail.gradesHint' },
  absence: { label: 'classEmail.absence', hint: 'classEmail.absenceHint' },
  activity: { label: 'classEmail.activity', hint: 'classEmail.activityHint' },
  join_decisions: { label: 'classEmail.joinDecisions', hint: 'classEmail.joinDecisionsHint' },
}

const testIdOf = (c: ClassEmailCategory) => `class-email-${c}`

export function ClassEmailSettings({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery(meQuery).data?.impersonator_id)
  const readOnly = impersonating || cls.archived_at !== null
  const key = classKeys.detail(cls.id)
  // Only the latest change's answer is applied, so an older save's slower
  // answer never brings back an older switch; once the last one settles,
  // the class is read again.
  const latest = useRef(0)
  const save = useMutation({
    mutationFn: ({ category, on }: { category: ClassEmailCategory; on: boolean; seq: number }) => setClassEmail(cls.id, { [category]: on }),
    onMutate: async ({ category, on }) => {
      await qc.cancelQueries({ queryKey: key })
      qc.setQueryData<SchoolClass>(key, (old) => (old ? { ...old, email: { ...old.email, [category]: on } } : old))
    },
    onSuccess: (data, { seq }) => {
      if (seq === latest.current) qc.setQueryData(key, data)
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
    onSettled: (_d, err, { seq }) => {
      if (err || seq === latest.current) void qc.invalidateQueries({ queryKey: key })
    },
  })

  return (
    <section data-testid="class-email" aria-labelledby="class-email-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 id="class-email-title" data-testid="class-email-title" className="text-base font-semibold">
        {t('classEmail.title')}
      </h2>
      <p data-testid="class-email-hint" className="text-sm text-fg-muted">
        {readOnly ? t('classEmail.readOnly') : t('classEmail.hint')}
      </p>
      <ul data-testid="class-email-list" className="flex flex-col gap-4">
        {CLASS_EMAIL_CATEGORIES.map((c) => (
          <li data-testid={`${testIdOf(c)}-row`} key={c}>
            <Checkbox
              testId={testIdOf(c)}
              role="switch"
              label={t(LABELS[c].label)}
              hint={t(LABELS[c].hint)}
              checked={cls.email?.[c] ?? false}
              disabled={readOnly}
              onChange={(e) => {
                if (readOnly) return
                latest.current += 1
                save.mutate({ category: c, on: e.target.checked, seq: latest.current })
              }}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Arabic-Indic (٠–٩) and Eastern Arabic-Indic (۰–۹) digits as Latin ones. */
const latinDigits = (v: string) => v.replace(/[\u0660-\u0669\u06F0-\u06F9]/g, (d) => String(d.charCodeAt(0) & 0xf))

/** The draft's limit: null when empty (off), NaN when not a whole number in range. */
function parseLimit(draft: string): number | null {
  const v = latinDigits(draft.trim())
  if (v === '') return null
  if (!/^\d+$/.test(v)) return Number.NaN
  const n = Number(v)
  return n >= ABSENCE_LIMIT_MIN && n <= ABSENCE_LIMIT_MAX ? n : Number.NaN
}

const LIMIT_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_absence_limit: 'classEmail.error.absenceLimit',
  class_read_only: 'class.error.readOnly',
}

/**
 * The class's absence limit (M7-T07): unexcused absences after which the
 * student and the professor are told; empty is off (the default). The
 * student is warned one absence before (none when the limit is 1). Saved on
 * the email-settings route; read-only like the switches. Spec:
 * docs/specs/attendance.md "Absence alerts (M7-T07)".
 */
export function ClassAbsenceLimit({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery(meQuery).data?.impersonator_id)
  const readOnly = impersonating || cls.archived_at !== null
  const current = cls.absence_limit ?? null
  // null: not edited, the field shows the class's value.
  const [draft, setDraft] = useState<string | null>(null)
  const [error, setError] = useState<MessageKey | null>(null)
  // A read-only class (archived, or found so by a refused save) shows the saved value, never a draft.
  const value = readOnly || draft === null ? (current === null ? '' : String(current)) : draft
  const parsed = parseLimit(value)
  const dirty = !readOnly && draft !== null && parsed !== current
  const save = useMutation({
    mutationFn: (limit: number | null) => setAbsenceLimit(qc, cls.id, limit),
    onSuccess: (data) => {
      setDraft(null)
      toast.push({ kind: 'success', message: t(data.absence_limit === null ? 'classEmail.absenceLimitOffSaved' : 'classEmail.absenceLimitSaved') })
    },
    onError: (err) => setError(errorMessageKey(err, LIMIT_ERRORS)),
    onSettled: (_d, err) => {
      if (isApiError(err) && err.code === 'class_read_only') void qc.invalidateQueries({ queryKey: classKeys.detail(cls.id) })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (readOnly || !dirty) return
    if (Number.isNaN(parsed)) {
      setError('classEmail.error.absenceLimit')
      return
    }
    setError(null)
    save.mutate(parsed)
  }
  // What the saved limit does, in a sentence.
  const effect =
    current === null
      ? t('classEmail.absenceLimitOff')
      : current === 1
        ? t('classEmail.absenceLimitOne')
        : t('classEmail.absenceLimitOn', { warning: current - 1, limit: current })
  return (
    <section
      data-testid="class-absence-limit"
      aria-labelledby="class-absence-limit-title"
      className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6"
    >
      <h2 id="class-absence-limit-title" data-testid="class-absence-limit-title" className="text-base font-semibold">
        {t('classEmail.absenceLimitTitle')}
      </h2>
      <p data-testid="class-absence-limit-intro" className="text-sm text-fg-muted">
        {readOnly ? t('classEmail.absenceLimitReadOnly') : t('classEmail.absenceLimitIntro')}
      </p>
      <p data-testid="class-absence-limit-state" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm">
        {effect}
      </p>
      <form data-testid="class-absence-limit-form" onSubmit={submit} noValidate className="flex flex-col items-start gap-3">
        <div data-testid="class-absence-limit-input-wrap" className="w-full max-w-xs">
          <Input
            testId="class-absence-limit-input"
            label={t('classEmail.absenceLimit')}
            hint={t('classEmail.absenceLimitHint')}
            error={error ? t(error) : undefined}
            // Text, not number: an unparseable number reads as "" in the
            // browser (which would save as off), and Arabic-Indic digits are typed here.
            type="text"
            inputMode="numeric"
            autoComplete="off"
            value={value}
            disabled={readOnly}
            onChange={(e) => {
              setDraft(e.target.value)
              setError(null)
            }}
          />
        </div>
        {!readOnly && (
          <Button testId="class-absence-limit-save" type="submit" variant="secondary" disabled={!dirty} loading={save.isPending}>
            {t('classEmail.absenceLimitSave')}
          </Button>
        )}
      </form>
    </section>
  )
}
