// The class's Grades tab: the gradebook (M3-T14, UX11-T02, Gradebook.tsx)
// with, as its second view, the grade categories with their weights and the
// class's grading rules (M3-T04: pass mark, rounding of the final grade,
// rattrapage rule, how grades reach students).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { RadioCardGroup } from '../ui/RadioCard'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { GradebookGrid } from './Gradebook'
import {
  CATEGORIES_MAX,
  CATEGORY_NAME_MAX,
  createCategory,
  dropLowestOf,
  deleteCategory,
  GRADING_ERRORS,
  gradingKey,
  gradingQuery,
  moveCategory,
  passMarkOf,
  RATTRAPAGE_RULES,
  ROUNDINGS,
  saveRules,
  updateCategory,
  weightOf,
  type GradeCategory,
  type GradeRelease,
  type Grading,
  type GradingRules,
  type RattrapageRule,
} from '../workspace/grading-api'

const MIX_TONES = ['bg-accent', 'bg-orange', 'bg-success', 'bg-cyan-fg']

export function GradesTab({ classId, readOnly }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const grading = useQuery(gradingQuery(classId))
  if (grading.isPending) return <SkeletonText testId="grading-loading" lines={6} />
  if (grading.isError) return <FormError testId="grading-error" message={t(errorMessageKey(grading.error, GRADING_ERRORS))} />
  return (
    <div data-testid="grading" className="flex flex-col gap-6">
      {readOnly && (
        <p data-testid="grading-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('class.error.readOnly')}
        </p>
      )}
      <GradebookGrid
        classId={classId}
        readOnly={readOnly}
        settings={
          <div data-testid="grading-settings" className="flex flex-col gap-6">
            <Categories classId={classId} grading={grading.data} readOnly={readOnly} />
            <Rules classId={classId} rules={grading.data.rules} readOnly={readOnly} />
          </div>
        }
      />
    </div>
  )
}

