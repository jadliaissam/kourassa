import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { PasswordInput } from './PasswordInput'

// M8-T08 (forms/autofill-sign-up-form): one password field people can reveal.
const wrap = (locale: 'fr' | 'ar') =>
  function Wrapper({ children }: { children: ReactNode }) {
    return <I18nProvider initialLocale={locale}>{children}</I18nProvider>
  }

test('the toggle shows and hides the password, its label saying what a press does', () => {
  const { container } = render(<PasswordInput testId="pw" label="Mot de passe" autoComplete="new-password" hint="10 caractères" />, { wrapper: wrap('fr') })
  const input = screen.getByLabelText('Mot de passe')
  const toggle = screen.getByTestId('pw-toggle')
  expect(input).toHaveAttribute('type', 'password')
  expect(input).toHaveAttribute('autocomplete', 'new-password')
  expect(input).toHaveAttribute('autocapitalize', 'off')
  expect(input).toHaveAttribute('spellcheck', 'false')
  expect(toggle).toHaveAttribute('type', 'button')
  expect(toggle).toHaveAccessibleName('Afficher le mot de passe')
  // The label changes, so no aria-pressed as well.
  expect(toggle).not.toHaveAttribute('aria-pressed')

  fireEvent.click(toggle)
  expect(input).toHaveAttribute('type', 'text')
  expect(toggle).toHaveAccessibleName('Masquer le mot de passe')
  fireEvent.click(toggle)
  expect(input).toHaveAttribute('type', 'password')
  expect(input).toHaveAccessibleDescription('10 caractères')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a submit hides the password again, so the browser still sees a password field', () => {
  const onSubmit = vi.fn((e: { preventDefault: () => void }) => e.preventDefault())
  render(
    <form data-testid="f" onSubmit={onSubmit}>
      <PasswordInput testId="pw" label="Mot de passe" />
      <button data-testid="go" type="submit">
        go
      </button>
    </form>,
    { wrapper: wrap('fr') },
  )
  fireEvent.click(screen.getByTestId('pw-toggle'))
  expect(screen.getByTestId('pw')).toHaveAttribute('type', 'text')
  // The toggle is type="button": it never submits the form.
  expect(onSubmit).not.toHaveBeenCalled()
  fireEvent.submit(screen.getByTestId('f'))
  expect(screen.getByTestId('pw')).toHaveAttribute('type', 'password')
})

test('Arabic labels', () => {
  render(<PasswordInput testId="pw" label="كلمة المرور" />, { wrapper: wrap('ar') })
  expect(screen.getByTestId('pw-toggle')).toHaveAccessibleName('إظهار كلمة المرور')
  fireEvent.click(screen.getByTestId('pw-toggle'))
  expect(screen.getByTestId('pw-toggle')).toHaveAccessibleName('إخفاء كلمة المرور')
})

test('in Arabic, a dir="ltr" password keeps its padding and its toggle on the same side', () => {
  render(
    <div data-testid="page" dir="rtl">
      <PasswordInput testId="pw" label="كلمة المرور" dir="ltr" />
    </div>,
    { wrapper: wrap('ar') },
  )
  const input = screen.getByTestId('pw')
  const control = screen.getByTestId('pw-control')
  // pe-12 on the input and end-0 on the toggle both resolve in the field's direction.
  expect(input).toHaveAttribute('dir', 'ltr')
  expect(control).toHaveAttribute('dir', 'ltr')
  expect(input).toHaveClass('pe-12')
  expect(screen.getByTestId('pw-end')).toHaveClass('end-0')
  expect(control).toContainElement(screen.getByTestId('pw-toggle'))
})

test('without a dir of its own, the field follows the page', () => {
  render(<PasswordInput testId="pw" label="Mot de passe" />, { wrapper: wrap('fr') })
  expect(screen.getByTestId('pw-control')).not.toHaveAttribute('dir')
})
