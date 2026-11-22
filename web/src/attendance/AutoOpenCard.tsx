import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { classError, setAttendanceAutoOpen, type SchoolClass } from '../workspace/classes-api'
import { useI18n } from '../i18n/i18n-context'
import { Card } from '../ui/Card'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'

/**
 * The class's "Ouverture automatique" switch (Presence). On: a planned session
 * opens by itself at its start. Closing at the end, with the students who did
 * not check in marked absent, is always on and is only said here.
 */
export function AutoOpenCard({ cls, orgId, readOnly }: { cls: SchoolClass; orgId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const toast = useToast()
  const queryClient = useQueryClient()
  const save = useMutation({
    mutationFn: (on: boolean) => setAttendanceAutoOpen(queryClient, cls.id, on),
    onError: (err) => toast.push({ kind: 'error', message: t(classError(err)!.key) }),
  })
  return (
    <Card testId="attendance-auto" as="section" aria-labelledby="attendance-auto-title" className="flex flex-col gap-1.5 md:p-4.5">
      <h2 id="attendance-auto-title" data-testid="attendance-auto-title" className="text-heading-lg text-fg">
        {t('attendance.auto.title')}
      </h2>
      <Switch
        testId="attendance-auto-open"
        label={t('attendance.auto.label')}
        hint={t('attendance.auto.hint')}
        checked={Boolean(cls.attendance_auto_open)}
        disabled={readOnly || save.isPending}
        onChange={(e) => save.mutate(e.target.checked)}
      />
      <p data-testid="attendance-auto-close" className="border-t border-divider pt-2.5 text-caption text-fg-muted">
        {t('attendance.auto.close')}
      </p>
      <p data-testid="attendance-auto-settings" className="text-caption text-fg-muted">
        {t('attendance.auto.settings')}{' '}
        <Link
          data-testid="attendance-auto-settings-link"
          to="/workspace/$orgId/classes/$classId"
          params={{ orgId, classId: cls.id }}
          search={{ tab: 'settings' }}
          className="font-semibold text-accent hover:text-accent-hover"
        >
          {t('attendance.auto.settingsLink')}
        </Link>
      </p>
    </Card>
  )
}
