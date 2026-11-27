// Where logos and banners show (MD-T03, docs/plans/MEDIA.md decisions 8, 9).
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { MediaImage } from '../ui/MediaImage'

const SLOW = { timeout: 10_000 }
const url = (name: string) => `https://bucket.example/${name}`

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

test('MediaImage: decorative, a reserved box, one refetch on error, then the empty state', async () => {
  const urls = ['old', 'new', 'newer']
  const read = vi.fn(async () => urls.shift()!)
  function Probe() {
    const q = useQuery({ queryKey: ['x'], queryFn: read })
    return <MediaImage testId="m" url={q.data} queryKey={['x']} banner fallback={<span data-testid="empty" />} />
  }
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Probe />
    </QueryClientProvider>,
  )
  const img = await screen.findByTestId('m')
  expect(img).toHaveAttribute('alt', '')
  expect(img).toHaveAttribute('width', '1500')
  expect(img).toHaveAttribute('height', '500')
  expect(img).toHaveClass('aspect-[3/1]', 'w-full')
  fireEvent.error(img)
  await waitFor(() => expect(screen.getByTestId('m')).toHaveAttribute('src', 'new'))
  fireEvent.error(screen.getByTestId('m'))
  expect(await screen.findByTestId('empty')).toBeInTheDocument()
  expect(screen.queryByTestId('m')).not.toBeInTheDocument()
  expect(read).toHaveBeenCalledTimes(2)
})

const STUDENT: Account = {
  ...PROFESSOR,
  id: 's1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina',
  active_org_id: 'org-a',
  email_verified: true,
}
const CLASS = {
  member_id: 'm1',
  class_id: 'k1',
  title: 'L3 Info',
  professor_name: 'Nadia Prof',
  status: 'active',
  joined_at: '2026-10-31T10:00:00Z',
  groups: [],
  read_only: false,
  timezone: 'Africa/Casablanca',
}
const media = { logo_url: url('class-logo'), logo_from: 'course', banner_url: url('class-banner'), banner_from: 'class' }

test('the student home: the org logo and banner, and each card’s own, on a white tile for logos', async () => {
  fakeApi({
    account: { ...STUDENT, active_org_logo_url: url('org-logo'), active_org_banner_url: url('org-banner') },
    routes: { 'GET /app/me/classes': () => json(200, { classes: [{ ...CLASS, media }, { ...CLASS, member_id: 'm2', class_id: 'k2' }] }) },
  })
  const { container } = renderApp('/home')
  expect(await screen.findByTestId('home-class-logo-k1', undefined, SLOW)).toHaveAttribute('src', url('class-logo'))
  expect(screen.getByTestId('home-class-logo-k1')).toHaveClass('bg-qr-light', 'border')
  expect(screen.getByTestId('home-class-logo-k1')).toHaveAttribute('loading', 'lazy')
  expect(screen.getByTestId('home-class-banner-k1')).toHaveClass('aspect-[4/1]')
  expect(screen.getByTestId('home-org-banner')).toHaveAttribute('src', url('org-banner'))
  expect(screen.getByTestId('home-shell-topbar-org-logo')).toHaveAttribute('src', url('org-logo'))
  expect(screen.queryByTestId('home-class-logo-k2')).not.toBeInTheDocument()
  expect(screen.queryByTestId('home-class-banner-k2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the student home without media is as before', async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes': () => json(200, { classes: [CLASS] }) } })
  const { container } = renderApp('/home')
  expect(await screen.findByTestId('home-class-title-k1', undefined, SLOW)).toBeInTheDocument()
  expect(container.querySelector('img')).toBeNull()
})

test('the join page: the org logo and the banner', async () => {
  fakeApi({
    routes: {
      'POST /public/classes/lookup': () =>
        json(200, { class: { class_title: 'L3 Info', org_name: 'UH2', professor_name: 'Nadia Prof', org_logo_url: url('org-logo'), banner_url: url('banner') } }),
    },
  })
  const { container } = renderApp('/join?code=ABCD2345')
  expect(await screen.findByTestId('join-class-logo', undefined, SLOW)).toHaveAttribute('src', url('org-logo'))
  expect(screen.getByTestId('join-class-banner')).toHaveAttribute('src', url('banner'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the professor header: the org logo replaces the building icon, which returns when it fails', async () => {
  fakeApi({
    account: { ...PROFESSOR, active_org_id: 'org-a' },
    routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca', logo_url: url('org-logo') }] }) },
  })
  renderApp('/workspace/org-a')
  const logo = await screen.findByTestId('prof-shell-topbar-org-logo', undefined, SLOW)
  expect(screen.queryByTestId('prof-shell-topbar-org-icon')).not.toBeInTheDocument()
  fireEvent.error(logo)
  expect(await screen.findByTestId('prof-shell-topbar-org-icon')).toBeInTheDocument()
})
