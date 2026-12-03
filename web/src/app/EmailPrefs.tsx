// The email preferences (M7-T01d2): one switch per category of the account
// (student: announcements, grades, absence, activity, join_decisions;
// professor: join_requests, absence, weekly_summary (UX12-T07s); the platform admin has
// none and sees nothing). Every one is off until turned on (M7-T01d3). The
// bell always gets everything; these only choose the emails. A student's
// email about a class also needs the class's switch (its teacher's, M7-T01d4).
// Spec: docs/specs/notifications.md (Email).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Switch } from '../ui/Switch'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { emailPrefsKey, emailPrefsQuery, setEmailPref, type EmailPref, type PrefCategory } from './notifications-api'

const LABELS: Record<PrefCategory, { label: MessageKey; hint: MessageKey }> = {
  announcements: { label: 'emailPrefs.announcements', hint: 'emailPrefs.announcementsHint' },
  grades: { label: 'emailPrefs.grades', hint: 'emailPrefs.gradesHint' },
  absence: { label: 'emailPrefs.absence', hint: 'emailPrefs.absenceHint' },
  activity: { label: 'emailPrefs.activity', hint: 'emailPrefs.activityHint' },
  join_decisions: { label: 'emailPrefs.joinDecisions', hint: 'emailPrefs.joinDecisionsHint' },
  join_requests: { label: 'emailPrefs.joinRequests', hint: 'emailPrefs.joinRequestsHint' },
  weekly_summary: { label: 'emailPrefs.weeklySummary', hint: 'emailPrefs.weeklySummaryHint' },
}

/**
 * The section on /account; read-only under impersonation (the server refuses
 * the write too). A student's hint says the class's teacher must allow an
 * email too (M7-T01d4).
 */
export function EmailPrefs({ readOnly, student = false }: { readOnly: boolean; student?: boolean }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const prefs = useQuery(emailPrefsQuery)
  // Only the latest change's answer is applied, so an older save's slower
  // answer never brings back an older switch (the M1-T07b lesson); once the
  // last one settles, the list is read again.
  const latest = useRef(0)
  const save = useMutation({
    mutationFn: ({ category, email }: { category: PrefCategory; email: boolean; seq: number }) => setEmailPref(category, email),
    onMutate: async ({ category, email }) => {
      await qc.cancelQueries({ queryKey: emailPrefsKey })
      qc.setQueryData<EmailPref[]>(emailPrefsKey, (old) => old?.map((p) => (p.category === category ? { ...p, email } : p)))
    },
    onSuccess: (data, { seq }) => {
      if (seq === latest.current) qc.setQueryData(emailPrefsKey, data)
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
    onSettled: (_d, err, { seq }) => {
      if (err || seq === latest.current) void qc.invalidateQueries({ queryKey: emailPrefsKey })
    },
  })

  if (prefs.isSuccess && prefs.data.length === 0) return null
  return (
    <section data-testid="account-email-prefs" className="scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5">
      <h2 data-testid="account-email-prefs-title" className="text-heading md:text-title-3">
        {t('emailPrefs.title')}
      </h2>
      <p data-testid="account-email-prefs-hint" className="mb-4 text-sm text-fg-muted">
        {readOnly ? t('emailPrefs.readOnly') : t(student ? 'emailPrefs.hintStudent' : 'emailPrefs.hint')}
      </p>
      {prefs.isPending ? (
        <SkeletonText testId="account-email-prefs-loading" lines={2} />
      ) : prefs.isError ? (
        <FormError testId="account-email-prefs-error" message={t(errorMessageKey(prefs.error))} />
      ) : (
        <ul data-testid="account-email-prefs-list" className="flex flex-col gap-4">
          {prefs.data.map((p) => {
            const l = LABELS[p.category]
            if (!l) return null
            return (
              <li data-testid={`account-email-pref-${p.category}-row`} key={p.category}>
                <Switch
                  testId={`account-email-pref-${p.category}`}
                  label={t(l.label)}
                  hint={t(l.hint)}
                  checked={p.email}
                  disabled={readOnly}
                  onChange={(e) => {
                    if (readOnly) return
                    latest.current += 1
                    save.mutate({ category: p.category, email: e.target.checked, seq: latest.current })
                  }}
                />
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
