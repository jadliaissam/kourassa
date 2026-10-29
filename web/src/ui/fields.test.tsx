import { fireEvent, render, screen } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Checkbox } from './Checkbox'
import { Input } from './Input'
import { Select } from './Select'

test('input is labelled, forwards props and derives part ids', () => {
  const onChange = vi.fn()
  const { container } = render(
    <Input testId="login-email" label="Email" hint="Your work address" type="email" onChange={onChange} />,
  )
  const input = screen.getByLabelText('Email')
  expect(input).toBe(screen.getByTestId('login-email'))
  expect(input).toHaveAttribute('type', 'email')
  fireEvent.change(input, { target: { value: 'a@b.test' } })
  expect(onChange).toHaveBeenCalledOnce()
  expect(screen.getByTestId('login-email-hint')).toHaveTextContent('Your work address')
  expect(input).toHaveAccessibleDescription('Your work address')
  expect(screen.getByTestId('login-email-field')).toBeInTheDocument()
  expect(screen.getByTestId('login-email-label')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('input error replaces the hint and marks the field invalid', () => {
  const { container } = render(<Input testId="login-password" label="Password" hint="hint" error="Too short" />)
  const input = screen.getByTestId('login-password')
  expect(input).toHaveAttribute('aria-invalid', 'true')
  expect(input).toHaveAccessibleDescription('Too short')
  expect(screen.getByTestId('login-password-error')).toHaveAttribute('role', 'alert')
  expect(screen.queryByTestId('login-password-hint')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('select renders options with derived ids and reports changes', () => {
  const onChange = vi.fn()
  const { container } = render(
    <Select
      testId="org-locale"
      label="Language"
      placeholder="Choose…"
      options={[
        { value: 'fr', label: 'Français' },
        { value: 'ar', label: 'العربية' },
      ]}
      defaultValue=""
      onChange={onChange}
    />,
  )
  const select = screen.getByLabelText('Language')
  expect(select).toBe(screen.getByTestId('org-locale'))
  expect(screen.getByTestId('org-locale-option-empty')).toHaveTextContent('Choose…')
  expect(screen.getByTestId('org-locale-option-ar')).toHaveTextContent('العربية')
  fireEvent.change(select, { target: { value: 'fr' } })
  expect(onChange).toHaveBeenCalledOnce()
  expect(select).toHaveValue('fr')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('select error is announced', () => {
  render(<Select testId="org-locale" label="Language" options={[]} error="Required" />)
  expect(screen.getByTestId('org-locale')).toHaveAccessibleDescription('Required')
})

test('checkbox toggles through its label', () => {
  const onChange = vi.fn()
  const { container } = render(<Checkbox testId="login-remember" label="Remember me" hint="Not on shared devices" onChange={onChange} />)
  const box = screen.getByLabelText('Remember me')
  expect(box).toBe(screen.getByTestId('login-remember'))
  expect(box).toHaveAttribute('type', 'checkbox')
  fireEvent.click(screen.getByTestId('login-remember-label'))
  expect(box).toBeChecked()
  expect(onChange).toHaveBeenCalledOnce()
  expect(box).toHaveAccessibleDescription('Not on shared devices')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})
