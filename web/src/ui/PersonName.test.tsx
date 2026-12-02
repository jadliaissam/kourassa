import { render, screen } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { PersonName } from './PersonName'

const renderName = (locale: 'fr' | 'ar', nameAr?: string | null) =>
  render(
    <I18nProvider initialLocale={locale}>
      <p data-testid="who-line" dir="rtl">
        <PersonName testId="who" name="Amina Benali" nameAr={nameAr} />
      </p>
    </I18nProvider>,
  )

test('the name is isolated in a <bdi> (a Latin name inside Arabic text keeps its order)', () => {
  renderName('fr')
  const el = screen.getByTestId('who')
  expect(el.tagName).toBe('BDI')
  expect(el).toHaveTextContent('Amina Benali')
})

test('the Arabic interface picks the Arabic name, falling back to the Latin one', () => {
  const { unmount } = renderName('ar', 'أمينة بنعلي')
  expect(screen.getByTestId('who')).toHaveTextContent('أمينة بنعلي')
  unmount()
  renderName('ar', null)
  expect(screen.getByTestId('who')).toHaveTextContent('Amina Benali')
})

test('the French interface ignores the Arabic name', () => {
  renderName('fr', 'أمينة بنعلي')
  expect(screen.getByTestId('who')).toHaveTextContent('Amina Benali')
})
