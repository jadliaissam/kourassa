// A presentation's mark categories and marks (PR-T02): the categories are a
// list (a name and a maximum, up to 20, in an order the professor sets); the
// marks one per category and assigned student, with the student's total, and
// hidden from the students until published. Each student is a card of
// fields (no table: nothing overflows a 390 px screen).
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { useToast } from '../ui/toast-context'
import {
  PRESENTATION_CATEGORIES_MAX,
  PRESENTATION_CATEGORY_NAME_MAX,
  PRESENTATION_CATEGORY_POINTS_MAX,
  PRESENTATION_ERRORS,
  points,
  publishMarks,
  setCategories,
  setMarks,
  type MarkInput,
  type Presentation,
} from '../workspace/presentations-api'

/** A typed number (a comma counts as the decimal point) with at most two decimals; null when it is not one. */
function parsePoints(text: string): number | null {
  const s = text.trim().replace(',', '.')
  if (!/^\d+(\.\d{1,2})?$/.test(s)) return null
  return Number(s)
}

export function PresentationMarks({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  // A fresh editor whenever the server's categories or marks change (a save, a status, another tab).
  return (
    <>
      <CategoriesEditor key={JSON.stringify(p.categories)} classId={classId} p={p} readOnly={readOnly} />
      <MarksGrid key={JSON.stringify([p.categories, p.assignees.map((a) => a.member_id), p.marks])} classId={classId} p={p} readOnly={readOnly} />
    </>
  )
}

interface CategoryDraft {
  key: string
  id: string | null
  name: string
  max: string
}

let draftSeq = 0
const newKey = () => `new-${++draftSeq}`

function CategoriesEditor({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [rows, setRows] = useState<CategoryDraft[]>(() => p.categories.map((c) => ({ key: c.id, id: c.id, name: c.name, max: points(c.max_points) })))
  const parsed = rows.map((r) => ({ name: r.name.trim(), max: parsePoints(r.max) }))
  const valid = parsed.every((r) => r.name !== '' && r.max !== null && r.max > 0 && r.max <= PRESENTATION_CATEGORY_POINTS_MAX)
  const dirty = JSON.stringify(rows.map((r) => [r.id, r.name.trim(), parsePoints(r.max)])) !== JSON.stringify(p.categories.map((c) => [c.id, c.name, c.max_points]))
  const total = parsed.reduce((sum, r) => sum + (r.max ?? 0), 0)
  const save = useMutation({
    mutationFn: () => setCategories(qc, classId, p.id, rows.map((r, i) => ({ id: r.id, name: parsed[i]!.name, max_points: parsed[i]!.max! }))),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.categories.saved') }),
  })
  const patch = (key: string, v: Partial<CategoryDraft>) => setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...v } : r)))
  const move = (i: number, by: -1 | 1) =>
    setRows((rs) => {
      const j = i + by
      if (j < 0 || j >= rs.length) return rs
      const next = [...rs]
      ;[next[i], next[j]] = [next[j]!, next[i]!]
      return next
    })
  return (
    <Card testId="presentation-categories" as="section" aria-labelledby="presentation-categories-title" className="flex flex-col gap-3">
      <div data-testid="presentation-categories-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="presentation-categories-title" data-testid="presentation-categories-title" className="text-title-3">
          {t('presentations.categories.title')}
        </h3>
        <span data-testid="presentation-categories-total" className="text-body-sm text-fg-muted tabular-nums">
          {t('presentations.categories.total', { total: points(total) })}
        </span>
      </div>
      {rows.length === 0 && (
        <p data-testid="presentation-categories-empty" className="text-body-sm text-fg-muted">
          {t('presentations.categories.empty')}
        </p>
      )}
      <ul data-testid="presentation-categories-list" className="flex flex-col gap-3">
        {rows.map((r, i) => (
          <li key={r.key} data-testid={`presentation-category-${i}`} className="flex flex-wrap items-end gap-2">
            <div data-testid={`presentation-category-${i}-name-slot`} className="min-w-0 flex-[2_1_12rem]">
              <Input testId={`presentation-category-${i}-name`} label={t('presentations.categories.name')} dir="auto" value={r.name} maxLength={PRESENTATION_CATEGORY_NAME_MAX} disabled={readOnly} onChange={(e) => patch(r.key, { name: e.target.value })} />
            </div>
            <div data-testid={`presentation-category-${i}-max-slot`} className="min-w-0 flex-[1_1_7rem]">
              <Input
                testId={`presentation-category-${i}-max`}
                label={t('presentations.categories.max')}
                inputMode="decimal"
                value={r.max}
                disabled={readOnly}
                error={r.max.trim() !== '' && (parsePoints(r.max) === null || parsePoints(r.max)! <= 0 || parsePoints(r.max)! > PRESENTATION_CATEGORY_POINTS_MAX) ? t('presentations.categories.maxError', { max: PRESENTATION_CATEGORY_POINTS_MAX }) : undefined}
                onChange={(e) => patch(r.key, { max: e.target.value })}
              />
            </div>
            {!readOnly && (
              <div data-testid={`presentation-category-${i}-tools`} className="flex items-center gap-1">
                <IconButton testId={`presentation-category-${i}-up`} label={t('presentations.categories.up', { name: r.name || String(i + 1) })} icon="chevronUp" disabled={i === 0} onClick={() => move(i, -1)} />
                <IconButton testId={`presentation-category-${i}-down`} label={t('presentations.categories.down', { name: r.name || String(i + 1) })} icon="chevronDown" disabled={i === rows.length - 1} onClick={() => move(i, 1)} />
                <IconButton testId={`presentation-category-${i}-remove`} label={t('presentations.categories.remove', { name: r.name || String(i + 1) })} icon="trash" tone="danger" onClick={() => setRows((rs) => rs.filter((x) => x.key !== r.key))} />
              </div>
            )}
          </li>
        ))}
      </ul>
      {!readOnly && (
        <div data-testid="presentation-categories-actions" className="flex flex-wrap items-center gap-2">
          <Button testId="presentation-categories-add" variant="secondary" size="sm" icon="plus" disabled={rows.length >= PRESENTATION_CATEGORIES_MAX} onClick={() => setRows((rs) => [...rs, { key: newKey(), id: null, name: '', max: '' }])}>
            {t('presentations.categories.add')}
          </Button>
          <Button testId="presentation-categories-save" size="sm" disabled={!dirty || !valid} loading={save.isPending} onClick={() => save.mutate()}>
            {t('presentations.categories.save')}
          </Button>
          {dirty && rows.length < p.categories.length && (
            <span data-testid="presentation-categories-warning" className="text-caption text-fg-muted">
              {t('presentations.categories.removeWarning')}
            </span>
          )}
        </div>
      )}
      {save.isError && (
        <div data-testid="presentation-categories-failed">
          <FormError testId="presentation-categories-error" message={t(errorMessageKey(save.error, PRESENTATION_ERRORS))} />
        </div>
      )}
    </Card>
  )
}

