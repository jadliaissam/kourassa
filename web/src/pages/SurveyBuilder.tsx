// The form builder (SV-T03; docs/specs/surveys.md §3): an outline of the
// pages and questions, pages, a grouped palette of the question types with a
// check of what is left to fix, each question's settings (SurveyQuestion), rules on
// questions and pages (SurveyLogic), a preview as a student (SurveyPreview)
// and one save for the whole form (`PUT …/form`). The draft lives here until
// saved; once the survey has responses only the wording can change.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { ApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { SearchField } from '../ui/SearchField'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import type { TranslateFn } from '../i18n/translate'
import { useSurveyT } from './survey-scope'
import { SURVEY_ERRORS, SURVEY_MAX_PAGES, SURVEY_MAX_QUESTIONS, SURVEY_PAGE_DESCRIPTION_MAX, SURVEY_PAGE_TITLE_MAX, saveForm, type QuestionType, type Survey, type SurveyScope } from '../workspace/surveys-api'
import { LogicEditor } from './SurveyLogic'
import { SurveyImport } from './SurveyImport'
import { SurveyPreview } from './SurveyPreview'
import { QuestionEditor } from './SurveyQuestion'
import {
  allQuestions,
  deriveKey,
  dropKeys,
  formProblems,
  keysExcept,
  newPage,
  newQuestion,
  renameKey,
  toDraft,
  toForm,
  uid,
  type DForm,
  type DPage,
  type DQuestion,
} from './survey-form'

// The palette's groups, in the order a professor looks for a type.
const PALETTE: readonly (readonly ['text' | 'choice' | 'scale' | 'contact' | 'date', readonly QuestionType[]])[] = [
  ['text', ['short_text', 'long_text', 'statement']],
  ['choice', ['single_choice', 'multiple_choice', 'yes_no', 'ranking']],
  ['scale', ['rating', 'likert', 'slider']],
  ['contact', ['email', 'phone', 'url', 'number']],
  ['date', ['date', 'time', 'datetime']],
]

interface Props {
  scope: SurveyScope
  s: Survey
  readOnly: boolean
  /** Tells the detail whether the form has unsaved changes (opening needs it saved). */
  onDirty: (dirty: boolean) => void
}

