import { stubDesktopViewport } from '../test/viewport'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { completeBook } from '../test/gradebook'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { dropLowestOf, passMarkOf, weightOf, type GradeCategory, type GradingRules } from '../workspace/grading-api'

stubDesktopViewport()

// The class's Grades tab (M3-T04): grade categories with relative weights,
// and the class's grading rules.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}

function backend({ archived = false, seed = [] as [string, number][] } = {}) {
  let rules: GradingRules = { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0, grade_release: 'manual' }
  let cats: Omit<GradeCategory, 'share' | 'position'>[] = seed.map(([name, weight], i) => ({ id: `g${i + 1}`, name, weight, drop_lowest: 0, updated_at: '' }))
  let n = cats.length
  const view = () => {
    const total = cats.reduce((s, c) => s + c.weight, 0)
    return { rules, categories: cats.map((c, i) => ({ ...c, share: c.weight / total, position: i })) }
  }
  const taken = (name: string, except = '') => cats.some((c) => c.id !== except && c.name.toLowerCase() === name.toLowerCase())
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, grade_release: rules.grade_release, archived_at: archived ? '2026-11-01T10:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, view()),
      // The gradebook grid above them (Gradebook.test.tsx): empty here.
      'GET /app/classes/k/gradebook': () => json(200, completeBook({ rules, categories: [], columns: [], students: [], server_time: '2026-11-12T10:00:00Z' })),
      'PUT /app/classes/k/grading': (init) => {
        rules = { ...rules, ...(JSON.parse(String(init!.body)) as Partial<GradingRules>) }
        return json(200, view())
      },
      'POST /app/classes/k/grade-categories': (init) => {
        const b = JSON.parse(String(init!.body)) as { name: string; weight: number }
        if (taken(b.name)) return apiError(409, 'name_taken')
        cats.push({ id: `g${++n}`, name: b.name.trim(), weight: b.weight, drop_lowest: 0, updated_at: '' })
        return json(201, view())
      },
      'PUT /app/classes/k/grade-categories/order': (init) => {
        const { ids } = JSON.parse(String(init!.body)) as { ids: string[] }
        cats = ids.map((id) => cats.find((c) => c.id === id)!)
        return json(200, view())
      },
      'PUT /app/classes/k/grade-categories/*': (init, url) => {
        const id = url.pathname.split('/').pop()!
        const b = JSON.parse(String(init!.body)) as { name: string; weight: number; drop_lowest?: number }
        if (taken(b.name, id)) return apiError(409, 'name_taken')
        cats = cats.map((c) => (c.id === id ? { ...c, name: b.name, weight: b.weight, drop_lowest: b.drop_lowest ?? 0 } : c))
        return json(200, view())
      },
      'DELETE /app/classes/k/grade-categories/*': (_init, url) => {
        cats = cats.filter((c) => c.id !== url.pathname.split('/').pop())
        return json(200, view())
      },
    },
  })
}

/** The categories and the rules are the Notes tab's second view (UX11-T02). */
const openRules = async () => fireEvent.click(await screen.findByTestId('gradebook-views-tab-rules'))

const body = (call: Parameters<typeof fetch> | undefined) => JSON.parse(String(call![1]!.body)) as Record<string, unknown>

