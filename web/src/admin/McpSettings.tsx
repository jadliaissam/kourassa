// The AI connector's "Réglages" tab (MCP-T04; spec docs/specs/mcp.md "Rate
// limiting", "Usage dashboard and alerts", "As built (MCP-T03)"): the kill
// switch (saved at once, confirmed when turning it off), then the global
// limits and the alert settings (one save), with the effective capacity.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { mcpAdminKeys, mcpSettingsQuery, parseLimit, putMcpSettings, type McpSettings } from './mcp-api'
import { ConfirmModal, FormError } from './period-ui'

export function McpSettingsTab() {
  const { t } = useI18n()
  const settings = useQuery(mcpSettingsQuery)
  if (settings.isPending) return <SkeletonText testId="mcp-settings-loading" lines={6} />
  if (settings.isError) return <FormError testId="mcp-settings-error" message={t(errorMessageKey(settings.error))} />
  return (
    <div data-testid="mcp-settings" className="flex flex-col gap-4">
      <KillSwitch settings={settings.data} />
      <SettingsForm settings={settings.data} />
    </div>
  )
}

function useSaveSettings(onSaved?: () => void) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  return useMutation({
    mutationFn: putMcpSettings,
    onSuccess: (s) => {
      qc.setQueryData(mcpAdminKeys.settings, s)
      toast.push({ kind: 'success', message: t('mcp.settings.saved') })
      onSaved?.()
    },
  })
}

function KillSwitch({ settings: s }: { settings: McpSettings }) {
  const { t } = useI18n()
  const toast = useToast()
  const [confirm, setConfirm] = useState(false)
  const save = useSaveSettings(() => setConfirm(false))
  const set = (enabled: boolean) =>
    save.mutate({ ...s, enabled }, { onError: (err) => !confirm && toast.push({ kind: 'error', message: t(errorMessageKey(err)) }) })
  return (
    <Card testId="mcp-kill" as="section">
      <Switch
        testId="mcp-kill-switch"
        label={t('mcp.settings.enabled')}
        hint={t(s.enabled ? 'mcp.settings.enabledOn' : 'mcp.settings.enabledOff')}
        checked={s.enabled}
        disabled={save.isPending}
        onChange={(e) => (e.target.checked ? set(true) : setConfirm(true))}
      />
      <ConfirmModal
        testId="mcp-kill-confirm"
        open={confirm}
        title={t('mcp.settings.offTitle')}
        body={t('mcp.settings.offBody')}
        confirmLabel={t('mcp.settings.offConfirm')}
        pending={save.isPending}
        error={save.error ? t(errorMessageKey(save.error)) : undefined}
        onConfirm={() => set(false)}
        onClose={() => {
          setConfirm(false)
          save.reset()
        }}
      />
    </Card>
  )
}

type NumField = 'calls_per_minute' | 'calls_per_day' | 'writes_per_hour' | 'alert_warn_percent' | 'global_capacity_per_day'