export function SurveyBuilder({ scope, s, readOnly, onDirty }: Props) {
  const t = useSurveyT(scope)
  const qc = useQueryClient()
  const toast = useToast()
  const [draft, setDraft] = useState<DForm>(() => toDraft(s.form))
  const [base, setBase] = useState(() => JSON.stringify(toForm(toDraft(s.form))))
  const [pageUid, setPageUid] = useState(() => draft.pages[0]?.uid ?? '')
  const [openQ, setOpenQ] = useState<string | null>(null)
  const [previewing, setPreviewing] = useState(false)
  const [importing, setImporting] = useState(false)
  const [typeFilter, setTypeFilter] = useState('')
  const structure = !readOnly && !s.locked
  const dirty = JSON.stringify(toForm(draft)) !== base
  useEffect(() => onDirty(dirty), [dirty, onDirty])
  const anonymous = s.anonymous
  const publicAccess = s.access !== 'signin'
  const problems = useMemo(() => formProblems(draft, { anonymous, publicAccess }), [draft, anonymous, publicAccess])
  const page = draft.pages.find((p) => p.uid === pageUid) ?? draft.pages[0]
  const pageIndex = page ? draft.pages.indexOf(page) : -1
  const total = allQuestions(draft).length
  const save = useMutation({
    mutationFn: () => saveForm(qc, scope, s.id, toForm(draft)),
    onSuccess: (saved) => {
      const next = saved.form ? toDraft(saved.form) : draft
      setDraft(next)
      setBase(JSON.stringify(toForm(next)))
      if (!next.pages.some((p) => p.uid === pageUid)) setPageUid(next.pages[Math.min(pageIndex, next.pages.length - 1)]?.uid ?? '')
      setOpenQ(null)
      toast.push({ kind: 'success', message: t('surveys.builder.saved') })
    },
  })
  const edit = (fn: (d: DForm) => DForm) => setDraft(fn)
  const patchPage = (u: string, patch: Partial<DPage>) => edit((d) => ({ pages: d.pages.map((p) => (p.uid === u ? { ...p, ...patch } : p)) }))
  const patchQuestion = (u: string, patch: Partial<DQuestion>) =>
    edit((d) => {
      const old = allQuestions(d).find((q) => q.uid === u)
      if (!old) return d
      let next = { ...patch }
      // A new question's key follows its label until a key is typed.
      if (patch.label !== undefined && old.keyAuto && patch.key === undefined) next = { ...next, key: deriveKey(patch.label, keysExcept(d, u)) }
      const out = { pages: d.pages.map((p) => ({ ...p, questions: p.questions.map((q) => (q.uid === u ? { ...q, ...next } : q)) })) }
      return next.key !== undefined && next.key !== '' && old.key !== '' ? renameKey(out, old.key, next.key) : out
    })
  const addQuestion = (type: QuestionType) => {
    if (!page || total >= SURVEY_MAX_QUESTIONS) return
    const q = newQuestion(type, '', draft)
    edit((d) => ({ pages: d.pages.map((p) => (p.uid === page.uid ? { ...p, questions: [...p.questions, q] } : p)) }))
    setOpenQ(q.uid)
  }
  const removeQuestion = (q: DQuestion) => {
    edit((d) => dropKeys({ pages: d.pages.map((p) => ({ ...p, questions: p.questions.filter((x) => x.uid !== q.uid) })) }, new Set([q.key])))
    if (openQ === q.uid) setOpenQ(null)
  }
  const duplicateQuestion = (q: DQuestion) => {
    const copy: DQuestion = {
      ...q,
      uid: uid(),
      id: null,
      keyAuto: false,
      key: deriveKey(q.key || 'question', keysExcept(draft)),
      options: q.options.map((o) => ({ ...o, uid: uid(), id: null })),
      rows: q.rows.map((o) => ({ ...o, uid: uid(), id: null })),
    }
    edit((d) => ({ pages: d.pages.map((p) => (p.questions.some((x) => x.uid === q.uid) ? { ...p, questions: p.questions.flatMap((x) => (x.uid === q.uid ? [x, copy] : [x])) } : p)) }))
    setOpenQ(copy.uid)
  }
  const moveQuestion = (u: string, d: -1 | 1) =>
    edit((f) => ({
      pages: f.pages.map((p) => {
        const i = p.questions.findIndex((x) => x.uid === u)
        const j = i + d
        if (i < 0 || j < 0 || j >= p.questions.length) return p
        const qs = [...p.questions]
        ;[qs[i], qs[j]] = [qs[j]!, qs[i]!]
        return { ...p, questions: qs }
      }),
    }))
  const addPage = () => {
    const p = newPage()
    edit((d) => ({ pages: [...d.pages, p] }))
    setPageUid(p.uid)
  }
  const removePage = (p: DPage) => {
    const keys = new Set(p.questions.map((q) => q.key))
    edit((d) => dropKeys({ pages: d.pages.filter((x) => x.uid !== p.uid) }, keys))
    setPageUid(draft.pages[Math.max(pageIndex - 1, 0)]?.uid === p.uid ? (draft.pages[1]?.uid ?? '') : (draft.pages[Math.max(pageIndex - 1, 0)]?.uid ?? ''))
  }
  const movePage = (d: -1 | 1) =>
    edit((f) => {
      const i = pageIndex
      const j = i + d
      if (i < 0 || j < 0 || j >= f.pages.length) return f
      const ps = [...f.pages]
      ;[ps[i], ps[j]] = [ps[j]!, ps[i]!]
      return { pages: ps }
    })
  // Questions a rule may name: those of the pages before, and the earlier ones of the same page.
  const before = (p: DPage) => draft.pages.slice(0, draft.pages.indexOf(p)).flatMap((x) => x.questions).filter((q) => q.key !== '' && q.type !== 'statement')
  const serverMessage = save.error instanceof ApiError && save.error.code === 'invalid_form' ? save.error.message : ''
  const problemOf = (u: string) => problems.filter((p) => p.uid === u)
  const wanted = typeFilter.trim().toLocaleLowerCase()
  const paletteGroups = PALETTE.map(([group, types]) => [group, types.filter((type) => wanted === '' || t(`surveys.type.${type}`).toLocaleLowerCase().includes(wanted))] as const).filter(([, types]) => types.length > 0)
  return (
    <Card testId="survey-builder" as="section" aria-labelledby="survey-builder-title" className="flex flex-col gap-4">
      <div data-testid="survey-builder-head" className="flex flex-wrap items-center justify-between gap-3">
        <div data-testid="survey-builder-head-text" className="min-w-0">
          <h3 data-testid="survey-builder-title" id="survey-builder-title" className="text-title-3">
            {t('surveys.builder.title')}
          </h3>
          <p data-testid="survey-builder-summary" className="text-body-sm text-fg-muted">
            {t('surveys.builder.summary', { pages: draft.pages.length, questions: total })}
          </p>
        </div>
        <div data-testid="survey-builder-actions" className="flex flex-wrap items-center gap-2">
          {dirty && (
            <Badge testId="survey-builder-dirty" tone="warning">
              {t('surveys.builder.unsaved')}
            </Badge>
          )}
          {structure && (
            <Button testId="survey-builder-import" variant="secondary" icon="import" onClick={() => setImporting(true)}>
              {t('surveys.import.open')}
            </Button>
          )}
          <Button testId="survey-builder-preview" variant="secondary" icon="eye" onClick={() => setPreviewing(true)}>
            {t('surveys.builder.preview')}
          </Button>
          {!readOnly && (
            <Button testId="survey-builder-save" icon="check" disabled={!dirty || problems.length > 0} loading={save.isPending} onClick={() => save.mutate()}>
              {t('surveys.builder.save')}
            </Button>
          )}
        </div>
      </div>
      {s.locked && !readOnly && (
        <InfoBanner testId="survey-builder-locked" tone="info" live="none">
          {t('surveys.builder.locked')}
        </InfoBanner>
      )}
      {save.isError && (
        <div data-testid="survey-builder-failed">
          <FormError testId="survey-builder-error" message={serverMessage ? `${t('surveys.error.invalidForm')} ${serverMessage}` : t(errorMessageKey(save.error, SURVEY_ERRORS))} />
        </div>
      )}
      <div data-testid="survey-builder-layout" className="grid items-start gap-4 lg:grid-cols-[13rem_minmax(0,1fr)] xl:grid-cols-[13rem_minmax(0,1fr)_16rem]">
        <nav data-testid="survey-outline" aria-label={t('surveys.builder.outline')} className="flex flex-col gap-2 rounded-2xl bg-surface-subtle p-3 max-lg:hidden">
          <h4 data-testid="survey-outline-title" className="text-caption font-semibold text-fg-muted">
            {t('surveys.builder.outlineTitle')}
          </h4>
          <ol data-testid="survey-outline-pages" className="flex flex-col gap-2.5">
            {draft.pages.map((p, i) => (
              <li key={p.uid} data-testid={`survey-outline-page-${i}`} className="flex list-none flex-col gap-0.5">
                <button
                  type="button"
                  data-testid={`survey-outline-page-${i}-open`}
                  aria-current={p.uid === page?.uid ? 'true' : undefined}
                  onClick={() => setPageUid(p.uid)}
                  className={cn('min-h-9 truncate rounded-lg px-2 text-start text-body-sm font-semibold', p.uid === page?.uid ? 'text-accent' : 'text-fg hover:bg-surface')}
                >
                  {p.title.trim() || t('surveys.builder.pageN', { n: i + 1 })}
                </button>
                {p.questions.length > 0 && (
                  <ol data-testid={`survey-outline-page-${i}-questions`} className="flex flex-col">
                    {p.questions.map((q, j) => (
                      <li key={q.uid} data-testid={`survey-outline-q-${q.uid}`} className="list-none">
                        <button
                          type="button"
                          data-testid={`survey-outline-q-${q.uid}-open`}
                          onClick={() => {
                            setPageUid(p.uid)
                            setOpenQ(q.uid)
                          }}
                          className={cn(
                            'flex min-h-8 w-full items-center gap-1.5 rounded-lg ps-3 pe-2 text-start text-caption',
                            openQ === q.uid ? 'bg-surface font-medium text-fg' : 'text-fg-secondary hover:bg-surface',
                          )}
                        >
                          <span data-testid={`survey-outline-q-${q.uid}-n`} className="shrink-0 tabular-nums text-fg-muted">
                            {j + 1}.
                          </span>
                          <span data-testid={`survey-outline-q-${q.uid}-label`} dir="auto" className="min-w-0 truncate">
                            {q.label.trim() || t('surveys.builder.untitled')}
                          </span>
                          {problemOf(q.uid).length > 0 && <span data-testid={`survey-outline-q-${q.uid}-problem`} aria-hidden="true" className="ms-auto size-1.5 shrink-0 rounded-full bg-danger" />}
                        </button>
                      </li>
                    ))}
                  </ol>
                )}
              </li>
            ))}
          </ol>
        </nav>
        <div data-testid="survey-builder-main" className="flex min-w-0 flex-col gap-4">
          <nav data-testid="survey-pages" aria-label={t('surveys.builder.pages')} className="flex flex-wrap items-center gap-2">
            {draft.pages.map((p, i) => (
              <button
                key={p.uid}
                type="button"
                data-testid={`survey-page-tab-${i}`}
                aria-current={p.uid === page?.uid ? 'page' : undefined}
                onClick={() => setPageUid(p.uid)}
                className={`min-h-11 rounded-xl border px-3.5 text-body-sm font-medium ${p.uid === page?.uid ? 'border-accent bg-accent-subtle text-accent' : 'border-border text-fg-secondary hover:border-border-strong'}`}
              >
                {t('surveys.builder.pageN', { n: i + 1 })}
              </button>
            ))}
            {structure && (
              <Button testId="survey-page-add" variant="ghost" size="sm" icon="plus" disabled={draft.pages.length >= SURVEY_MAX_PAGES} onClick={addPage}>
                {t('surveys.builder.addPage')}
              </Button>
            )}
          </nav>
          {page && (
            <div data-testid={`survey-page-${pageIndex}`} className="flex flex-col gap-3.5">
              <div data-testid="survey-page-fields" className="grid items-start gap-3.5 sm:grid-cols-2">
                <Input testId="survey-page-title" label={t('surveys.builder.pageTitle')} dir="auto" maxLength={SURVEY_PAGE_TITLE_MAX} disabled={readOnly} value={page.title} onChange={(e) => patchPage(page.uid, { title: e.target.value })} />
                <Textarea testId="survey-page-description" label={t('surveys.builder.pageDescription')} dir="auto" rows={2} maxLength={SURVEY_PAGE_DESCRIPTION_MAX} disabled={readOnly} value={page.description} onChange={(e) => patchPage(page.uid, { description: e.target.value })} />
              </div>
              {structure && (
                <div data-testid="survey-page-tools" className="flex flex-wrap items-start gap-3">
                  <div data-testid="survey-page-logic-block" className="flex min-w-0 flex-1 basis-72 flex-col gap-1.5">
                    <h4 data-testid="survey-page-logic-title" className="text-body-sm font-semibold">
                      {t('surveys.builder.pageLogic')}
                    </h4>
                    <LogicEditor testId="survey-page-logic" rule={page.logic} candidates={before(page)} onChange={(logic) => patchPage(page.uid, { logic })} />
                  </div>
                  <div data-testid="survey-page-buttons" className="flex gap-1.5">
                    <IconButton testId="survey-page-left" label={t('surveys.builder.pageEarlier')} icon="chevronLeft" mirror disabled={pageIndex === 0} onClick={() => movePage(-1)} />
                    <IconButton testId="survey-page-right" label={t('surveys.builder.pageLater')} icon="chevronRight" mirror disabled={pageIndex === draft.pages.length - 1} onClick={() => movePage(1)} />
                    <IconButton testId="survey-page-remove" label={t('surveys.builder.removePage')} icon="trash" tone="danger" disabled={draft.pages.length <= 1} onClick={() => removePage(page)} />
                  </div>
                </div>
              )}
              {page.questions.length === 0 ? (
                <p data-testid="survey-page-empty" className="rounded-xl bg-neutral-subtle px-3 py-3 text-body-sm text-fg-secondary">
                  {t('surveys.builder.pageEmpty')}
                </p>
              ) : (
                <ol data-testid="survey-questions" className="flex flex-col gap-2.5">
                  {page.questions.map((q, i) => {
                    const id = `survey-q-${q.uid}`
                    const open = openQ === q.uid
                    const earlier = [...before(page), ...page.questions.slice(0, i).filter((x) => x.key !== '' && x.type !== 'statement')]
                    const bad = problemOf(q.uid)
                    return (
                      <li key={q.uid} data-testid={id} className="list-none rounded-2xl border border-border bg-surface">
                        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2 p-2.5">
                          <button
                            type="button"
                            data-testid={`${id}-toggle`}
                            aria-expanded={open}
                            onClick={() => setOpenQ(open ? null : q.uid)}
                            className="flex min-h-11 min-w-0 flex-1 basis-56 flex-col items-start gap-0.5 text-start"
                          >
                            <span data-testid={`${id}-summary`} dir="auto" className="max-w-full truncate text-body font-medium">
                              {q.label.trim() || t('surveys.builder.untitled')}
                            </span>
                            <span data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-1.5 text-caption text-fg-muted">
                              <Badge testId={`${id}-type`} tone="neutral">
                                {t(`surveys.type.${q.type}`)}
                              </Badge>
                              {q.required && <span data-testid={`${id}-required-flag`}>{t('surveys.q.requiredShort')}</span>}
                              {q.logic && <span data-testid={`${id}-has-logic`}>{t('surveys.builder.hasLogic')}</span>}
                              {bad.length > 0 && (
                                <Badge testId={`${id}-problem`} tone="danger">
                                  {t('surveys.builder.toFix')}
                                </Badge>
                              )}
                            </span>
                          </button>
                          {structure && (
                            <div data-testid={`${id}-tools`} className="flex gap-1">
                              <IconButton testId={`${id}-up`} label={t('surveys.builder.moveUp')} icon="chevronUp" size="sm" disabled={i === 0} onClick={() => moveQuestion(q.uid, -1)} />
                              <IconButton testId={`${id}-down`} label={t('surveys.builder.moveDown')} icon="chevronDown" size="sm" disabled={i === page.questions.length - 1} onClick={() => moveQuestion(q.uid, 1)} />
                              <IconButton testId={`${id}-duplicate`} label={t('surveys.builder.duplicateQuestion')} icon="copy" size="sm" disabled={total >= SURVEY_MAX_QUESTIONS} onClick={() => duplicateQuestion(q)} />
                              <IconButton testId={`${id}-remove`} label={t('surveys.builder.removeQuestion')} icon="trash" size="sm" tone="danger" onClick={() => removeQuestion(q)} />
                            </div>
                          )}
                        </div>
                        {open && (
                          <div data-testid={`${id}-body`} className="border-t border-border p-3.5">
                            <QuestionEditor
                              scope={scope}
                              q={q}
                              earlier={earlier}
                              structure={structure}
                              wording={!readOnly}
                              noInstitutionalId={anonymous || publicAccess}
                              keyTaken={bad.some((p) => p.code === 'key_taken')}
                              onPatch={(patch) => patchQuestion(q.uid, patch)}
                            />
                          </div>
                        )}
                      </li>
                    )
                  })}
                </ol>
              )}
            </div>
          )}
        </div>
        {!readOnly && (
          <aside data-testid="survey-builder-side" className="flex flex-col gap-4 lg:col-span-2 xl:col-span-1">
            {structure && (
              <div data-testid="survey-palette" role="group" aria-label={t('surveys.builder.palette')} className="flex flex-col gap-2.5 rounded-2xl border border-border p-3">
                <h4 data-testid="survey-palette-title" className="text-body-sm font-semibold">
                  {t('surveys.builder.addQuestion')}
                </h4>
                <SearchField testId="survey-palette-filter" label={t('surveys.palette.filter')} variant="bordered" value={typeFilter} onChange={setTypeFilter} clearLabel={t('surveys.searchClear')} />
                {paletteGroups.length === 0 ? (
                  <p data-testid="survey-palette-none" className="text-caption text-fg-muted">
                    {t('surveys.palette.none')}
                  </p>
                ) : (
                  paletteGroups.map(([group, types]) => (
                    <div key={group} data-testid={`survey-palette-group-${group}`} className="flex flex-col gap-1.5">
                      <h5 data-testid={`survey-palette-group-${group}-title`} className="text-caption font-semibold text-fg-muted">
                        {t(`surveys.palette.group.${group}`)}
                      </h5>
                      <div data-testid={`survey-palette-group-${group}-types`} className="grid grid-cols-2 gap-1.5 max-xl:flex max-xl:flex-wrap">
                        {types.map((type) => (
                          <Button key={type} testId={`survey-palette-${type}`} variant="secondary" size="sm" icon="plus" className="justify-start" disabled={!page || total >= SURVEY_MAX_QUESTIONS} onClick={() => addQuestion(type)}>
                            {t(`surveys.type.${type}`)}
                          </Button>
                        ))}
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}
            <section data-testid="survey-check" aria-labelledby="survey-check-title" className="flex flex-col gap-2 rounded-2xl border border-border p-3">
              <h4 data-testid="survey-check-title" id="survey-check-title" className="text-body-sm font-semibold">
                {t('surveys.builder.check')}
              </h4>
              {problems.length > 0 ? (
                <ul data-testid="survey-builder-problems" role="status" className="flex flex-col gap-1 rounded-xl bg-warning-banner px-3 py-2 text-body-sm text-warning-banner-fg">
                  {problems.slice(0, 5).map((p, i) => (
                    <li key={`${p.uid}-${p.code}-${i}`} data-testid={`survey-builder-problem-${i}`}>
                      {problemText(t, draft, p.uid, p.code)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p data-testid="survey-check-ok" className="inline-flex items-center gap-1.5 text-body-sm text-success-fg">
                  <Icon testId="survey-check-ok-icon" name="check" className="size-4" />
                  {t('surveys.builder.checkOk')}
                </p>
              )}
            </section>
          </aside>
        )}
      </div>
      {importing && (
        <SurveyImport
          scope={scope}
          draft={draft}
          onClose={() => setImporting(false)}
          onImport={(form) => {
            const known = new Set(draft.pages.map((p) => p.uid))
            setDraft(form)
            setPageUid(form.pages.find((p) => !known.has(p.uid))?.uid ?? form.pages[0]?.uid ?? '')
            setOpenQ(null)
          }}
        />
      )}
      {previewing && <SurveyPreview form={draft} title={s.title} anonymous={anonymous} publicAccess={publicAccess} onClose={() => setPreviewing(false)} />}
    </Card>
  )
}

function problemText(t: TranslateFn, d: DForm, u: string, code: string): string {
  const q = allQuestions(d).find((x) => x.uid === u)
  const name = q ? q.label.trim() || q.key || t('surveys.builder.untitled') : d.pages.some((p) => p.uid === u) ? t('surveys.builder.pageN', { n: d.pages.findIndex((p) => p.uid === u) + 1 }) : ''
  return t(`surveys.problem.${code}` as MessageKey, { name })
}
