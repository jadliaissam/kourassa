// The risk icons of a students row (UX4-T08) in Arabic: the accessible name, the
// text direction and the tooltip's place, plus the touch spacing of the icons.
import { fireEvent, render, screen } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MemberRisk } from '../workspace/risk-api'
import { RiskCell } from './StudentsShared'

const RISK: MemberRisk = {
  member_id: 'm1',
  flags: [{ rule: 'absences', reasons: ['count'], numbers: { absent: 3, count: 2 }, records: [{ kind: 'session', id: 's1', at: '2026-11-03T09:00:00Z' }] }],
  snoozed: [{ rule: 'silence', until: '2026-12-04T10:00:00Z', note: null }],
}

afterEach(() => {
  vi.restoreAllMocks()
  document.documentElement.dir = ''
})

test('Arabic: names in Arabic with the locale list separator, a right-to-left tooltip kept inside the viewport', () => {
  document.documentElement.dir = 'rtl'
  Object.defineProperty(document.documentElement, 'clientWidth', { value: 400, configurable: true })
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(200)
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(80)
  const { container } = render(
    <I18nProvider initialLocale="ar">
      <div data-testid="rtl-wrap" dir="rtl">
        <RiskCell member={{ id: 'm1' }} risk={RISK} />
      </div>
    </I18nProvider>,
  )
  const icon = screen.getByTestId('students-risk-m1-flag-absences-trigger')
  const name = icon.getAttribute('aria-label')!
  expect(name).toContain('الغياب')
  expect(name).toContain('،') // the Arabic list comma, not a French "et" or ";"
  expect(name).not.toMatch(/Absences|;/)
  vi.spyOn(icon, 'getBoundingClientRect').mockReturnValue({ left: 360, right: 388, top: 100, bottom: 128, width: 28, height: 28, x: 360, y: 100, toJSON: () => ({}) })
  icon.style.direction = 'rtl'
  fireEvent.focus(icon)
  const panel = screen.getByTestId('students-risk-m1-flag-absences-panel')
  // Physical left = min(374 - 100, 400 - 200 - 8) = 192; from the right edge (inline-start in RTL): 400 - 192 - 200 = 8.
  expect(panel.style.insetInlineStart).toBe('8px')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('touch: the icons are 28px with 20px between (gap-5): 48px apart, so their 48px hit areas never overlap', () => {
  render(
    <I18nProvider initialLocale="fr">
      <RiskCell member={{ id: 'm1' }} risk={RISK} />
    </I18nProvider>,
  )
  expect(screen.getByTestId('students-risk-m1')).toHaveClass('pointer-coarse:gap-5')
  expect(screen.getByTestId('students-risk-m1-flag-absences-trigger')).toHaveClass('size-7', 'pointer-coarse:before:min-h-12', 'pointer-coarse:before:min-w-12')
})