function SettingsForm({ settings: s }: { settings: McpSettings }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [nums, setNums] = useState<Record<NumField, string>>({
    calls_per_minute: String(s.calls_per_minute),
    calls_per_day: String(s.calls_per_day),
    writes_per_hour: String(s.writes_per_hour),
    alert_warn_percent: String(s.alert_warn_percent),
    global_capacity_per_day: s.global_capacity_per_day == null ? '' : String(s.global_capacity_per_day),
  })
  const [flags, setFlags] = useState({
    alerts_enabled: s.alerts_enabled,
    alert_warning: s.alert_warning,
    alert_email: s.alert_email,
    alert_repeated_email: s.alert_repeated_email,
    alert_capacity_email: s.alert_capacity_email,
  })
  const save = useSaveSettings()
  const parsed = {
    calls_per_minute: parseLimit(nums.calls_per_minute),
    calls_per_day: parseLimit(nums.calls_per_day),
    writes_per_hour: parseLimit(nums.writes_per_hour),
    alert_warn_percent: parseLimit(nums.alert_warn_percent),
    global_capacity_per_day: nums.global_capacity_per_day.trim() === '' ? null : /^\d+$/.test(nums.global_capacity_per_day.trim()) ? Number(nums.global_capacity_per_day.trim()) : undefined,
  }
  const bad: Partial<Record<NumField, string>> = {}
  for (const f of ['calls_per_minute', 'calls_per_day', 'writes_per_hour'] as const) if (parsed[f] == null) bad[f] = t('mcp.settings.badLimit')
  const pct = parsed.alert_warn_percent
  if (pct == null || pct < 1 || pct > 100) bad.alert_warn_percent = t('mcp.settings.badPercent')
  const cap = parsed.global_capacity_per_day
  if (cap === undefined || (cap !== null && (cap < 1 || cap > 100_000_000))) bad.global_capacity_per_day = t('mcp.settings.badCapacity')
  const [tried, setTried] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (Object.keys(bad).length > 0 || save.isPending) return
    save.mutate({
      ...s,
      ...flags,
      calls_per_minute: parsed.calls_per_minute!,
      calls_per_day: parsed.calls_per_day!,
      writes_per_hour: parsed.writes_per_hour!,
      alert_warn_percent: pct!,
      global_capacity_per_day: cap ?? null,
    })
  }
  const num = (f: NumField, label: string, hint?: string) => (
    <div data-testid={`mcp-settings-${f.replaceAll('_', '-')}-wrap`} className="min-w-0 flex-[1_1_12rem]">
      <Input
        testId={`mcp-settings-${f.replaceAll('_', '-')}`}
        label={label}
        hint={hint}
        inputMode="numeric"
        dir="ltr"
        value={nums[f]}
        error={tried ? bad[f] : undefined}
        onChange={(e) => setNums({ ...nums, [f]: e.target.value })}
      />
    </div>
  )
  const flag = (f: keyof typeof flags, label: string, hint?: string, divider = true) => (
    <Switch
      testId={`mcp-settings-${f.replaceAll('_', '-')}`}
      label={label}
      hint={hint}
      divider={divider}
      checked={flags[f]}
      onChange={(e) => setFlags({ ...flags, [f]: e.target.checked })}
    />
  )
  return (
    <form data-testid="mcp-settings-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
      <Card testId="mcp-settings-limits" as="section">
        <h2 data-testid="mcp-settings-limits-title" className="text-heading">
          {t('mcp.settings.limitsTitle')}
        </h2>
        <p data-testid="mcp-settings-limits-hint" className="mb-3 text-sm text-fg-muted">
          {t('mcp.settings.limitsHint')}
        </p>
        <div data-testid="mcp-settings-limits-fields" className="flex flex-wrap gap-3">
          {num('calls_per_minute', t('mcp.limit.minute'))}
          {num('calls_per_day', t('mcp.limit.day'))}
          {num('writes_per_hour', t('mcp.limit.writesHour'))}
        </div>
      </Card>
      <Card testId="mcp-settings-alerts" as="section">
        <h2 data-testid="mcp-settings-alerts-title" className="mb-2 text-heading">
          {t('mcp.tab.alerts')}
        </h2>
        {flag('alerts_enabled', t('mcp.settings.alertsEnabled'), t('mcp.settings.alertsEnabledHint'), false)}
        {flag('alert_warning', t('mcp.settings.alertWarning'))}
        {flag('alert_email', t('mcp.settings.alertEmail'))}
        {flag('alert_repeated_email', t('mcp.settings.alertRepeated'))}
        {flag('alert_capacity_email', t('mcp.settings.alertCapacity'))}
        <div data-testid="mcp-settings-alert-fields" className="mt-3 flex flex-wrap gap-3">
          {num('alert_warn_percent', t('mcp.settings.warnPercent'))}
          {num('global_capacity_per_day', t('mcp.settings.capacity'), t('mcp.settings.capacityHint'))}
        </div>
        <p data-testid="mcp-settings-effective" className="mt-3 text-sm">
          {t('mcp.settings.effective', { value: fmt.number(s.effective_capacity_per_day ?? 0) })}
        </p>
      </Card>
      {save.error && <FormError testId="mcp-settings-save-error" message={t(errorMessageKey(save.error, { bad_settings: 'mcp.settings.badSettings' }))} />}
      <div data-testid="mcp-settings-actions" className="flex justify-end">
        <Button testId="mcp-settings-save" type="submit" loading={save.isPending}>
          {t('common.save')}
        </Button>
      </div>
    </form>
  )
}
