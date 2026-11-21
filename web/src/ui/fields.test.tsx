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
  // Not a live region (accessibility/accessible-error-announcement): focus on the field reads it.
  expect(screen.getByTestId('login-password-error')).not.toHaveAttribute('role')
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
  expect(screen.getByTestId('org-locale-placeholder')).toHaveTextContent('Choose…')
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

test('a caller aria-describedby is kept next to the hint and error ids', () => {
  render(
    <>
      <Input testId="demo-a" label="A" hint="hint a" aria-describedby="external-note" />
      <Select testId="demo-b" label="B" options={[]} error="bad b" aria-describedby="external-note" />
      <Checkbox testId="demo-c" label="C" hint="hint c" aria-describedby="external-note" />
    </>,
  )
  expect(screen.getByTestId('demo-a').getAttribute('aria-describedby')).toMatch(/^external-note .+-hint$/)
  expect(screen.getByTestId('demo-b').getAttribute('aria-describedby')).toMatch(/^external-note .+-error$/)
  expect(screen.getByTestId('demo-c').getAttribute('aria-describedby')).toMatch(/^external-note .+-hint$/)
})

test('a real option whose value is "empty" does not collide with the placeholder', () => {
  const { container } = render(
    <Select testId="demo-select" label="Pick" placeholder="Choose…" options={[{ value: 'empty', label: 'Nothing' }]} />,
  )
  expect(screen.getByTestId('demo-select-placeholder')).toHaveTextContent('Choose…')
  expect(screen.getByTestId('demo-select-option-empty')).toHaveTextContent('Nothing')
  expectNoDuplicateTestIds(container)
})

// M8-T08 (forms/forms §5, visual-design/typography): minimum heights, and
// 16px text with a 48px height on phones so iOS does not zoom on focus. The
// desktop height is the artboards' 42px (UX0-T04).
test('text fields grow with their text and are phone-sized below the sm breakpoint', () => {
  render(
    <>
      <Input testId="f-input" label="A" />
      <Select testId="f-select" label="B" options={[{ value: 'x', label: 'X' }]} />
    </>,
  )
  for (const id of ['f-input', 'f-select']) {
    const el = screen.getByTestId(id)
    expect(el).toHaveClass('min-h-10.5', 'max-sm:min-h-12', 'max-sm:text-base')
    expect(el.className).not.toMatch(/(?:^|\s)h-\d/)
  }
  // An override of the desktop size keeps the phone floor.
  render(<Input testId="f-small" label="C" className="text-xs" />)
  expect(screen.getByTestId('f-small')).toHaveClass('text-xs', 'max-sm:text-base')
})
