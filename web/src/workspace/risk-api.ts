// The professor's side of the at-risk flags (M11-T03b; backend: internal/risk,
// docs/specs/early-warning.md): the rules (a class switch, four rules with
// their thresholds), the flags per member with their reasons, numbers and
// records, and the snoozes. Flags are professor-only: no student route exists.
// No realtime event goes out for them (the class's topic reaches students), so
// every screen refetches after its own save, snooze or lift.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'

export const RISK_RULES = ['absences', 'deadlines', 'grades', 'silence'] as const
export type RiskRule = (typeof RISK_RULES)[number]

export interface RiskRuleSet {
  absences: { on: boolean; count: number; rate: number }
  deadlines: { on: boolean; count: number }
  grades: { on: boolean; drop: number }
  silence: { on: boolean; days: number }
}

/** The thresholds each rule takes, in screen order, with the server's inclusive ranges. */
export const RISK_FIELDS: Record<RiskRule, { field: string; min: number; max: number }[]> = {
  absences: [
    { field: 'count', min: 1, max: 50 },
    { field: 'rate', min: 0, max: 100 },
  ],
  deadlines: [{ field: 'count', min: 1, max: 50 }],
  grades: [{ field: 'drop', min: 0, max: 20 }],
  silence: [{ field: 'days', min: 1, max: 180 }],
}

export interface RiskSettings {
  enabled: boolean
  rules: RiskRuleSet
  updated_at: string | null
}

export const SNOOZE_DAYS = 14
export const NOTE_MAX = 500

export interface RiskRecord {
  kind: 'session' | 'lab' | 'assignment' | 'column' | 'activity' | 'joined'
  id?: string
  title?: string
  at: string
  value?: number
}

export interface RiskFlag {
  rule: RiskRule
  reasons: string[]
  numbers: Record<string, number>
  records: RiskRecord[]
}

export interface RiskSnooze {
  rule: RiskRule
  until: string
  note: string | null
}

export interface MemberRisk {
  member_id: string
  flags: RiskFlag[]
  snoozed: RiskSnooze[]
}

export interface ClassRisk {
  enabled: boolean
  rules: RiskRuleSet
  server_time: string
  members: MemberRisk[]
}

export const riskKeys = {
  all: (classId: string) => ['classes', 'risk', classId] as const,
  rules: (classId: string) => ['classes', 'risk', classId, 'rules'] as const,
  flags: (classId: string) => ['classes', 'risk', classId, 'flags'] as const,
}

const base = (classId: string) => `/app/classes/${encodeURIComponent(classId)}`

export const riskRulesQuery = (classId: string) =>
  queryOptions({
    queryKey: riskKeys.rules(classId),
    queryFn: async ({ signal }) => (await api.get<{ risk: RiskSettings; defaults: RiskRuleSet }>(`${base(classId)}/risk-rules`, { signal })).risk,
  })

/** Every active member with a visible flag or a live snooze (by member id; never ranked). */
export const riskQuery = (classId: string, enabled = true) =>
  queryOptions({
    queryKey: riskKeys.flags(classId),
    queryFn: async ({ signal }) => await api.get<ClassRisk>(`${base(classId)}/risk`, { signal }),
    enabled,
  })

/** Saves the switch and/or the whole rule set (an absent field is kept); every flags read is refetched. */
export async function saveRiskRules(qc: QueryClient, classId: string, change: { enabled?: boolean; rules?: RiskRuleSet }) {
  const { risk } = await api.put<{ risk: RiskSettings }>(`${base(classId)}/risk-rules`, change)
  qc.setQueryData(riskKeys.rules(classId), risk)
  await qc.invalidateQueries({ queryKey: riskKeys.all(classId) })
  return risk
}

const snoozeUrl = (classId: string, memberId: string, rule: RiskRule) =>
  `${base(classId)}/members/${encodeURIComponent(memberId)}/risk/${rule}/snooze`

/** Snoozes one flag for 14 days with an optional note (trimmed by the server); the flags are read again. */
export async function snoozeFlag(qc: QueryClient, classId: string, memberId: string, rule: RiskRule, note: string) {
  const body = note.trim() === '' ? {} : { note }
  await api.put(snoozeUrl(classId, memberId, rule), body)
  await qc.invalidateQueries({ queryKey: riskKeys.flags(classId) })
}

export async function liftSnooze(qc: QueryClient, classId: string, memberId: string, rule: RiskRule) {
  await api.delete(snoozeUrl(classId, memberId, rule))
  await qc.invalidateQueries({ queryKey: riskKeys.flags(classId) })
}

/** Arabic-Indic digits as Latin ones. */
const latinDigits = (v: string) => v.replace(/[٠-٩۰-۹]/g, (d) => String(d.charCodeAt(0) & 0xf))

/** A typed threshold: a whole number in [min, max], or NaN. */
export function parseThreshold(draft: string, min: number, max: number): number {
  const v = latinDigits(draft.trim())
  if (!/^\d+$/.test(v)) return Number.NaN
  const n = Number(v)
  return n >= min && n <= max ? n : Number.NaN
}
