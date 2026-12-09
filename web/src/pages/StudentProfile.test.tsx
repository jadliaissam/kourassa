import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { Profile } from '../auth/profile-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// jsdom has no canvas: the resize is checked by its caller only.
vi.mock('../api/resize-image', () => ({
  PHOTO_ACCEPT: 'image/*',
  resizeImage: vi.fn(async () => new File(['small'], 'photo.webp', { type: 'image/webp' })),
}))

// The Me tab's profile (M1-T07a).

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@gmail.test', display_name: 'Amina Benali', active_org_id: 'org-a', email_verified: true }
const EMPTY: Profile = {
  display_name: 'Amina Benali',
  display_name_ar: null,
  first_name: 'Amina',
  last_name: 'Benali',
  first_name_ar: null,
  last_name_ar: null,
  name_review: false,
  email: 'amina@gmail.test',
  phone: null,
  photo_file_id: null,
  institutional_id: null,
  institutional_id_confirmed: false,
  institutional_email: null,
  pending_email: null,
  review: null,
  timezone: 'Africa/Casablanca',
}

const body = (init?: RequestInit) => JSON.parse(String(init!.body)) as Record<string, string>

function backend(start: Partial<Profile> = {}) {
  let p: Profile = { ...EMPTY, ...start }
  const set = (patch: Partial<Profile>) => {
    p = { ...p, ...patch }
    return json(200, { profile: p })
  }
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/profile': () => json(200, { profile: p }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'PUT /app/me/profile': (init) => {
        const b = body(init)
        if (b.phone === 'x') return apiError(400, 'invalid_phone')
        if (b.first_name === 'أمينة') return apiError(400, 'first_name_not_latin')
        const ar = b.first_name_ar ? `${b.first_name_ar} ${b.last_name_ar}` : null
        return set({
          display_name: `${b.first_name} ${b.last_name}`,
          display_name_ar: ar,
          first_name: b.first_name!,
          last_name: b.last_name!,
          first_name_ar: b.first_name_ar || null,
          last_name_ar: b.last_name_ar || null,
          name_review: false,
          phone: b.phone || null,
        })
      },
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'profile_photo', name: 'photo.webp', mime: 'image/webp', size: 5, url: '/app/files/f1', created_at: '' },
          upload: { method: 'PUT', url: 'https://bucket.example/kourassa-files/orgs/org-a/f1?sig=x', headers: { 'Content-Type': 'image/webp' }, expires_at: '' },
        }),
      'PUT /kourassa-files/orgs/org-a/f1': () => new Response(null, { status: 200 }),
      'PUT /app/me/photo': (init) => set({ photo_file_id: body(init).file_id! }),
      'DELETE /app/me/photo': () => set({ photo_file_id: null }),
      'PUT /app/me/institutional-id': (init) => {
        const id = body(init).institutional_id!.replace(/\s/g, '').toUpperCase()
        if (p.institutional_id_confirmed && id !== p.institutional_id) return set({ review: { new_institutional_id: id || null, created_at: '' } })
        return set({ institutional_id: id || null, review: null })
      },
      'POST /app/me/institutional-email': (init) => {
        const email = body(init).email!.trim().toLowerCase()
        if (!email.includes('@')) return apiError(400, 'invalid_email')
        p = { ...p, pending_email: email }
        return json(202, { profile: p })
      },
      'POST /app/me/institutional-email/verify': (init) =>
        body(init).code === '123456' ? set({ institutional_email: p.pending_email, pending_email: null }) : apiError(400, 'wrong_code'),
      'DELETE /app/me/institutional-email/pending': () => set({ pending_email: null }),
      'DELETE /app/me/institutional-email': () => set({ institutional_email: null, pending_email: null }),
    },
  })
  return { ...api, profile: () => p }
}

