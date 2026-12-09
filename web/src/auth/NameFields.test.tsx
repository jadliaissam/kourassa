import { fireEvent, render, screen } from '@testing-library/react'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { NameFields } from './NameFields'
import { hasNameErrors, nameErrors } from './name-errors'
import { namePartsBody, namePartsGuessed, namePartsOf, splitFullName, EMPTY_NAME_PARTS } from './name-parts'
import { ApiError } from '../api/client'

const setup = (locale: 'fr' | 'ar', props: Partial<Parameters<typeof NameFields>[0]> = {}) =>
  render(
    <I18nProvider initialLocale={locale}>
      <NameFields testId="n" value={EMPTY_NAME_PARTS} onChange={() => undefined} {...props} />
    </I18nProvider>,
  )

const order = () => [...screen.getByTestId('n-fields').querySelectorAll('input')].map((i) => i.dataset.testid)

test('the French interface asks the Latin pair first, the Arabic interface the Arabic pair first', () => {
  const { unmount } = setup('fr')
  expect(order()).toEqual(['n-first', 'n-last', 'n-ar-first', 'n-ar-last'])
  unmount()
  setup('ar')
  expect(order()).toEqual(['n-ar-first', 'n-ar-last', 'n-first', 'n-last'])
})

test('the Latin pair is required, the Arabic pair optional, each in its own direction', () => {
  const { container } = setup('fr')
  for (const id of ['n-first', 'n-last']) {
    expect(screen.getByTestId(id)).toBeRequired()
    expect(screen.getByTestId(id)).toHaveAttribute('dir', 'ltr')
  }
  expect(screen.getByTestId('n-first')).toHaveAttribute('autocomplete', 'given-name')
  expect(screen.getByTestId('n-last')).toHaveAttribute('autocomplete', 'family-name')
  for (const id of ['n-ar-first', 'n-ar-last']) {
    expect(screen.getByTestId(id)).not.toBeRequired()
    expect(screen.getByTestId(id)).toHaveAttribute('dir', 'rtl')
    expect(screen.getByTestId(id)).toHaveAttribute('lang', 'ar')
  }
  expect(screen.getByTestId('n-ar-first-label')).toHaveTextContent('facultatif')
  expect(screen.getByTestId('n-ar-last-hint')).toHaveTextContent('les deux champs arabes ou aucun')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('each field reports the whole value with its own change', () => {
  const onChange = vi.fn()
  setup('fr', { onChange, value: { first: 'A', last: 'B', firstAr: '', lastAr: '' } })
  fireEvent.change(screen.getByTestId('n-first'), { target: { value: 'Amina' } })
  expect(onChange).toHaveBeenLastCalledWith({ first: 'Amina', last: 'B', firstAr: '', lastAr: '' })
  fireEvent.change(screen.getByTestId('n-ar-last'), { target: { value: 'بنعلي' } })
  expect(onChange).toHaveBeenLastCalledWith({ first: 'A', last: 'B', firstAr: '', lastAr: 'بنعلي' })
})

test('per-part errors show under their own field, in the interface language', () => {
  setup('fr', { errors: { first: 'names.error.first_name_not_latin', lastAr: 'names.error.last_name_ar_not_arabic' } })
  expect(screen.getByTestId('n-first-error')).toHaveTextContent('lettres latines')
  expect(screen.queryByTestId('n-last-error')).not.toBeInTheDocument()
  expect(screen.getByTestId('n-ar-last-error')).toHaveTextContent('lettres arabes')
  expect(screen.queryByTestId('n-ar-first-error')).not.toBeInTheDocument()
})

test('the Arabic copy exists for the name errors', () => {
  setup('ar', { errors: { last: 'names.error.invalid_last_name', firstAr: 'names.error.invalid_first_name_ar' } })
  expect(screen.getByTestId('n-last-error')).toHaveTextContent('اللاتينية')
  expect(screen.getByTestId('n-ar-first-error')).toHaveTextContent('بالعربية')
})

test('the guessed hint shows only when asked', () => {
  const { unmount } = setup('fr')
  expect(screen.queryByTestId('n-guessed')).not.toBeInTheDocument()
  unmount()
  setup('fr', { guessed: true })
  expect(screen.getByTestId('n-guessed')).toHaveTextContent('automatiquement')
})

test('the server codes map to their field; other codes to none', () => {
  const err = (code: string) => new ApiError(400, code, code)
  expect(nameErrors(err('invalid_first_name')).first).toBe('names.error.invalid_first_name')
  expect(nameErrors(err('first_name_not_latin')).first).toBe('names.error.first_name_not_latin')
  expect(nameErrors(err('invalid_last_name')).last).toBe('names.error.invalid_last_name')
  expect(nameErrors(err('last_name_not_latin')).last).toBe('names.error.last_name_not_latin')
  expect(nameErrors(err('invalid_first_name_ar')).firstAr).toBe('names.error.invalid_first_name_ar')
  expect(nameErrors(err('first_name_ar_not_arabic')).firstAr).toBe('names.error.first_name_ar_not_arabic')
  expect(nameErrors(err('invalid_last_name_ar')).lastAr).toBe('names.error.invalid_last_name_ar')
  expect(nameErrors(err('last_name_ar_not_arabic')).lastAr).toBe('names.error.last_name_ar_not_arabic')
  expect(nameErrors(err('invalid_name')).last).toBe('names.error.invalid_name')
  expect(nameErrors(err('invalid_display_name')).last).toBe('names.error.invalid_name')
  expect(nameErrors(err('invalid_name_ar')).lastAr).toBe('names.error.invalid_name_ar')
  expect(nameErrors(err('invalid_phone'))).toEqual({})
  expect(hasNameErrors(nameErrors(err('invalid_phone')))).toBe(false)
  expect(nameErrors(new Error('x'))).toEqual({})
})

test('a full name is split: the last token is the last name, a single token a first name', () => {
  expect(splitFullName('  Amina   El Benali ')).toEqual({ first: 'Amina El', last: 'Benali' })
  expect(splitFullName('Amina')).toEqual({ first: 'Amina', last: '' })
  expect(splitFullName('')).toEqual({ first: '', last: '' })
  const full = { display_name: 'Amina Benali', display_name_ar: 'أمينة بنعلي' }
  expect(namePartsOf(full)).toEqual({ first: 'Amina', last: 'Benali', firstAr: 'أمينة', lastAr: 'بنعلي' })
  expect(namePartsGuessed(full)).toBe(true)
  const stored = { ...full, first_name: 'Amina', last_name: 'Ben Ali', first_name_ar: 'أمينة', last_name_ar: 'بن علي' }
  expect(namePartsOf(stored).last).toBe('Ben Ali')
  expect(namePartsGuessed(stored)).toBe(false)
  expect(namePartsGuessed({ display_name: 'Amina Benali', first_name: 'Amina', last_name: 'Benali' })).toBe(false)
})

test('the request body carries the parts; an empty Arabic pair is cleared or left out', () => {
  const p = { first: ' Amina ', last: 'Benali', firstAr: '', lastAr: '' }
  expect(namePartsBody(p)).toEqual({ first_name: 'Amina', last_name: 'Benali', first_name_ar: '', last_name_ar: '' })
  expect(namePartsBody(p, true)).toEqual({ first_name: 'Amina', last_name: 'Benali' })
})
