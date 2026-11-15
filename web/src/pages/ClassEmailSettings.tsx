// The professor's switches for the notification emails to the class's
// students (M7-T01d4; ROADMAP §2.9 rule 12): one per student category, all
// off by default. A student is emailed about a class event only when the
// class's switch and the student's own (their "Me" page) are on. The bell
// is unchanged. Read-only on an archived class and under impersonation (the
// server refuses both too). Spec: docs/specs/notifications.md (Email).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Checkbox } from '../ui/Checkbox'
import { useToast } from '../ui/toast-context'
import { CLASS_EMAIL_CATEGORIES, classKeys, setClassEmail, type ClassEmailCategory, type SchoolClass } from '../workspace/classes-api'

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
        {impersonating ? t('classEmail.readOnly') : t('classEmail.hint')}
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
