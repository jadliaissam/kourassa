// A page item's editor (M2-T03): its title and its Markdown (the lazy editor
// with the live preview). Owner rule: after an edit, the item's page (this
// one). A link is edited in the outline; here it is shown as a link.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Breadcrumb } from '../ui/Breadcrumb'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { VideoEmbed } from '../ui/VideoEmbed'
import { useToast } from '../ui/toast-context'
import { useCourseAccess } from '../workspace/course-access'
import { ITEM_ERRORS, itemQuery, PAGE_MAX, updateItem, uploadCourseFile, type Item } from '../workspace/items-api'
import { courseQuery } from '../workspace/courses-api'
import { flattenOutline } from '../workspace/outline'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { sectionsQuery } from '../workspace/sections-api'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))
const route = getRouteApi('/workspace/$orgId/courses/$courseId/items/$itemId')

export function CourseItemPage() {
  const { t } = useI18n()
  const { orgId, courseId, itemId } = route.useParams()
  const navigate = useNavigate()
  const item = useQuery(itemQuery(courseId, itemId))
  const course = useQuery(courseQuery(courseId)).data
  const outline = useQuery(sectionsQuery(courseId)).data
  // Where the item sits (UX6-T08): Course > Section (> Chapter) > Item.
  const node = flattenOutline(outline ?? []).find((n) => n.section.id === item.data?.section_id)
  const base = `/workspace/${encodeURIComponent(orgId)}/courses`
  const sectionHref = (id: string) => `${base}/${encodeURIComponent(courseId)}/sections/${encodeURIComponent(id)}`
  const crumbs = [
    { id: 'courses', label: t('workspace.courses.title'), href: base },
    ...(course ? [{ id: 'course', label: course.title, href: `${base}/${encodeURIComponent(courseId)}` }] : []),
    ...(node?.parent ? [{ id: 'section', label: node.parent.title, href: sectionHref(node.parent.id) }] : []),
    ...(node ? [{ id: 'chapter', label: node.section.title, href: sectionHref(node.section.id) }] : []),
    ...(item.data ? [{ id: 'item', label: item.data.title }] : []),
  ]
  return (
    <ProfessorShell orgId={orgId} active="courses">
      <Breadcrumb
        testId="item-crumbs"
        label={t('course.breadcrumb')}
        items={crumbs}
        className="mb-3"
        onNavigate={(c) => {
          if (c.id === 'courses') void navigate({ to: '/workspace/$orgId/courses', params: { orgId } })
          else if (c.id === 'course') void navigate({ to: '/workspace/$orgId/courses/$courseId', params: { orgId, courseId } })
          else if (c.id === 'section' && node?.parent) void navigate({ to: '/workspace/$orgId/courses/$courseId/sections/$sectionId', params: { orgId, courseId, sectionId: node.parent.id } })
          else if (node) void navigate({ to: '/workspace/$orgId/courses/$courseId/sections/$sectionId', params: { orgId, courseId, sectionId: node.section.id } })
        }}
      />
      <BackLink testId="item-back" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }}>
        {t('items.backToCourse')}
      </BackLink>
      {item.isPending ? (
        <SkeletonText testId="item-loading" lines={6} />
      ) : item.isError ? (
        isApiError(item.error) && item.error.status === 404 ? (
          <EmptyState testId="item-missing" icon="fileText" title={t('items.missing')} />
        ) : (
          <FormError testId="item-error" message={t(errorMessageKey(item.error))} />
        )
      ) : item.data.kind === 'page' ? (
        <PageEditor key={item.data.id} courseId={courseId} item={item.data} />
      ) : item.data.kind === 'video' && item.data.url ? (
        <>
          <PageHeader testId="item-header" title={item.data.title} description={t('items.videoKind')} />
          <VideoEmbed testId="item-video" src={item.data.url} title={item.data.title} className="max-w-3xl" />
        </>
      ) : (
        <>
          <PageHeader testId="item-header" title={item.data.title} />
          <a data-testid="item-link" href={item.data.url ?? undefined} target="_blank" rel="noopener noreferrer" dir="ltr" className="text-accent hover:underline">
            {item.data.url}
          </a>
        </>
      )}
    </ProfessorShell>
  )
}

function PageEditor({ courseId, item }: { courseId: string; item: Item }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  // A `read` or `copy` collaborator reads the page; an `edit` one writes the text (uploads are the owner's).
  const { owner, canEdit } = useCourseAccess(courseId)
  const [title, setTitle] = useState(item.title)
  const [body, setBody] = useState(item.body_md ?? '')
  const dirty = title !== item.title || body !== (item.body_md ?? '')
  const save = useMutation({
    mutationFn: () => updateItem(qc, courseId, item, { title, body_md: body }),
    onSuccess: (saved) => {
      setTitle(saved.title)
      setBody(saved.body_md ?? '')
      toast.push({ kind: 'success', message: t('items.saved') })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && !save.isPending) save.mutate()
  }
  if (!canEdit)
    return (
      <>
        <PageHeader testId="item-header" title={item.title} description={t('items.pageKind')} />
        <article data-testid="item-readonly" className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
          <Suspense fallback={<SkeletonText testId="item-readonly-loading" lines={8} />}>
            <Markdown testId="item-rendered" source={item.body_md ?? ''} />
          </Suspense>
        </article>
      </>
    )
  return (
    <>
      <PageHeader testId="item-header" title={item.title} description={t('items.pageKind')} />
      <form data-testid="item-form" onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <Input testId="item-title" label={t('items.pageTitle')} value={title} maxLength={200} required onChange={(e) => setTitle(e.target.value)} />
        <Suspense fallback={<SkeletonText testId="item-editor-loading" lines={8} />}>
          <MarkdownEditor
            testId="item-body"
            layout="stacked"
            label={t('items.body')}
            value={body}
            maxLength={PAGE_MAX}
            onChange={setBody}
            onImage={owner ? async (file) => (await uploadCourseFile(courseId, file, true)).url : undefined}
            imageError={(err) => t(errorMessageKey(err, ITEM_ERRORS))}
          />
        </Suspense>
        {save.isError && <FormError testId="item-save-error" message={t(errorMessageKey(save.error, ITEM_ERRORS))} />}
        <div data-testid="item-actions" className="flex justify-end gap-2">
          <Button
            testId="item-reset"
            variant="ghost"
            disabled={!dirty || save.isPending}
            onClick={() => {
              setTitle(item.title)
              setBody(item.body_md ?? '')
            }}
          >
            {t('common.cancel')}
          </Button>
          <Button testId="item-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
    </>
  )
}
