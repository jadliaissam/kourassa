import { render, screen } from '@testing-library/react'
import { AltName } from './AltName'

test('shows the other version in a <bdi>, isolated inside RTL text', () => {
  render(
    <p data-testid="alt-line" dir="rtl">
      <AltName name="Amina Benali" testId="alt" />
    </p>,
  )
  const el = screen.getByTestId('alt')
  expect(el.tagName).toBe('BDI')
  expect(el).toHaveTextContent('Amina Benali')
})

test('renders nothing when there is no other version', () => {
  const { container, rerender } = render(<AltName name={null} testId="alt" />)
  expect(container).toBeEmptyDOMElement()
  rerender(<AltName name="" testId="alt" />)
  expect(screen.queryByTestId('alt')).toBeNull()
})
