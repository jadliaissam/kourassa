import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { MediaImage } from '../ui/MediaImage'
import { SkeletonText } from '../ui/Skeleton'
import { gridQuery } from '../workspace/attendance-api'
import { groupsQuery } from '../workspace/class-members-api'
import { classQuery } from '../workspace/classes-api'

// The printable sign-in sheet (M1-T19): the class (or a group), a blank date
// and room, and one line per active student with a signature box, for a
// session run on paper. Outside the workspace shell; the print stylesheet
// (Tailwind print: variants) hides the buttons and keeps black on white.
// The page follows the language (dir), so the Arabic sheet reads right to
// left.

const route = getRouteApi('/workspace/$orgId/classes/$classId/sheet')

export function SignInSheetPage() {
  const { t } = useI18n()
  const { orgId, classId } = route.useParams()
  const { group = '' } = route.useSearch()
  const cls = useQuery(classQuery(classId))
  const orgLogo = useQuery(meQuery).data?.active_org_logo_url
  const groups = useQuery(groupsQuery(classId)).data ?? []
  const grid = useQuery(gridQuery(classId, group))
  const g = groups.find((x) => x.id === group)
  const students = grid.data?.students ?? []
  return (
    <main data-testid="sheet" className="mx-auto flex min-h-dvh max-w-4xl flex-col gap-4 bg-canvas p-6 text-fg print:max-w-none print:bg-qr-light print:p-0 print:text-qr-dark">
      <div data-testid="sheet-actions" className="flex flex-wrap gap-2 print:hidden">
        <Button testId="sheet-print" onClick={() => window.print()}>
          {t('sheet.print')}
        </Button>
        <Link data-testid="sheet-back" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'attendance' }} className={buttonClasses('ghost', 'md')}>
          {t('projector.back')}
        </Link>
      </div>
      <header data-testid="sheet-head" className="flex flex-col gap-1 border-b-2 border-current pb-3">
        <MediaImage testId="sheet-org-logo" url={orgLogo} queryKey={meQuery.queryKey} className="mb-2 size-16" />
        <h1 data-testid="sheet-title" className="text-2xl font-semibold">
          {t('sheet.title')} — {cls.data?.title ?? ''}
        </h1>
        <p data-testid="sheet-group" className="text-base">
          {g ? `${t(`students.kind.${g.kind}`)} ${g.name}` : t('attendance.wholeClass')}
        </p>
        <p data-testid="sheet-fields" className="flex flex-wrap gap-x-10 gap-y-1 pt-2 text-sm">
          <span data-testid="sheet-date">{t('sheet.field', { label: t('sheet.date'), blank: '____________________' })}</span>
          <span data-testid="sheet-room">{t('sheet.field', { label: t('sheet.room'), blank: '____________' })}</span>
          <span data-testid="sheet-teacher">{t('sheet.field', { label: t('sheet.teacher'), blank: '____________________' })}</span>
        </p>
      </header>
      {grid.isPending ? (
        <SkeletonText testId="sheet-loading" lines={8} />
      ) : grid.isError ? (
        <FormError testId="sheet-error" message={t(errorMessageKey(grid.error))} />
      ) : (
        <table data-testid="sheet-table" className="w-full border-collapse text-sm">
          <thead data-testid="sheet-table-head">
            <tr data-testid="sheet-table-head-row">
              <th data-testid="sheet-th-n" scope="col" className="w-10 border border-current px-2 py-1.5 text-start">
                #
              </th>
              <th data-testid="sheet-th-name" scope="col" className="border border-current px-2 py-1.5 text-start">
                {t('grid.student')}
              </th>
              <th data-testid="sheet-th-signature" scope="col" className="w-1/3 border border-current px-2 py-1.5 text-start">
                {t('sheet.signature')}
              </th>
            </tr>
          </thead>
          <tbody data-testid="sheet-table-body">
            {students.map((s, i) => (
              <tr key={s.member_id} data-testid={`sheet-row-${s.member_id}`} className="break-inside-avoid">
                <td data-testid={`sheet-row-${s.member_id}-n`} className="border border-current px-2 py-2 tabular-nums">
                  {i + 1}
                </td>
                <td data-testid={`sheet-row-${s.member_id}-name`} className="border border-current px-2 py-2">
                  {s.name}
                </td>
                <td data-testid={`sheet-row-${s.member_id}-signature`} className="border border-current px-2 py-2" />
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p data-testid="sheet-count" className="text-xs">
        {t('sheet.count', { count: students.length })}
      </p>
    </main>
  )
}
