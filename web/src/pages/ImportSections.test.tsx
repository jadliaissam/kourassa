import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { parseOutline } from '../workspace/import-outline'
import type { Section } from '../workspace/sections-api'

// Import from pasted text (UX6-T07): the dialog on the course outline and in a section.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }

const TEXT = '# Intro\nBienvenue\n## Histoire\n# Tris\n'

function backend(account: Account = PROF, routes: Record<string, () => Response> = {}) {
  let rows: Section[] = [{ id: 's0', parent_id: null, title: 'Existant', items: 0, position: 0, updated_at: '', chapters: [] }]
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: rows }),
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
      'POST /app/courses/c1/sections/import': (init) => {
        const b = JSON.parse(String(init!.body)) as { text: string; parent_id?: string; dry_run?: boolean }
        const level = b.parent_id ? 'section' : 'course'
        let nodes
        try {
          nodes = parseOutline(b.text, level === 'section')
        } catch (e) {
          const err = e as { code: string; line: number }
          return json(400, { error: { code: err.code, message: err.code, line: err.line } })
        }
        const chapters = nodes.reduce((n, s) => n + (s.chapters?.length ?? 0), 0)
        const counts = level === 'course' ? { sections: nodes.length, chapters, items: 1 } : { sections: 0, chapters: nodes.length, items: 0 }
        if (b.dry_run) return json(200, { sections: nodes.map((s) => ({ title: s.title, line: s.line, has_body: s.body !== '', chapters: s.chapters?.map((c) => ({ title: c.title, line: c.line, has_body: false })) })), counts })
        const created = nodes.map((s, i) => ({ id: `n${i}`, title: s.title, line: s.line, has_body: s.body !== '', chapters: s.chapters?.map((c, j) => ({ id: `n${i}c${j}`, title: c.title, line: c.line, has_body: false })) }))
        rows = [...rows, ...created.map((c, i) => ({ id: c.id, parent_id: null, title: c.title, items: 0, position: 1 + i, updated_at: '', chapters: [] as Section[] }))]
        return json(201, { sections: created, counts })
      },
      ...routes,
    },
  })
}

const open = async () => {
  fireEvent.click(await screen.findByTestId('outline-import'))
  return screen.findByTestId('import')
}
const paste = (value: string) => fireEvent.change(screen.getByTestId('import-text'), { target: { value } })

test('the preview shows the outline with counts and writes nothing; the import appends, closes and highlights', async () => {
  const api = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  await open()
  expect(screen.getByTestId('import-preview-button')).toBeDisabled()
  expect(screen.getByTestId('import-submit')).toBeDisabled()
  paste(TEXT)
  fireEvent.click(screen.getByTestId('import-preview-button'))
  expect(await screen.findByTestId('import-counts')).toHaveTextContent('2 sections, 1 chapitres, 1 pages')
  expect(screen.getByTestId('import-node-0-title')).toHaveTextContent('Intro')
  expect(screen.getByTestId('import-node-0-page')).toBeInTheDocument()
  expect(screen.getByTestId('import-node-0-chapter-0-title')).toHaveTextContent('Histoire')
  expect(JSON.parse(String(api.calls('POST /app/courses/c1/sections/import')[0]![1]!.body))).toEqual({ text: TEXT, dry_run: true })
  expect(screen.queryByTestId('outline-item-n0')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Editing the text drops the stale preview.
  paste(TEXT + '# Plus\n')
  expect(screen.queryByTestId('import-preview')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('import-submit'))
  await waitFor(() => expect(screen.queryByTestId('import-text')).not.toBeInTheDocument())
  const rows = await screen.findAllByTestId(/^outline-item-(s0|n\d)-title$/)
  expect(rows.map((r) => r.textContent)).toEqual(['Existant', 'Intro', 'Tris', 'Plus'])
  expect(screen.getByTestId('outline-item-n0')).toHaveClass('bg-accent-subtle')
  expect(JSON.parse(String(api.calls('POST /app/courses/c1/sections/import')[1]![1]!.body))).toEqual({ text: TEXT + '# Plus\n' })
  expect(screen.getByText('4 éléments importés.')).toBeInTheDocument()
})

test('an error shows its message and the line, and imports nothing', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1')
  await open()
  paste('# A\n## B\nok\n#   \n')
  fireEvent.click(screen.getByTestId('import-preview-button'))
  expect(await screen.findByTestId('import-error')).toHaveTextContent('1 à 200 caractères')
  expect(screen.getByTestId('import-error-line')).toHaveTextContent('Ligne 4')
  expect(screen.queryByTestId('import-preview')).not.toBeInTheDocument()
  // Keyboard: the dialog closes with Escape.
  fireEvent.keyDown(screen.getByTestId('import'), { key: 'Escape' })
})

