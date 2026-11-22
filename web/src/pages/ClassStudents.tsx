import { lazy, Suspense } from 'react'
import { SkeletonText } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { StudentsDesktop } from './StudentsDesktop'

// The class page's Students tab (M1-T03, redesigned in UX4): the table from
// 768 px (UX4-T02), the phone list below it (UX4-T07). The phone screens are
// their own chunk: the app shell never carries them.
const StudentsPhone = lazy(() => import('./StudentsPhone').then((m) => ({ default: m.StudentsPhone })))

export function StudentsTab({ classId }: { classId: string }) {
  const phone = useIsPhone()
  return phone ? (
    <Suspense fallback={<SkeletonText testId="students-loading" lines={4} />}>
      <StudentsPhone classId={classId} />
    </Suspense>
  ) : (
    <StudentsDesktop classId={classId} />
  )
}
