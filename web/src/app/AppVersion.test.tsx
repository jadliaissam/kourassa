import { render, screen } from '@testing-library/react'
import pkg from '../../package.json'
import { AppVersion, VersionBadge } from './AppVersion'

test('shows the release number from package.json', () => {
  render(<AppVersion />)
  expect(screen.getByTestId('app-version')).toHaveTextContent(`v${pkg.version}`)
  expect(pkg.version).toMatch(/^\d+\.\d+\.\d+$/)
})

test('the header badge shows the same release number', () => {
  render(<VersionBadge testId="topbar-version" />)
  expect(screen.getByTestId('topbar-version')).toHaveTextContent(`v${pkg.version}`)
  expect(screen.getByTestId('topbar-version')).toHaveAttribute('data-app-version-badge')
})

test('the corner copy hides itself on a page whose header has the badge', () => {
  render(<AppVersion />)
  expect(screen.getByTestId('app-version').className).toContain('[body:has([data-app-version-badge])_&]:hidden')
})