test('a server refusal (too many) is explained', async () => {
  backend(PROF, { 'POST /app/courses/c1/sections/import': () => apiError(409, 'too_many') })
  renderApp('/workspace/org-a/courses/c1')
  await open()
  paste('# A\n')
  fireEvent.click(screen.getByTestId('import-submit'))
  expect(await screen.findByTestId('import-error')).toHaveTextContent('dépasserait les limites')
  expect(screen.queryByTestId('import-error-line')).not.toBeInTheDocument()
})

test('inside a section the dialog imports chapters under it', async () => {
  const api = backend()
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('chapter-import'))
  expect(await screen.findByTestId('import-hint')).toHaveTextContent('crée un chapitre')
  paste('# Notation\n# Tris simples\n')
  fireEvent.click(screen.getByTestId('import-preview-button'))
  expect(await screen.findByTestId('import-counts')).toHaveTextContent('2 chapitres')
  expect(JSON.parse(String(api.calls('POST /app/courses/c1/sections/import')[0]![1]!.body))).toEqual({ text: '# Notation\n# Tris simples\n', parent_id: 's0', dry_run: true })
})

test('the prompt dialog shows the prompt of the level and copies it', async () => {
  backend()
  const writeText = vi.fn(async () => undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  renderApp('/workspace/org-a/courses/c1')
  await open()
  fireEvent.click(screen.getByTestId('import-prompt-open'))
  expect(await screen.findByTestId('import-prompt-text')).toHaveTextContent('## Titre')
  fireEvent.click(screen.getByTestId('import-prompt-copy'))
  await waitFor(() => expect(writeText).toHaveBeenCalledWith(fr['import.prompt.course']))
  expect(await screen.findByText('Invite copiée.')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('import-prompt-done'))
  fireEvent.click(screen.getByTestId('import-cancel'))
  fireEvent.click(await screen.findByTestId('chapter-import'))
  fireEvent.click(await screen.findByTestId('import-prompt-open'))
  fireEvent.click(screen.getByTestId('import-prompt-copy'))
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(fr['import.prompt.section']))
})

test('an impersonation reads only: the field and the buttons are disabled', async () => {
  backend({ ...PROF, impersonator_id: 'admin-1' })
  renderApp('/workspace/org-a/courses/c1')
  await open()
  expect(screen.getByTestId('import-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('import-text')).toBeDisabled()
  expect(screen.getByTestId('import-submit')).toBeDisabled()
  expect(screen.getByTestId('import-preview-button')).toBeDisabled()
  // The prompt stays readable.
  expect(within(screen.getByTestId('import')).getByTestId('import-prompt-open')).toBeEnabled()
})

test('in Arabic the dialog is right to left and in Arabic', async () => {
  backend({ ...PROF, locale: 'ar', prefs_saved: true })
  const { container } = renderApp('/workspace/org-a/courses/c1')
  await open()
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('import-submit')).toHaveTextContent(ar['import.submit'])
  paste('# مقدمة\nنص\n## الفصل\n')
  fireEvent.click(screen.getByTestId('import-preview-button'))
  expect(await screen.findByTestId('import-node-0-title')).toHaveTextContent('مقدمة')
  expect(screen.getByTestId('import-text')).toHaveAttribute('dir', 'auto')
  expectEveryElementHasTestId(container)
})

test('on a phone the dialog is a bottom sheet', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('course-outline-open'))
  fireEvent.click(await screen.findByTestId('outline-import'))
  const sheet = await screen.findByTestId('import')
  expect(within(sheet).getByTestId('import-panel')).toBeInTheDocument()
  expect(screen.getByTestId('import-actions')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
})
