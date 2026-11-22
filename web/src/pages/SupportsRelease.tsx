// The release controls of one section or chapter on the Supports screen (M2-T06,
// M10-T06b, UX6-T02): hidden, visible now, a date in the org's zone, or after
// an item. Used inline on a desktop and in the phone's bottom sheet; both keep
// the test ids `materials-node-<id>-*`.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { releaseKey, RELEASE_ERRORS } from './supports-release'
import { wallClock } from '../workspace/attendance-api'
import {
  materialsKey,
  setRelease,
  type Prerequisite,
  type ReleaseInput,
  type ReleaseMode,
  type SupportsNode,
} from '../workspace/materials-api'

interface ReleaseControlsProps {
  classId: string
  node: SupportsNode
  timeZone: string
  readOnly: boolean
  prerequisites: Prerequisite[]
}

/** The mode select and, for a date or an item, its fields and Save. */
export function ReleaseControls({ classId, node, timeZone, readOnly, prerequisites }: ReleaseControlsProps) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const id = `materials-node-${node.id}`
  const [mode, setMode] = useState<ReleaseMode>(node.release.mode)
  const saved = node.release.opens_at ? wallClock(node.release.opens_at, timeZone) : ''
  // Separate dates: a scheduled date never becomes an after_item "not before".
  const [date, setDate] = useState(node.release.mode === 'after_item' ? '' : saved)
  const [notBefore, setNotBefore] = useState(node.release.mode === 'after_item' ? saved : '')
  const [prereq, setPrereq] = useState(node.release.prerequisite_item_id ?? '')
  const save = useMutation({
    mutationFn: (next: ReleaseInput) => setRelease(qc, classId, node.id, next),
    onError: (_err, next) => {
      // An immediate mode goes back to what the server has (the error says why); a
      // date or item picker stays open so the professor can correct and retry.
      if (next.mode !== 'scheduled' && next.mode !== 'after_item') setMode(node.release.mode)
      void qc.invalidateQueries({ queryKey: materialsKey(classId) })
    },
  })
  const options = prerequisites.map((p) => ({ value: p.id, label: p.title, group: p.group as string | undefined }))
  // The saved prerequisite stays choosable even if its section is not listed now.
  if (node.release.prerequisite_item_id && !options.some((o) => o.value === node.release.prerequisite_item_id)) {
    options.unshift({ value: node.release.prerequisite_item_id, label: node.release.prerequisite_title ?? '', group: undefined })
  }
  return (
    <div data-testid={`${id}-controls-wrap`} className="flex flex-col gap-2">
      <div data-testid={`${id}-controls`} className="grid gap-2 sm:grid-cols-[minmax(0,14rem)_minmax(0,16rem)_minmax(0,16rem)_auto] sm:items-end">
        <Select
          testId={`${id}-mode`}
          label={t('materials.mode')}
          value={mode}
          disabled={readOnly || save.isPending}
          onChange={(e) => {
            const next = e.target.value as ReleaseMode
            setMode(next)
            // Hidden and visible apply at once; a date or an item waits for its value.
            if (next !== 'scheduled' && next !== 'after_item') save.mutate({ mode: next })
          }}
          options={[
            { value: 'hidden', label: t('materials.mode.hidden') },
            { value: 'visible', label: t('materials.mode.visible') },
            { value: 'scheduled', label: t('materials.mode.scheduled') },
            { value: 'after_item', label: t('materials.mode.afterItem') },
          ]}
        />
        {mode === 'scheduled' && (
          <>
            <Input testId={`${id}-date`} label={t('materials.opensAt', { zone: timeZone })} type="datetime-local" value={date} disabled={readOnly} onChange={(e) => setDate(e.target.value)} />
            <Button testId={`${id}-save`} size="sm" disabled={readOnly || !date} loading={save.isPending} onClick={() => save.mutate({ mode: 'scheduled', date })}>
              {t('common.save')}
            </Button>
          </>
        )}
        {mode === 'after_item' && (
          <>
            <Select
              testId={`${id}-prerequisite`}
              label={t('materials.prerequisite')}
              value={prereq}
              disabled={readOnly || save.isPending}
              placeholder={t('materials.prerequisite.placeholder')}
              hint={options.length === 0 ? t('materials.prerequisite.none') : undefined}
              onChange={(e) => setPrereq(e.target.value)}
              options={options}
            />
            <Input
              testId={`${id}-date`}
              label={t('materials.notBefore', { zone: timeZone })}
              type="datetime-local"
              value={notBefore}
              disabled={readOnly || save.isPending}
              onChange={(e) => setNotBefore(e.target.value)}
            />
            <Button
              testId={`${id}-save`}
              size="sm"
              disabled={readOnly || !prereq}
              loading={save.isPending}
              onClick={() => save.mutate({ mode: 'after_item', prerequisite: prereq, date: notBefore })}
            >
              {t('common.save')}
            </Button>
          </>
        )}
      </div>
      {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, RELEASE_ERRORS))} />}
    </div>
  )
}