test('name, phone and photo', async () => {
  const { calls, profile } = backend()
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('profile-name-first')).toHaveValue('Amina')
  expect(screen.getByTestId('profile-name-last')).toHaveValue('Benali')
  expect(screen.queryByTestId('profile-name-guessed')).not.toBeInTheDocument()
  expect(screen.getByTestId('profile-photo-initials')).toHaveTextContent('AB')
  // The profile sits above the devices, in the student shell.
  expect(screen.getByTestId('account-devices')).toBeInTheDocument()
  // Students are not offered the data export nor the deletion (withdrawn, DR-T03s).
  expect(screen.queryByTestId('profile-data')).not.toBeInTheDocument()
  expect(screen.queryByTestId('profile-delete')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('profile-phone'), { target: { value: 'x' } })
  fireEvent.click(screen.getByTestId('profile-contact-save'))
  expect(await screen.findByTestId('profile-contact-error')).toHaveTextContent('Numéro invalide')
  fireEvent.change(screen.getByTestId('profile-phone'), { target: { value: '+212 612 34 56 78' } })
  fireEvent.change(screen.getByTestId('profile-name-last'), { target: { value: 'B. ' } })
  fireEvent.click(screen.getByTestId('profile-contact-save'))
  await waitFor(() => expect(profile().phone).toBe('+212 612 34 56 78'))
  expect(screen.getByTestId('profile-name-last')).toHaveValue('B.')

  // A photo: resized, signed, sent to the bucket, then set.
  const pdf = new File(['%PDF'], 'cv.pdf', { type: 'application/pdf' })
  fireEvent.change(screen.getByTestId('profile-photo-input'), { target: { files: [pdf] } })
  expect(calls('POST /app/files')).toHaveLength(0)
  const jpg = new File(['big'], 'IMG_0001.HEIC.jpg', { type: 'image/jpeg' })
  fireEvent.change(screen.getByTestId('profile-photo-input'), { target: { files: [jpg] } })
  expect(await screen.findByTestId('profile-photo-img')).toHaveAttribute('src', '/app/files/f1')
  expect(body(calls('POST /app/files')[0]![1])).toEqual({ purpose: 'profile_photo', name: 'photo.webp', size: 5 })
  expect(calls('PUT /kourassa-files/orgs/org-a/f1')).toHaveLength(1)
  fireEvent.click(screen.getByTestId('profile-photo-remove'))
  expect(await screen.findByTestId('profile-photo-initials')).toBeInTheDocument()
})

test('the institutional ID; a confirmed one asks the professor', async () => {
  backend({ institutional_id: 'A1000', institutional_id_confirmed: true })
  renderApp('/account')
  expect(await screen.findByTestId('profile-id')).toHaveValue('A1000')
  expect(screen.getByTestId('profile-id-confirmed')).toHaveTextContent('Confirmé')
  fireEvent.change(screen.getByTestId('profile-id'), { target: { value: 'b2000' } })
  fireEvent.click(screen.getByTestId('profile-id-save'))
  expect(await screen.findByTestId('profile-id-review')).toHaveTextContent('Changement vers B2000 en attente')
  // The confirmed value stays in the field.
  expect(screen.getByTestId('profile-id')).toHaveValue('A1000')
})

