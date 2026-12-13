import { render, screen } from '@testing-library/react'
import pkg from '../../package.json'
import { AppVersion } from './AppVersion'

test('shows the release number from package.json', () => {
  render(<AppVersion />)
  expect(screen.getByTestId('app-version')).toHaveTextContent(`v${pkg.version}`)
  expect(pkg.version).toMatch(/^\d+\.\d+\.\d+$/)
})