const KIND_ICONS: Record<string, IconName> = { page: 'file', file: 'paperclip', video: 'video', link: 'link' }

/** A node's items: how many of the class's students marked each done, and when last. */
export function ItemsList({ node, students }: { node: SupportsNode; students: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (node.items.length === 0) return null
  return (
    <ul data-testid={`materials-node-${node.id}-progress`} className="flex flex-col divide-y divide-border rounded-xl border border-border bg-surface text-body-sm">
      {node.items.map((it) => (
        <li key={it.id} data-testid={`materials-item-${it.id}`} className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
          <Icon testId={`materials-item-${it.id}-kind`} name={KIND_ICONS[it.kind] ?? 'file'} size={15} className="shrink-0 text-fg-muted" />
          <span data-testid={`materials-item-${it.id}-title`} dir="auto" className="min-w-0 flex-1 truncate">
            {it.title}
          </span>
          <span data-testid={`materials-item-${it.id}-done`} className="shrink-0 text-caption text-fg-muted tabular-nums">
            {t('materials.progress.done', { done: it.done, total: students })}
          </span>
          {it.done_pct !== null && (
            <span data-testid={`materials-item-${it.id}-pct`} className="w-10 shrink-0 text-end text-caption font-medium tabular-nums">
              {fmt.number(it.done_pct)} %
            </span>
          )}
          {it.last_done_at && (
            <span data-testid={`materials-item-${it.id}-last`} className="shrink-0 text-caption text-fg-muted">
              {t('materials.lastDone', { when: fmt.relative(it.last_done_at) })}
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}

interface NodePanelProps extends ReleaseControlsProps {
  /** Show or hide this section (or chapter) and what is under it, after a confirmation. */
  onBulk: (mode: 'visible' | 'hidden') => void
  isSection: boolean
}

/** One node's release controls and its bulk show / hide (inline on a desktop, in the sheet on a phone). */
export function NodePanel({ onBulk, isSection, ...controls }: NodePanelProps) {
  const { t } = useI18n()
  const id = `materials-node-${controls.node.id}`
  return (
    <div data-testid={`${id}-panel`} className="flex flex-col gap-3">
      <ReleaseControls key={releaseKey(controls.node)} {...controls} />
      <div data-testid={`${id}-bulk`} className="flex flex-wrap gap-2">
        <Button testId={`${id}-show-all`} size="sm" variant="secondary" disabled={controls.readOnly} onClick={() => onBulk('visible')}>
          {isSection ? t('materials.bulk.showSection') : t('materials.bulk.showChapter')}
        </Button>
        <Button testId={`${id}-hide-all`} size="sm" variant="secondary" disabled={controls.readOnly} onClick={() => onBulk('hidden')}>
          {isSection ? t('materials.bulk.hideSection') : t('materials.bulk.hideChapter')}
        </Button>
      </div>
    </div>
  )
}
