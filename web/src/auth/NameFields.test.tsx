import { fireEvent, render, screen } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { NameFields } from './NameFields'
import { nameErrors } from './name-errors'
import { ApiError } from '../api/client'

const setup = (locale: 'fr' | 'ar', props: Partial<Parameters<typeof NameFields>[0]> = {}) =>
  render(
    <I18nProvider initialLocale={locale}>
      <NameFields testId="n" latin="" arabic="" onLatin={() => undefined} onArabic={() => undefined} {...props} />
    </I18nProvider>,
  )

const order = () => [...screen.getByTestId('n-fields').querySelectorAll('input')].map((i) => i.dataset.testid)

test('the French interface asks the Latin name first, the Arabic interface the Arabic name first', () => {
  const { unmount } = setup('fr')
  expect(order()).toEqual(['n', 'n-ar'])
  unmount()
  setup('ar')
  expect(order()).toEqual(['n-ar', 'n'])
})

test('the Latin field is required, the Arabic one optional, each in its own direction', () => {
  const { container } = setup('fr')
  expect(screen.getByTestId('n')).toBeRequired()
  expect(screen.getByTestId('n')).toHaveAttribute('dir', 'ltr')
  expect(screen.getByTestId('n-ar')).not.toBeRequired()
  expect(screen.getByTestId('n-ar')).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('n-ar-label')).toHaveTextContent('facultatif')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('each field reports its own change', () => {
  const onLatin = vi.fn()
  const onArabic = vi.fn()
  setup('fr', { onLatin, onArabic })
  fireEvent.change(screen.getByTestId('n'), { target: { value: 'Amina' } })
  fireEvent.change(screen.getByTestId('n-ar'), { target: { value: 'أمينة' } })
  expect(onLatin).toHaveBeenCalledWith('Amina')
  expect(onArabic).toHaveBeenCalledWith('أمينة')
})

test('per-script errors show under their own field, in the interface language', () => {
  setup('fr', { errors: { latin: 'names.error.name_not_latin', arabic: 'names.error.name_ar_not_arabic' } })
  expect(screen.getByTestId('n-error')).toHaveTextContent('lettres latines')
  expect(screen.getByTestId('n-ar-error')).toHaveTextContent('lettres arabes')
})

test('the Arabic copy exists for every name error code', () => {
  setup('ar', { errors: { latin: 'names.error.invalid_name', arabic: 'names.error.invalid_name_ar' } })
  expect(screen.getByTestId('n-error')).toHaveTextContent('اللاتينية')
  expect(screen.getByTestId('n-ar-error')).toHaveTextContent('بالعربية')
})

test('the server codes map to their field; other codes to none', () => {
  const err = (code: string) => new ApiError(400, code, code)
  expect(nameErrors(err('invalid_name')).latin).toBe('names.error.invalid_name')
  expect(nameErrors(err('invalid_display_name')).latin).toBe('names.error.invalid_name')
  expect(nameErrors(err('name_not_latin')).latin).toBe('names.error.name_not_latin')
  expect(nameErrors(err('invalid_name_ar')).arabic).toBe('names.error.invalid_name_ar')
  expect(nameErrors(err('name_ar_not_arabic')).arabic).toBe('names.error.name_ar_not_arabic')
  expect(nameErrors(err('invalid_phone'))).toEqual({})
  expect(nameErrors(new Error('x'))).toEqual({})
})
