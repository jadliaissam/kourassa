// A quiz's builder (M3-T05, redesigned in UX8-T03; docs/specs/quizzes.md): the
// title edited in place, the state line, the student preview and the publish
// dialog; the questions picked from the bank of the class's course (QuizQuestions),
// and beside them "Avant de publier", the settings summary, the correction and
// the extra time per student (QuizAside). What attempts rest on is locked once
// the quiz opens; what students see after the publication (M5-T06) changes in
// any state. A phone shows the same sections as tabs under an app header.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useCallback, useState, type ReactNode } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Menu, MenuItem } from '../ui/Menu'
import { MobileAppHeader } from '../ui/MobileAppHeader'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { StickyActionBar } from '../ui/StickyActionBar'
import { Tabs } from '../ui/Tabs'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { classQuery } from '../workspace/classes-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { layoutOf } from '../workspace/quiz-layout'
import { settingsOf } from '../workspace/quiz-settings'
import { deleteQuiz, QUIZ_ERRORS, quizQuery, saveSettings, STATE_TONE, transition, type Quiz } from '../workspace/quizzes-api'
import { QuizChecklist, QuizExtensions, QuizReview, QuizSettingsSummary } from './QuizAside'
import { QuizPreviewDialog, type PreviewEntry } from './QuizPreviewDialog'
import { QuizProgress } from './QuizProgress'
import { QuizQuestions } from './QuizQuestions'
import { QuizSettingsForm } from './QuizSettingsForm'

const route = getRouteApi('/workspace/$orgId/classes/$classId/quizzes/$quizId')

type PhoneTab = 'questions' | 'settings' | 'review' | 'extra'

export function QuizPage() {
  const { t } = useI18n()
  const { orgId, classId, quizId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const quiz = useQuery(quizQuery(classId, quizId))
  const phone = useIsPhone()
  const back = (
    <BackLink
      testId="quiz-back"
      to="/workspace/$orgId/classes/$classId"
      params={{ orgId, classId }}
      search={{ tab: 'quizzes' }}
    >
      {cls.data ? t('qbuild.backTo', { course: cls.data.course_title, class: cls.data.title }) : t('quizzes.back')}
    </BackLink>
  )
  return (
    <ProfessorShell orgId={orgId} active="classes">
      {quiz.isPending || cls.isPending ? (
        <>
          {back}
          <SkeletonText testId="quiz-loading" lines={6} />
        </>
      ) : quiz.isError || cls.isError ? (
        <>
          {back}
          {isApiError(quiz.error) && quiz.error.status === 404 ? (
            <EmptyState testId="quiz-missing" icon="inbox" title={t('quizzes.missing')} />
          ) : (
            <FormError testId="quiz-error" message={t(errorMessageKey(quiz.error ?? cls.error, QUIZ_ERRORS))} />
          )}
        </>
      ) : (
        <Builder key={quiz.data.id} classId={classId} courseId={cls.data.course_id} backLink={back} quiz={quiz.data} readOnly={cls.data.archived_at !== null} phone={phone} />
      )}
    </ProfessorShell>
  )
}

/** The title edited in place: saved when the field loses the focus or on Enter, with the stored settings as they are. */
function useTitle(classId: string, quiz: Quiz) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const tz = useTimeZone()
  const [text, setText] = useState<string | null>(null)
  const save = useMutation({
    mutationFn: (title: string) => saveSettings(qc, classId, quiz.id, settingsOf(quiz, tz!, title)),
    onSuccess: () => {
      setText(null)
      toast.push({ kind: 'success', message: t('qbuild.titleSaved') })
    },
  })
  const commit = () => {
    if (text === null || save.isPending) return
    const next = text.trim()
    if (!next || next === quiz.title || !tz) setText(null)
    else save.mutate(next)
  }
  return { value: text ?? quiz.title, setText, cancel: () => setText(null), commit, save, ready: tz !== null }
}

const previewOf = (quiz: Quiz): PreviewEntry[] =>
  layoutOf(quiz).map((e) => (e.type === 'item' ? { question_id: e.question_id, kind: e.kind, points: e.points } : { question_id: null, kind: null, points: e.points }))

