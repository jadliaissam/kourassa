// The hand-rolled charts (UX0-T07; no chart library, ROADMAP §2.7). Pages
// import them from here. `npm run budget` measures this module alone (about
// 2.6 KB gzip at introduction): above 5 KB it must be imported lazily.
export { BarChart, type BarDatum } from './BarChart'
export { Histogram, type HistogramBin } from './Histogram'
export { HBarList, type HBarItem } from './HBarList'
export { hbarTone, type HBarTone } from './chart-math'
export { RingTimer, type RingTimerSize } from './RingTimer'
export { Sparkline } from './Sparkline'
