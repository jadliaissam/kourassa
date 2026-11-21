export type HBarTone = 'success' | 'warning' | 'danger'

/** The bar's share of the plot, in percent: (value − min) / (max − min), clamped; `floor` px keep an empty bar visible. */
export function share(value: number, min: number, max: number): number {
  if (!Number.isFinite(value) || max <= min) return 0
  return Math.min(100, Math.max(0, ((value - min) / (max - min)) * 100))
}

/** The tone a value takes with the thresholds. */
export function hbarTone(value: number, thresholds = { danger: 40, warning: 60 }): HBarTone {
  return value < thresholds.danger ? 'danger' : value < thresholds.warning ? 'warning' : 'success'
}