test('grade categories: added with a weight, their shares follow the total, edited, moved and deleted', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  await openRules()
  expect(await screen.findByTestId('grading-categories-empty')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // A weight is positive: nothing is sent before it is.
  fireEvent.change(screen.getByTestId('grading-category-add-name'), { target: { value: 'Contrôle continu' } })
  fireEvent.change(screen.getByTestId('grading-category-add-weight'), { target: { value: '0' } })
  fireEvent.click(screen.getByTestId('grading-category-add-submit'))
  expect(screen.getByTestId('grading-category-add-weight-error')).toHaveTextContent('supérieur à 0')
  expect(calls('POST /app/classes/k/grade-categories')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('grading-category-add-weight'), { target: { value: '40' } })
  fireEvent.click(screen.getByTestId('grading-category-add-submit'))
  expect(await screen.findByTestId('grading-category-g1-share')).toHaveTextContent('100 %')
  // The form is ready for the next one; weights are relative, so the shares change.
  expect(screen.getByTestId('grading-category-add-name')).toHaveValue('')
  fireEvent.change(screen.getByTestId('grading-category-add-name'), { target: { value: 'Examen' } })
  fireEvent.change(screen.getByTestId('grading-category-add-weight'), { target: { value: '60' } })
  fireEvent.click(screen.getByTestId('grading-category-add-submit'))
  expect(await screen.findByTestId('grading-category-g2-share')).toHaveTextContent('60 %')
  expect(screen.getByTestId('grading-category-g1-share')).toHaveTextContent('40 %')
  expect(screen.getByTestId('grading-categories-total')).toHaveTextContent('100')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // A name once per class: the server's refusal is shown.
  fireEvent.change(screen.getByTestId('grading-category-add-name'), { target: { value: 'examen' } })
  fireEvent.change(screen.getByTestId('grading-category-add-weight'), { target: { value: '1' } })
  fireEvent.click(screen.getByTestId('grading-category-add-submit'))
  expect(await screen.findByTestId('grading-category-add-error')).toHaveTextContent('déjà une catégorie')

  // Edited in place, with a decimal comma: 40 and 20 are two thirds and one third.
  fireEvent.click(screen.getByTestId('grading-category-g2-edit'))
  fireEvent.change(screen.getByTestId('grading-category-g2-weight'), { target: { value: 'abc' } })
  expect(screen.getByTestId('grading-category-g2-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('grading-category-g2-weight'), { target: { value: '20,0' } })
  fireEvent.change(screen.getByTestId('grading-category-g2-name'), { target: { value: 'Examen final' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('grading-category-g2-save'))
  await waitFor(() => expect(screen.getByTestId('grading-category-g2-label')).toHaveTextContent('Examen final'))
  expect(body(calls('PUT /app/classes/k/grade-categories/g2')[0])).toEqual({ name: 'Examen final', weight: 20, drop_lowest: 0 })
  expect(screen.getByTestId('grading-category-g1-share')).toHaveTextContent('66,7 %')
  expect(screen.getByTestId('grading-category-g2-share')).toHaveTextContent('33,3 %')

  fireEvent.click(screen.getByTestId('grading-category-g2-up'))
  await waitFor(() => expect(body(calls('PUT /app/classes/k/grade-categories/order')[0])).toEqual({ ids: ['g2', 'g1'] }))
  fireEvent.click(screen.getByTestId('grading-category-g1-delete'))
  expect(await screen.findByTestId('grading-category-delete-message')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('grading-category-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('grading-category-g1')).not.toBeInTheDocument())
  expect(screen.getByTestId('grading-category-g2-share')).toHaveTextContent('100 %')
})

test('a category\'s dropped cells: typed whole, sent with the save, and said on its line', async () => {
  const { calls } = backend({ seed: [['Contrôle continu', 40]] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  await openRules()
  expect(await screen.findByTestId('grading-category-g1-label')).toBeInTheDocument()
  expect(screen.queryByTestId('grading-category-g1-drop-value')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('grading-category-g1-edit'))
  expect(screen.getByTestId('grading-category-g1-drop')).toHaveValue('0')
  fireEvent.change(screen.getByTestId('grading-category-g1-drop'), { target: { value: '1,5' } })
  expect(screen.getByTestId('grading-category-g1-drop-error')).toHaveTextContent('nombre entier')
  expect(screen.getByTestId('grading-category-g1-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('grading-category-g1-drop'), { target: { value: '1' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('grading-category-g1-save'))
  expect(await screen.findByTestId('grading-category-g1-drop-value')).toHaveTextContent('notes écartées : 1')
  expect(body(calls('PUT /app/classes/k/grade-categories/g1')[0])).toEqual({ name: 'Contrôle continu', weight: 40, drop_lowest: 1 })
})

test('grading rules: the defaults, changed and saved; a pass mark out of the scale is not sent', async () => {
  const { calls } = backend({ seed: [['Examen', 60]] })
  const { container, app } = renderApp('/workspace/org-a/classes/k?tab=grades')
  await openRules()
  const pass = await screen.findByTestId('grading-pass-mark')
  expect(pass).toHaveValue('10')
  expect(screen.getByTestId('grading-rounding')).toHaveValue('0')
  expect(screen.getByTestId('grading-rattrapage')).toHaveValue('best_of_two')
  expect(screen.getByTestId('grading-release-manual')).toBeChecked()
  expect(screen.getByTestId('grading-rules-save')).toBeDisabled()
  fireEvent.change(pass, { target: { value: '21' } })
  expect(screen.getByTestId('grading-pass-mark-error')).toHaveTextContent('au plus 20')
  expect(screen.getByTestId('grading-rules-save')).toBeDisabled()
  fireEvent.change(pass, { target: { value: '12' } })
  fireEvent.change(screen.getByTestId('grading-rounding'), { target: { value: '0.25' } })
  fireEvent.change(screen.getByTestId('grading-rattrapage'), { target: { value: 'capped_at_pass' } })
  // Each rule says what it does.
  expect(screen.getByTestId('grading-rattrapage-hint')).toHaveTextContent('jusqu’à la note de validation')
  fireEvent.click(screen.getByTestId('grading-release-auto'))
  expect(screen.getByTestId('grading-release-auto-description')).toHaveTextContent('publiées automatiquement une fois le quiz fermé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('grading-rules-save'))
  expect(await screen.findByText('Règles enregistrées.')).toBeInTheDocument()
  expect(body(calls('PUT /app/classes/k/grading')[0])).toEqual({ pass_mark: 12, final_rounding: 0.25, rattrapage_rule: 'capped_at_pass', grade_release: 'auto' })
  // Saved: the form holds the stored rules, nothing left to save.
  await waitFor(() => expect(screen.getByTestId('grading-rules-save')).toBeDisabled())
  expect(screen.getByTestId('grading-pass-mark')).toHaveValue('12')
  // Cancel brings them back.
  fireEvent.change(screen.getByTestId('grading-pass-mark'), { target: { value: '8' } })
  fireEvent.click(screen.getByTestId('grading-rules-reset'))
  expect(screen.getByTestId('grading-pass-mark')).toHaveValue('12')
  // A pass mark being typed survives a refetch of the stored rules.
  fireEvent.change(screen.getByTestId('grading-pass-mark'), { target: { value: '11' } })
  await app.queryClient.refetchQueries({ queryKey: ['classes', 'grading', 'k'] })
  expect(screen.getByTestId('grading-pass-mark')).toHaveValue('11')
})

test('an archived class: the categories and rules are read, nothing can be changed', async () => {
  backend({ archived: true, seed: [['Examen', 60], ['TP', 40]] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  await openRules()
  expect(await screen.findByTestId('grading-category-g1-share')).toHaveTextContent('60 %')
  expect(screen.getByTestId('grading-read-only')).toBeInTheDocument()
  expect(screen.queryByTestId('grading-category-add')).not.toBeInTheDocument()
  expect(screen.queryByTestId('grading-category-g1-edit')).not.toBeInTheDocument()
  expect(screen.getByTestId('grading-pass-mark')).toBeDisabled()
  expect(screen.queryByTestId('grading-rules-save')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('weights and pass marks as typed', () => {
  expect(['40', '2,5', ' 0.25 ', '1000', '٤٠'].map(weightOf)).toEqual([40, 2.5, 0.25, 1000, 40])
  expect(['0', '-1', '1000,5', '33.333', 'abc', ''].map(weightOf)).toEqual([null, null, null, null, null, null])
  expect(['10', '12,5', '20', '0', '20.01', '9.995'].map(passMarkOf)).toEqual([10, 12.5, 20, null, null, null])
})

test('a number of dropped cells as typed', () => {
  expect(dropLowestOf('')).toBe(0)
  expect(dropLowestOf(' 2 ')).toBe(2)
  for (const bad of ['-1', '1,5', 'a', '1000', '500']) expect(dropLowestOf(bad)).toBeNull()
})