function Builder({ classId, courseId, backLink, quiz, readOnly, phone }: { classId: string; courseId: string; backLink: ReactNode; quiz: Quiz; readOnly: boolean; phone: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { orgId } = route.useParams()
  const [deleting, setDeleting] = useState(false)
  const [publishing, setPublishing] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [previewAt, setPreviewAt] = useState<number | null>(null)
  const [tab, setTab] = useState<PhoneTab>('questions')
  // Publishing acts on what is stored: not while a section holds unsaved changes.
  const [unsaved, setUnsaved] = useState({ settings: false, questions: false })
  const pending = unsaved.settings || unsaved.questions
  const setSettingsDirty = useCallback((d: boolean) => setUnsaved((u) => (u.settings === d ? u : { ...u, settings: d })), [])
  const setQuestionsDirty = useCallback((d: boolean) => setUnsaved((u) => (u.questions === d ? u : { ...u, questions: d })), [])
  const title = useTitle(classId, quiz)
  const act = useMutation({ mutationFn: (action: 'publish' | 'unpublish' | 'close') => transition(qc, classId, quiz.id, action) })
  const remove = useMutation({
    mutationFn: () => deleteQuiz(qc, classId, quiz.id),
    onSuccess: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'quizzes' } }),
  })
  const editable = !readOnly && (quiz.state === 'draft' || quiz.state === 'scheduled')
  const locked = quiz.state === 'open' || quiz.state === 'closed'
  const preview = previewOf(quiz)
  const editSettings = () => (phone ? setTab('settings') : setSettingsOpen(true))
  const meta = [
    t('quizzes.summary', { count: quiz.questions, points: fmt.number(quiz.max_points) }),
    [quiz.time_limit_minutes === null ? t('qbuild.meta.noLimit') : t('qlist.minutes', { count: quiz.time_limit_minutes }), t('qbuild.meta.attempts', { count: quiz.max_attempts })].join(' · '),
    ...(readOnly ? [] : [pending || title.save.isPending ? t('qbuild.meta.unsaved') : t('qbuild.meta.saved')]),
  ]
  const stateBadge = (
    <Badge testId="quiz-state" tone={STATE_TONE[quiz.state]}>
      {t(`quizzes.state.${quiz.state}`)}
    </Badge>
  )
  const publishButton = quiz.state === 'draft' && !readOnly && (
    <Button
      testId="quiz-publish"
      variant="primary"
      size={phone ? 'lg' : 'md'}
      icon={phone ? undefined : 'send'}
      disabled={pending}
      onClick={() => setPublishing(true)}
    >
      {t('qbuild.publish')}
    </Button>
  )
  const stateButton = !readOnly && (
    <>
      {publishButton}
      {quiz.state === 'scheduled' && (
        <Button testId="quiz-unpublish" variant="secondary" size={phone ? 'lg' : 'md'} loading={act.isPending} onClick={() => act.mutate('unpublish')}>
          {t('quizzes.unpublish')}
        </Button>
      )}
      {quiz.state === 'open' && (
        <Button testId="quiz-close" variant="danger" size={phone ? 'lg' : 'md'} loading={act.isPending} onClick={() => act.mutate('close')}>
          {t('quizzes.close')}
        </Button>
      )}
    </>
  )
  const notices = (
    <>
      {act.isError && <FormError testId="quiz-action-error" message={t(errorMessageKey(act.error, QUIZ_ERRORS))} />}
      {title.save.isError && <FormError testId="quiz-title-error" message={t(errorMessageKey(title.save.error, QUIZ_ERRORS))} />}
      {quiz.state === 'draft' && pending && !readOnly && (
        <p data-testid="quiz-save-first" className="text-body-sm text-fg-muted">
          {t('quizzes.saveFirst')}
        </p>
      )}
      {locked && (
        <p data-testid="quiz-locked" className="text-body-sm text-fg-muted">
          {t(quiz.state === 'open' ? 'quizzes.lockedOpen' : 'quizzes.lockedClosed')}
        </p>
      )}
    </>
  )
  const questions = (
    <QuizQuestions classId={classId} courseId={courseId} orgId={orgId} quiz={quiz} editable={editable} phone={phone} onDirty={setQuestionsDirty} />
  )
  const progress = locked && <QuizProgress classId={classId} quiz={quiz} readOnly={readOnly} />
  const checklist = quiz.state === 'draft' && !readOnly && <QuizChecklist classId={classId} quiz={quiz} pending={pending} readOnly={readOnly} compact={phone} onEditSettings={editSettings} />
  const extensions = quiz.state !== 'closed' && !readOnly
  const dialogs = (
    <>
      <QuizPreviewDialog courseId={courseId} entries={preview} index={previewAt} onIndex={setPreviewAt} onClose={() => setPreviewAt(null)} />
      <Modal
        testId="quiz-publish-dialog"
        open={publishing}
        onClose={() => setPublishing(false)}
        title={t('qbuild.publishTitle')}
        description={t('qbuild.publishDesc')}
        icon="send"
        closeLabel={t('common.close')}
        busy={act.isPending}
        footer={
          <>
            <Button testId="quiz-publish-cancel" variant="ghost" disabled={act.isPending} onClick={() => setPublishing(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              testId="quiz-publish-confirm"
              loading={act.isPending}
              onClick={() => act.mutate('publish', { onSettled: () => setPublishing(false) })}
            >
              {t('qbuild.publishConfirm')}
            </Button>
          </>
        }
      >
        <QuizChecklist testId="quiz-publish-checklist" classId={classId} quiz={quiz} pending={pending} readOnly compact onEditSettings={editSettings} />
      </Modal>
      {!phone && (
        <Modal testId="quiz-settings-dialog" open={settingsOpen} onClose={() => setSettingsOpen(false)} title={t('quizzes.settings')} closeLabel={t('common.close')} size="xl">
          <QuizSettingsForm classId={classId} quiz={quiz} readOnly={readOnly} bare onDirty={setSettingsDirty} onSaved={() => setSettingsOpen(false)} onCancel={() => setSettingsOpen(false)} />
        </Modal>
      )}
      <ConfirmModal
        testId="quiz-delete-confirm"
        open={deleting}
        title={t('quizzes.deleteTitle', { title: quiz.title })}
        body={t('quizzes.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, QUIZ_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setDeleting(false)
          remove.reset()
        }}
      />
    </>
  )

  if (phone) {
    return (
      <div data-testid="quiz-phone" className="-mx-4 -mt-4 flex min-h-full flex-1 flex-col">
        <MobileAppHeader
          testId="quiz-header"
          title={quiz.title}
          context={[t(`quizzes.state.${quiz.state}`), meta[0]].join(' · ')}
          back={{ label: t('quizzes.back'), href: `/workspace/${orgId}/classes/${classId}?tab=quizzes`, onNavigate: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'quizzes' } }) }}
          actions={<IconButton testId="quiz-preview-open" label={t('qbuild.preview')} icon="eye" size="lg" onClick={() => setPreviewAt(0)} />}
        />
        <div data-testid="quiz-tabs-wrap" className="bg-surface px-3">
          <Tabs
            testId="quiz-tabs"
            label={t('qbuild.tabs.label')}
            value={tab}
            onChange={(v) => setTab(v as PhoneTab)}
            activation="manual"
            tabs={[
              {
                id: 'questions',
                label: t('qbuild.tab.questions'),
                keepMounted: true,
                content: (
                  <div data-testid="quiz-tab-questions" className="flex flex-col gap-3 px-1 pb-6">
                    {notices}
                    {progress}
                    {checklist}
                    {questions}
                  </div>
                ),
              },
              {
                id: 'settings',
                label: t('qbuild.tab.settings'),
                keepMounted: true,
                content: (
                  <div data-testid="quiz-tab-settings" className="flex flex-col gap-4 px-1 pb-6">
                    <Input
                      testId="quiz-title"
                      label={t('quizzes.field.title')}
                      dir="auto"
                      value={title.value}
                      maxLength={200}
                      disabled={readOnly || !title.ready}
                      onChange={(e) => title.setText(e.target.value)}
                      onBlur={title.commit}
                    />
                    <QuizSettingsForm classId={classId} quiz={quiz} readOnly={readOnly} bare onDirty={setSettingsDirty} />
                    {editable && (
                      <Button testId="quiz-delete" variant="danger-outline" size="lg" icon="trash" onClick={() => setDeleting(true)}>
                        {t('quizzes.delete')}
                      </Button>
                    )}
                  </div>
                ),
              },
              {
                id: 'review',
                label: t('qbuild.tab.review'),
                content: (
                  <div data-testid="quiz-tab-review" className="px-1 pb-6">
                    <QuizReview classId={classId} quiz={quiz} readOnly={readOnly} />
                  </div>
                ),
              },
              ...(extensions
                ? [
                    {
                      id: 'extra',
                      label: t('qbuild.tab.extra'),
                      content: (
                        <div data-testid="quiz-tab-extra" className="px-1 pb-6">
                          <QuizExtensions classId={classId} quiz={quiz} />
                        </div>
                      ),
                    },
                  ]
                : []),
            ]}
          />
        </div>
        {!readOnly && (quiz.state === 'draft' || quiz.state === 'scheduled' || quiz.state === 'open') && (
          <StickyActionBar testId="quiz-actions" className="mt-auto">
            {stateButton}
          </StickyActionBar>
        )}
        {dialogs}
      </div>
    )
  }

  return (
    <>
      <div data-testid="quiz-header" className="mb-4.5">
        {backLink}
        <div data-testid="quiz-header-row" className="flex flex-wrap items-center justify-between gap-3">
          <div data-testid="quiz-header-text" className="min-w-0 flex-1">
            <div data-testid="quiz-header-heading" className="flex flex-wrap items-center gap-2.5">
              <h1 data-testid="quiz-header-title" className="min-w-0 max-w-full">
                <input
                  data-testid="quiz-title"
                  aria-label={t('qbuild.titleLabel')}
                  dir="auto"
                  value={title.value}
                  maxLength={200}
                  disabled={readOnly || !title.ready}
                  onChange={(e) => title.setText(e.target.value)}
                  onBlur={title.commit}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') e.currentTarget.blur()
                    else if (e.key === 'Escape') title.cancel()
                  }}
                  className="field-sizing-content min-w-40 max-w-full rounded-md bg-transparent font-display text-title-1 outline-none focus-visible:shadow-glow"
                />
              </h1>
              {stateBadge}
            </div>
            <div data-testid="quiz-header-meta" className="mt-1 flex flex-wrap gap-x-4 gap-y-1.5 text-body-sm text-fg-muted">
              {meta.map((m, i) => (
                <span key={i} data-testid={`quiz-header-meta-${i}`}>
                  {m}
                </span>
              ))}
            </div>
          </div>
          <div data-testid="quiz-header-actions" className="flex flex-wrap items-center gap-2">
            <div data-testid="quiz-actions" className="flex flex-wrap items-center gap-2">
              <Button testId="quiz-preview-open" variant="secondary" icon="eye" onClick={() => setPreviewAt(0)}>
                {t('qbuild.preview')}
              </Button>
              {stateButton}
              {editable && (
                <Menu testId="quiz-more" label={t('qbuild.more')} trigger={<Icon testId="quiz-more-icon" name="more" size={18} />} triggerClassName="inline-flex size-10 items-center justify-center rounded-control border border-border bg-surface text-fg hover:border-border-strong hover:bg-surface-subtle">
                  {(close) => (
                    <MenuItem close={close} testId="quiz-delete" icon="trash" tone="danger" onSelect={() => setDeleting(true)}>
                      {t('quizzes.delete')}
                    </MenuItem>
                  )}
                </Menu>
              )}
            </div>
          </div>
        </div>
      </div>
      <div data-testid="quiz-notices" className="mb-4 flex flex-col gap-2 empty:hidden">
        {notices}
      </div>
      <div data-testid="quiz-sections" className="flex flex-wrap items-start gap-4">
        <div data-testid="quiz-main" className="flex min-w-0 flex-[999_1_40rem] flex-col gap-4">
          {progress}
          {questions}
        </div>
        <aside data-testid="quiz-aside" aria-label={t('quizzes.settings')} className="flex min-w-0 max-w-[26.25rem] flex-[1_1_21rem] flex-col gap-4">
          {checklist}
          <QuizSettingsSummary classId={classId} quiz={quiz} readOnly={readOnly} onEdit={editSettings} />
          <QuizReview classId={classId} quiz={quiz} readOnly={readOnly} />
          {extensions && <QuizExtensions classId={classId} quiz={quiz} />}
        </aside>
      </div>
      {dialogs}
    </>
  )
}
