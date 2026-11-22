// The course's content tab (UX6-T03, CourseContent): the outline on one side,
// the editor of the selected section or chapter on the other. The selection
// is local (the first one with content, until one is picked); a deleted
// selection falls back to that one. On a phone (UX6-T04, MCourseContent) the
// outline is a bottom sheet opened from a bar naming the current chapter.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { BottomSheet } from '../ui/BottomSheet'
import { Icon } from '../ui/Icon'
import { useIsPhone } from '../ui/useIsPhone'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { EmptyState } from '../ui/EmptyState'
import { useToast } from '../ui/toast-context'
import { useCourseAccess } from '../workspace/course-access'
import { deleteSection, sectionReleasesQuery, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'
import { CourseChapter } from './CourseChapter'
import { flattenOutline } from '../workspace/outline'
import { CourseOutline } from './CourseOutline'

export function CourseContent({ courseId }: { courseId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const { owner } = useCourseAccess(courseId)
  const outline = useQuery(sectionsQuery(courseId))
  const nodes = flattenOutline(outline.data ?? [])
  const [picked, setPicked] = useState<string | null>(null)
  const phone = useIsPhone()
  const [sheet, setSheet] = useState(false)
  const [deleting, setDeleting] = useState<Section | null>(null)
  const index = nodes.findIndex((n) => n.section.id === picked)
  const at = index >= 0 ? index : Math.max(0, nodes.findIndex((n) => n.section.items > 0))
  const node = nodes[at]
  const remove = useMutation({
    mutationFn: (s: Section) => deleteSection(qc, courseId, s.id),
    onSuccess: () => {
      setDeleting(null)
      setPicked(null)
      toast.push({ kind: 'success', message: t('outline.deleted') })
    },
    // Gone already (another tab) or failed: say so, and show the outline as it is.
    onError: () => void qc.invalidateQueries({ queryKey: sectionsKey(courseId) }),
  })
  // The classes whose students see (or will see) it: the confirmation names them.
  // Owner only: the classes are the owner's (an editor is told by a 409 when a class uses the content).
  const releasing = useQuery({ ...sectionReleasesQuery(courseId, deleting?.id ?? ''), enabled: owner && deleting !== null }).data ?? []
  const releasedIn = releasing.length > 0 ? ' ' + t('outline.deleteReleased', { classes: releasing.map((c) => `${c.title} (${c.org_name})`).join(', ') }) : ''
  return (
    <div data-testid="course-content" className="grid items-start gap-4 lg:grid-cols-[19rem_minmax(0,1fr)]">
      {phone ? (
        <>
          <button
            type="button"
            data-testid="course-outline-open"
            aria-label={t('courseContent.openOutline')}
            onClick={() => setSheet(true)}
            className="flex min-h-14 w-full items-center gap-3 rounded-2xl border border-border bg-surface px-4 py-2 text-start focus-visible:outline-2 focus-visible:outline-ring"
          >
            <Icon testId="course-outline-open-icon" name="list" size={18} className="shrink-0 text-fg-muted" />
            <span data-testid="course-outline-open-text" className="flex min-w-0 flex-1 flex-col">
              <span data-testid="course-outline-open-label" className="text-micro text-fg-muted">
                {t('courseContent.outline')}
                {nodes.length > 0 && ` · ${at + 1}/${nodes.length}`}
              </span>
              <span data-testid="course-outline-open-current" dir="auto" className="truncate text-body-sm font-semibold">
                {node?.section.title ?? t('courseContent.emptyTitle')}
              </span>
            </span>
            <Icon testId="course-outline-open-chevron" name="chevronDown" size={18} className="shrink-0 text-fg-muted" />
          </button>
          <BottomSheet testId="course-outline-sheet" open={sheet} onClose={() => setSheet(false)} title={t('courseContent.outline')} closeLabel={t('common.close')}>
            <CourseOutline
              bare
              courseId={courseId}
              selectedId={node?.section.id ?? null}
              onSelect={(id) => {
                setPicked(id)
                setSheet(false)
              }}
            />
          </BottomSheet>
        </>
      ) : (
        <CourseOutline courseId={courseId} selectedId={node?.section.id ?? null} onSelect={setPicked} />
      )}
      {node ? (
        <CourseChapter
          key={node.section.id}
          courseId={courseId}
          node={node}
          prev={nodes[at - 1]}
          next={nodes[at + 1]}
          onSelect={setPicked}
          onDelete={() => setDeleting(node.section)}
        />
      ) : (
        !outline.isPending && !outline.isError && <EmptyState testId="course-content-empty" icon="fileText" title={t('courseContent.emptyTitle')} description={t('outline.hint')} />
      )}
      <ConfirmModal
        testId="outline-delete"
        open={deleting !== null}
        title={deleting ? t(deleting.parent_id ? 'outline.deleteChapter' : 'outline.deleteSection', { title: deleting.title }) : ''}
        body={
          (deleting && !deleting.parent_id && (deleting.chapters?.length ?? 0) > 0 ? t('outline.deleteBodyChapters', { count: deleting.chapters!.length }) : t('outline.deleteBody')) +
          releasedIn +
          ' ' +
          t('outline.deleteUnlocks')
        }
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
        error={
          remove.isError
            ? t(
                errorMessageKey(remove.error, {
                  not_found: 'outline.error.gone',
                  used_by_classes: 'outline.error.usedByClasses',
                }),
              )
            : undefined
        }
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </div>
  )
}