function Categories({ classId, grading, readOnly }: { classId: string; grading: Grading; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const list = grading.categories
  const total = list.reduce((n, c) => n + c.weight, 0)
  const [deleting, setDeleting] = useState<GradeCategory | null>(null)
  const refetch = () => void qc.invalidateQueries({ queryKey: gradingKey(classId) })
  const remove = useMutation({
    mutationFn: (c: GradeCategory) => deleteCategory(qc, classId, c.id),
    onSuccess: () => setDeleting(null),
    onError: refetch,
  })
  // One move at a time: each sends the whole order.
  const move = useMutation({
    mutationFn: ({ c, by }: { c: GradeCategory; by: -1 | 1 }) => moveCategory(qc, classId, list, c.id, by),
    onError: refetch,
  })
  // A move's error is about the list it was made on: once another change lands, it goes.
  const [moveList, setMoveList] = useState(list)
  if (moveList !== list) {
    setMoveList(list)
    if (move.isError && !move.isPending) move.reset()
  }
  return (
    <section data-testid="grading-categories" aria-labelledby="grading-categories-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="grading-categories-heading">
        <h2 id="grading-categories-title" data-testid="grading-categories-title" className="text-base font-semibold">
          {t('grading.categories')}
        </h2>
        <p data-testid="grading-categories-hint" className="text-sm text-fg-muted">
          {t('grading.categoriesHint')}
        </p>
      </div>
      {total > 0 && (
        <div data-testid="grading-mix" role="img" aria-label={t('grading.mixLabel')} className="flex h-2 gap-0.5 overflow-hidden rounded-pill bg-neutral-subtle">
          {list.map((c, i) => (
            <span key={c.id} data-testid={`grading-mix-${c.id}`} style={{ width: `${(c.weight / total) * 100}%` }} className={MIX_TONES[i % MIX_TONES.length]} />
          ))}
        </div>
      )}
      {list.length === 0 ? (
        <p data-testid="grading-categories-empty" className="text-sm text-fg-muted">
          {t('grading.categoriesEmpty')}
        </p>
      ) : (
        <ul data-testid="grading-categories-list" className="flex flex-col divide-y divide-border">
          {list.map((c, i) => (
            <CategoryRow
              key={c.id}
              classId={classId}
              category={c}
              index={i}
              count={list.length}
              readOnly={readOnly}
              moving={move.isPending}
              moveError={move.variables?.c.id === c.id ? move.error : null}
              onMove={(by) => move.mutate({ c, by })}
              onDelete={() => setDeleting(c)}
            />
          ))}
        </ul>
      )}
      {list.length > 0 && (
        <p data-testid="grading-categories-total" className="text-sm tabular-nums text-fg-muted">
          {t('grading.total', { total: fmt.number(Math.round(total * 100) / 100) })}
        </p>
      )}
      {!readOnly && (list.length < CATEGORIES_MAX ? <AddCategory classId={classId} /> : <p data-testid="grading-categories-full" className="text-sm text-fg-muted">{t('grading.error.tooMany')}</p>)}
      <ConfirmModal
        testId="grading-category-delete"
        open={deleting !== null}
        title={deleting ? t('grading.deleteTitle', { name: deleting.name }) : ''}
        body={t('grading.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, GRADING_ERRORS)) : undefined}
        onConfirm={() => deleting && remove.mutate(deleting)}
        onClose={() => {
          setDeleting(null)
          remove.reset()
        }}
      />
    </section>
  )
}

function CategoryRow({
  classId,
  category,
  index,
  count,
  readOnly,
  moving,
  moveError,
  onMove,
  onDelete,
}: {
  classId: string
  category: GradeCategory
  index: number
  count: number
  readOnly: boolean
  moving: boolean
  moveError: Error | null
  onMove: (by: -1 | 1) => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const id = `grading-category-${category.id}`
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(category.name)
  const [weight, setWeight] = useState(String(category.weight))
  const [drop, setDrop] = useState(String(category.drop_lowest))
  const parsed = weightOf(weight)
  const dropParsed = dropLowestOf(drop)
  const save = useMutation({
    mutationFn: () => updateCategory(qc, classId, category.id, { name, weight: parsed!, drop_lowest: dropParsed! }),
    onSuccess: () => setEditing(false),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (parsed !== null && dropParsed !== null && !save.isPending) save.mutate()
  }
  const error = save.error ?? moveError
  return (
    <li data-testid={id} className="flex flex-col gap-2 py-3">
      {editing ? (
        <form data-testid={`${id}-form`} noValidate onSubmit={submit} className="grid gap-2 sm:grid-cols-[2fr_1fr_1fr_auto] sm:items-start">
          <Input testId={`${id}-name`} label={t('grading.field.name')} dir="auto" value={name} maxLength={CATEGORY_NAME_MAX} onChange={(e) => setName(e.target.value)} />
          <Input
            testId={`${id}-weight`}
            label={t('grading.field.weight')}
            inputMode="decimal"
            dir="ltr"
            value={weight}
            maxLength={8}
            error={parsed === null ? t('grading.error.weight') : undefined}
            onChange={(e) => setWeight(e.target.value)}
          />
          <Input
            testId={`${id}-drop`}
            label={t('grading.field.dropLowest')}
            inputMode="numeric"
            dir="ltr"
            value={drop}
            maxLength={3}
            error={dropParsed === null ? t('grading.error.dropLowest') : undefined}
            onChange={(e) => setDrop(e.target.value)}
          />
          <div data-testid={`${id}-form-actions`} className="flex gap-2 sm:mt-7">
            <Button testId={`${id}-save`} type="submit" size="sm" disabled={parsed === null || dropParsed === null || !name.trim()} loading={save.isPending}>
              {t('common.save')}
            </Button>
            <Button
              testId={`${id}-cancel`}
              variant="ghost"
              size="sm"
              onClick={() => {
                setEditing(false)
                save.reset()
              }}
            >
              {t('common.cancel')}
            </Button>
          </div>
        </form>
      ) : (
        <div data-testid={`${id}-line`} className="flex items-center gap-3">
          <span data-testid={`${id}-label`} dir="auto" className="min-w-0 flex-1 truncate text-sm font-medium">
            {category.name}
          </span>
          <span data-testid={`${id}-numbers`} className="shrink-0 text-end text-sm tabular-nums">
            <span data-testid={`${id}-share`} className="font-semibold">
              {fmt.percent(category.share, Number.isInteger(Math.round(category.share * 1000) / 10) ? 0 : 1)}
            </span>
            <span data-testid={`${id}-weight-value`} className="ms-2 text-fg-muted">
              {t('grading.weightValue', { weight: fmt.number(category.weight) })}
            </span>
          </span>
          {category.drop_lowest > 0 && (
            <span data-testid={`${id}-drop-value`} className="shrink-0 text-xs text-fg-muted">
              {t('grading.dropLowestValue', { count: category.drop_lowest })}
            </span>
          )}
          {!readOnly && (
            <div data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-0.5 pointer-coarse:gap-1">
              <Button testId={`${id}-up`} variant="ghost" size="icon" className="size-9 pointer-coarse:size-11" disabled={index === 0 || moving} aria-label={t('outline.up', { title: category.name })} onClick={() => onMove(-1)}>
                <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
              </Button>
              <Button
                testId={`${id}-down`}
                variant="ghost"
                size="icon"
                className="size-9 pointer-coarse:size-11"
                disabled={index === count - 1 || moving}
                aria-label={t('outline.down', { title: category.name })}
                onClick={() => onMove(1)}
              >
                <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
              </Button>
              <Button
                testId={`${id}-edit`}
                variant="ghost"
                size="icon"
                className="size-9 pointer-coarse:size-11"
                aria-label={t('grading.editOf', { name: category.name })}
                onClick={() => {
                  setName(category.name)
                  setWeight(String(category.weight))
                  setDrop(String(category.drop_lowest))
                  setEditing(true)
                }}
              >
                <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
              </Button>
              <Button testId={`${id}-delete`} variant="ghost" size="icon" className="size-9 pointer-coarse:size-11" aria-label={t('outline.deleteOf', { title: category.name })} onClick={onDelete}>
                <Icon testId={`${id}-delete-icon`} name="trash" className="size-4" />
              </Button>
            </div>
          )}
        </div>
      )}
      {error && <FormError testId={`${id}-error`} message={t(errorMessageKey(error, GRADING_ERRORS))} />}
    </li>
  )
}

function AddCategory({ classId }: { classId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [weight, setWeight] = useState('')
  const [tried, setTried] = useState(false)
  const parsed = weightOf(weight)
  const add = useMutation({
    mutationFn: () => createCategory(qc, classId, { name, weight: parsed! }),
    onSuccess: () => {
      setName('')
      setWeight('')
      setTried(false)
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (parsed !== null && name.trim() && !add.isPending) add.mutate()
  }
  return (
    <form data-testid="grading-category-add" noValidate onSubmit={submit} className="grid gap-2 rounded-xl bg-canvas p-3 sm:grid-cols-[2fr_1fr_auto] sm:items-start">
      <Input
        testId="grading-category-add-name"
        label={t('grading.field.name')}
        placeholder={t('grading.field.namePlaceholder')}
        dir="auto"
        value={name}
        maxLength={CATEGORY_NAME_MAX}
        error={tried && !name.trim() ? t('grading.error.name') : undefined}
        onChange={(e) => setName(e.target.value)}
      />
      <Input
        testId="grading-category-add-weight"
        label={t('grading.field.weight')}
        inputMode="decimal"
        dir="ltr"
        value={weight}
        maxLength={8}
        error={tried && parsed === null ? t('grading.error.weight') : undefined}
        onChange={(e) => setWeight(e.target.value)}
      />
      <div data-testid="grading-category-add-actions" className="sm:mt-7">
        <Button testId="grading-category-add-submit" type="submit" loading={add.isPending}>
          <Icon testId="grading-category-add-icon" name="plus" className="size-4" />
          {t('grading.addCategory')}
        </Button>
      </div>
      {add.isError && (
        <div data-testid="grading-category-add-failed" className="sm:col-span-3">
          <FormError testId="grading-category-add-error" message={t(errorMessageKey(add.error, GRADING_ERRORS))} />
        </div>
      )}
    </form>
  )
}

function Rules({ classId, rules, readOnly }: { classId: string; rules: GradingRules; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [passMark, setPassMark] = useState(String(rules.pass_mark))
  const [rounding, setRounding] = useState(rules.final_rounding)
  const [rule, setRule] = useState<RattrapageRule>(rules.rattrapage_rule)
  const [release, setRelease] = useState<GradeRelease>(rules.grade_release)
  // The rules the form started from: when the stored ones change (a save
  // here, or the release mode changed in the class's settings), an untouched
  // form follows them; one being edited keeps what was typed.
  const [base, setBase] = useState(rules)
  const parsed = passMarkOf(passMark)
  const edited = parsed !== base.pass_mark || rounding !== base.final_rounding || rule !== base.rattrapage_rule || release !== base.grade_release
  const fill = (r: GradingRules) => {
    setPassMark(String(r.pass_mark))
    setRounding(r.final_rounding)
    setRule(r.rattrapage_rule)
    setRelease(r.grade_release)
    setBase(r)
  }
  if (JSON.stringify(base) !== JSON.stringify(rules) && !edited) fill(rules)
  const dirty = parsed !== rules.pass_mark || rounding !== rules.final_rounding || rule !== rules.rattrapage_rule || release !== rules.grade_release
  const save = useMutation({
    mutationFn: () => saveRules(qc, classId, { pass_mark: parsed!, final_rounding: rounding, rattrapage_rule: rule, grade_release: release }),
    onSuccess: (g) => {
      fill(g.rules)
      toast.push({ kind: 'success', message: t('grading.saved') })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (parsed !== null && dirty && !save.isPending) save.mutate()
  }
  return (
    <form data-testid="grading-rules" noValidate onSubmit={submit} aria-labelledby="grading-rules-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="grading-rules-heading">
        <h2 id="grading-rules-title" data-testid="grading-rules-title" className="text-base font-semibold">
          {t('grading.rules')}
        </h2>
        <p data-testid="grading-rules-hint" className="text-sm text-fg-muted">
          {t('grading.rulesHint', { scale: rules.scale })}
        </p>
      </div>
      <div data-testid="grading-rules-fields" className="grid gap-4 sm:grid-cols-2">
        <Input
          testId="grading-pass-mark"
          label={t('grading.field.passMark', { scale: rules.scale })}
          inputMode="decimal"
          dir="ltr"
          value={passMark}
          maxLength={6}
          disabled={readOnly}
          error={parsed === null ? t('grading.error.passMark') : undefined}
          onChange={(e) => setPassMark(e.target.value)}
        />
        <Select
          testId="grading-rounding"
          label={t('grading.field.rounding')}
          hint={t('grading.field.roundingHint')}
          value={String(rounding)}
          disabled={readOnly}
          options={ROUNDINGS.map((r) => ({ value: String(r), label: r === 0 ? t('grading.rounding.none') : t('grading.rounding.step', { step: fmt.number(r) }) }))}
          onChange={(e) => setRounding(Number(e.target.value))}
        />
        <Select
          testId="grading-rattrapage"
          label={t('grading.field.rattrapage')}
          hint={t(`grading.rattrapageHint.${rule}`)}
          value={rule}
          disabled={readOnly}
          options={RATTRAPAGE_RULES.map((r) => ({ value: r, label: t(`grading.rattrapage.${r}`) }))}
          onChange={(e) => setRule(e.target.value as RattrapageRule)}
        />
        <RadioCardGroup
          testId="grading-release"
          name="grading-release"
          legend={t('class.field.grade_release')}
          className="sm:col-span-2"
          layout="wrap"
          value={release}
          onChange={(v) => !readOnly && setRelease(v as GradeRelease)}
          options={(['manual', 'auto'] as const).map((r) => ({ value: r, title: t(`class.gradeRelease.${r}`), description: t(`grading.releaseHint.${r}`), disabled: readOnly }))}
        />
      </div>
      {save.isError && <FormError testId="grading-rules-error" message={t(errorMessageKey(save.error, GRADING_ERRORS))} />}
      {!readOnly && (
        <div data-testid="grading-rules-actions" className="flex justify-end gap-2 max-md:sticky max-md:bottom-0 max-md:z-10 max-md:-mx-5 max-md:-mb-5 max-md:rounded-b-2xl max-md:border-t max-md:border-border max-md:bg-surface max-md:px-5 max-md:pt-3 max-md:pb-[max(1rem,env(safe-area-inset-bottom))] [&>*]:max-md:flex-1">
          <Button
            testId="grading-rules-reset"
            variant="ghost"
            disabled={!dirty || save.isPending}
            onClick={() => {
              fill(rules)
              save.reset()
            }}
          >
            {t('common.cancel')}
          </Button>
          <Button testId="grading-rules-save" type="submit" disabled={!dirty || parsed === null} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      )}
    </form>
  )
}