test('the institutional email: a code, a wrong one, then verified; cancelling a change keeps it', async () => {
  const { calls } = backend()
  const { container } = renderApp('/account')
  fireEvent.change(await screen.findByTestId('profile-email-input'), { target: { value: 'nope' } })
  fireEvent.click(screen.getByTestId('profile-email-send'))
  expect(await screen.findByTestId('profile-email-error')).toHaveTextContent('Adresse e-mail invalide')
  fireEvent.change(screen.getByTestId('profile-email-input'), { target: { value: 'A.Benali@uh2.ac.ma' } })
  fireEvent.click(screen.getByTestId('profile-email-send'))
  expect(await screen.findByTestId('profile-email-sent')).toHaveTextContent('a.benali@uh2.ac.ma')
  fireEvent.change(screen.getByTestId('profile-email-code'), { target: { value: '000000' } })
  fireEvent.click(screen.getByTestId('profile-email-verify'))
  expect(await screen.findByTestId('profile-email-error')).toHaveTextContent('pas le code envoyé')
  fireEvent.change(screen.getByTestId('profile-email-code'), { target: { value: '123456' } })
  fireEvent.click(screen.getByTestId('profile-email-verify'))
  await waitFor(() => expect(screen.queryByTestId('profile-email-error')).not.toBeInTheDocument())
  const verified = await screen.findByTestId('profile-email-verified')
  expect(within(verified).getByTestId('profile-email-value')).toHaveTextContent('a.benali@uh2.ac.ma')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Changing it: a code for the new one, then cancelled; the verified one stays.
  fireEvent.click(screen.getByTestId('profile-email-change'))
  fireEvent.change(await screen.findByTestId('profile-email-input'), { target: { value: 'new@uh2.ac.ma' } })
  fireEvent.click(screen.getByTestId('profile-email-send'))
  fireEvent.click(await screen.findByTestId('profile-email-cancel'))
  expect(await screen.findByTestId('profile-email-value')).toHaveTextContent('a.benali@uh2.ac.ma')
  expect(calls('DELETE /app/me/institutional-email')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('profile-email-remove'))
  expect(await screen.findByTestId('profile-email-input')).toBeInTheDocument()
})

test('both names: an empty Arabic field is sent to clear it', async () => {
  const { calls } = backend({ display_name_ar: 'أمينة بنعلي', first_name_ar: 'أمينة', last_name_ar: 'بنعلي' })
  renderApp('/account')
  expect(await screen.findByTestId('profile-name-ar-first')).toHaveValue('أمينة')
  expect(screen.getByTestId('profile-name-ar-last')).toHaveValue('بنعلي')
  expect(screen.queryByTestId('profile-name-review')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('profile-name-ar-first'), { target: { value: '' } })
  fireEvent.change(screen.getByTestId('profile-name-ar-last'), { target: { value: '' } })
  fireEvent.click(screen.getByTestId('profile-contact-save'))
  await waitFor(() => expect(calls('PUT /app/me/profile')).toHaveLength(1))
  expect(body(calls('PUT /app/me/profile')[0]![1])).toMatchObject({ first_name: 'Amina', last_name: 'Benali', first_name_ar: '', last_name_ar: '' })
})

test('the name review prompt asks for the Latin name when it holds Arabic letters', async () => {
  backend({ display_name: 'أمينة', display_name_ar: 'أمينة', first_name: null, last_name: null, name_review: true })
  renderApp('/account')
  expect(await screen.findByTestId('profile-name-review')).toHaveTextContent('lettres latines')
})

test('a script error from the server shows under the Latin field, not as a general error', async () => {
  backend()
  renderApp('/account')
  fireEvent.change(await screen.findByTestId('profile-name-first'), { target: { value: 'أمينة' } })
  fireEvent.click(screen.getByTestId('profile-contact-save'))
  expect(await screen.findByTestId('profile-name-first-error')).toHaveTextContent('lettres latines')
  expect(screen.queryByTestId('profile-contact-error')).not.toBeInTheDocument()
})

test('an account without parts gets a guessed split to check, and saving sends the parts', async () => {
  const { calls } = backend({ display_name: 'Amina El Benali', first_name: null, last_name: null })
  renderApp('/account')
  expect(await screen.findByTestId('profile-name-first')).toHaveValue('Amina El')
  expect(screen.getByTestId('profile-name-last')).toHaveValue('Benali')
  expect(screen.getByTestId('profile-name-guessed')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('profile-contact-save'))
  await waitFor(() => expect(calls('PUT /app/me/profile')).toHaveLength(1))
  expect(body(calls('PUT /app/me/profile')[0]![1])).toMatchObject({ first_name: 'Amina El', last_name: 'Benali' })
  await waitFor(() => expect(screen.queryByTestId('profile-name-guessed')).not.toBeInTheDocument())
})