const cellKey = (member: string, category: string) => `${member}|${category}`

function MarksGrid({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const saved = new Map(p.marks.map((m) => [cellKey(m.member_id, m.category_id), points(m.value)]))
  const [draft, setDraft] = useState<Record<string, string>>(() => Object.fromEntries(saved))
  const textOf = (member: string, category: string) => draft[cellKey(member, category)] ?? ''
  const cells = p.assignees.flatMap((a) => p.categories.map((c) => ({ member: a.member_id, category: c })))
  const state = cells.map(({ member, category }) => {
    const text = textOf(member, category.id).trim()
    const was = saved.get(cellKey(member, category.id)) ?? ''
    const value = text === '' ? null : parsePoints(text)
    const bad = text !== '' && (value === null || value > category.max_points)
    return { member, category: category.id, text, changed: !bad && (value === null ? was !== '' : points(value) !== was), bad, value }
  })
  const changed = state.filter((c) => c.changed)
  const invalid = state.some((c) => c.bad)
  const save = useMutation({
    mutationFn: () => setMarks(qc, classId, p.id, changed.map((c): MarkInput => ({ member_id: c.member, category_id: c.category, value: c.value }))),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.marks.saved') }),
  })
  const publish = useMutation({
    mutationFn: (on: boolean) => publishMarks(qc, classId, p.id, on),
    onSuccess: (x) => toast.push({ kind: 'success', message: x.marks_published_at ? t('presentations.marks.publishedToast') : t('presentations.marks.unpublishedToast') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, PRESENTATION_ERRORS)) }),
  })
  const published = p.marks_published_at !== null
  const totalOf = (member: string) => p.totals.find((x) => x.member_id === member)
  return (
    <Card testId="presentation-marks" as="section" aria-labelledby="presentation-marks-title" className="flex flex-col gap-3">
      <div data-testid="presentation-marks-head" className="flex flex-wrap items-center justify-between gap-2">
        <div data-testid="presentation-marks-heading" className="flex flex-wrap items-center gap-2">
          <h3 id="presentation-marks-title" data-testid="presentation-marks-title" className="text-title-3">
            {t('presentations.marks.title')}
          </h3>
          <Badge testId="presentation-marks-state" tone={published ? 'success' : 'neutral'}>
            {published ? t('presentations.marks.published') : t('presentations.marks.draft')}
          </Badge>
        </div>
        {!readOnly && (
          <Button
            testId="presentation-marks-publish"
            size="sm"
            variant={published ? 'secondary' : 'dark'}
            icon={published ? 'eyeOff' : 'eye'}
            disabled={changed.length > 0 || (!published && p.marks.length === 0)}
            loading={publish.isPending}
            onClick={() => publish.mutate(!published)}
          >
            {published ? t('presentations.marks.unpublish') : t('presentations.marks.publish')}
          </Button>
        )}
      </div>
      <p data-testid="presentation-marks-hint" className="text-caption text-fg-muted">
        {published ? t('presentations.marks.publishedHint') : t('presentations.marks.draftHint')}
      </p>
      {p.assignees.length === 0 ? (
        <p data-testid="presentation-marks-no-students" className="text-body-sm text-fg-muted">
          {t('presentations.marks.noStudents')}
        </p>
      ) : p.categories.length === 0 ? (
        <p data-testid="presentation-marks-no-categories" className="text-body-sm text-fg-muted">
          {t('presentations.marks.noCategories')}
        </p>
      ) : (
        <ul data-testid="presentation-marks-list" className="flex flex-col gap-3">
          {p.assignees.map((a) => {
            const x = totalOf(a.member_id)
            const away = Boolean(a.status && a.status !== 'active')
            return (
              <li key={a.member_id} data-testid={`presentation-marks-${a.member_id}`} className="flex flex-col gap-2.5 rounded-xl border border-border p-3">
                <div data-testid={`presentation-marks-${a.member_id}-head`} className="flex flex-wrap items-center justify-between gap-2">
                  <span data-testid={`presentation-marks-${a.member_id}-who`} className="inline-flex min-w-0 items-center gap-2">
                    <Avatar testId={`presentation-marks-${a.member_id}-avatar`} name={a.name} toneKey={a.member_id} size={28} />
                    <span data-testid={`presentation-marks-${a.member_id}-name`} dir="auto" className="min-w-0 break-words text-body font-semibold">
                      {a.name}
                    </span>
                    {away && (
                      <Badge testId={`presentation-marks-${a.member_id}-removed`} tone="warning">
                        {t('presentations.group.removed')}
                      </Badge>
                    )}
                  </span>
                  <span data-testid={`presentation-marks-${a.member_id}-total`} className="text-body font-semibold tabular-nums">
                    {t('presentations.marks.total', { total: x?.total != null ? fmt.number(x.total, { maximumFractionDigits: 2 }) : '—', max: fmt.number(p.max_total, { maximumFractionDigits: 2 }) })}
                  </span>
                </div>
                <div data-testid={`presentation-marks-${a.member_id}-cells`} className="grid gap-2.5 [grid-template-columns:repeat(auto-fit,minmax(9.5rem,1fr))]">
                  {p.categories.map((c) => {
                    const cell = state.find((s) => s.member === a.member_id && s.category === c.id)
                    return (
                      <Input
                        key={c.id}
                        testId={`presentation-mark-${a.member_id}-${c.id}`}
                        label={t('presentations.marks.cell', { category: c.name, max: points(c.max_points) })}
                        inputMode="decimal"
                        value={textOf(a.member_id, c.id)}
                        disabled={readOnly || away}
                        error={cell?.bad ? t('presentations.marks.cellError', { max: points(c.max_points) }) : undefined}
                        onChange={(e) => setDraft((d) => ({ ...d, [cellKey(a.member_id, c.id)]: e.target.value }))}
                      />
                    )
                  })}
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {!readOnly && p.assignees.length > 0 && p.categories.length > 0 && (
        <div data-testid="presentation-marks-actions" className="flex flex-wrap items-center gap-3">
          <Button testId="presentation-marks-save" size="sm" disabled={changed.length === 0 || invalid} loading={save.isPending} onClick={() => save.mutate()}>
            {t('presentations.marks.save')}
          </Button>
          {changed.length > 0 && (
            <span data-testid="presentation-marks-unsaved" className="text-caption text-fg-muted">
              {t('presentations.marks.unsaved')}
            </span>
          )}
        </div>
      )}
      {save.isError && (
        <div data-testid="presentation-marks-failed">
          <FormError testId="presentation-marks-error" message={t(errorMessageKey(save.error, PRESENTATION_ERRORS))} />
        </div>
      )}
    </Card>
  )
}
