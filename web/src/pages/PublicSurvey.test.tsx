import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, test } from 'vitest'
import { apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { FormQuestion, QuestionType } from '../workspace/surveys-api'

// The public survey link /s/{token} (SV-T04): no shell, the anonymity notice,
// the honeypot and form token sent, the thanks, and the refused link.

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

const q = (key: string, type: QuestionType, extra: Partial<FormQuestion> = {}): FormQuestion => ({
  id: key, key, type, label: `Q ${key}`, help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null, ...extra,
})
const SURVEY = {
  title: 'Avis public', description: 'Quelques questions', thanks_message: 'A bientôt', anonymous: true, form_token: 'tok.sig', pow_bits: 8, min_fill_seconds: 0,
  form: { pages: [{ id: 'p1', title: '', description: '', logic: null, questions: [q('mail', 'email', { required: true }), q('ok', 'yes_no')] }] },
}

function backend(extra: Routes = {}) {
  const bodies: unknown[] = []
  const api = fakeApi({
    account: null,
    routes: {
      'GET /public/surveys/abc': () => json(200, { survey: SURVEY }),
      'POST /public/surveys/abc/responses': (init) => {
        bodies.push(JSON.parse(String(init?.body)))
        return json(201, { status: 'received', thanks_message: 'A bientôt' })
      },
      ...extra,
    },
  })
  return { api, bodies }
}

describe('the public survey', () => {
  test('anonymity notice, no shell, noindex, validation, then a submit with the form token, proof and an empty honeypot', async () => {
    const { bodies } = backend()
    const r = renderApp('/s/abc')
    expect(await screen.findByTestId('public-survey-form-notice')).toHaveTextContent('aucun compte')
    expect(document.head.querySelector('meta[name="robots"]')).toHaveAttribute('content', 'noindex, nofollow')
    expect(screen.queryByTestId('student-class-tabs')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('public-survey-form-submit'))
    expect(await screen.findByTestId('public-survey-form-q-mail-input-error')).toHaveTextContent('obligatoire')
    fireEvent.change(screen.getByTestId('public-survey-form-q-mail-input'), { target: { value: 'nope' } })
    fireEvent.click(screen.getByTestId('public-survey-form-submit'))
    expect(await screen.findByTestId('public-survey-form-q-mail-input-error')).toHaveTextContent('e-mail')
    fireEvent.change(screen.getByTestId('public-survey-form-q-mail-input'), { target: { value: 'a@b.ma' } })
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('public-survey-form-submit'))
    expect(await screen.findByTestId('public-survey-thanks-message')).toHaveTextContent('A bientôt')
    const body = bodies[0] as { answers: unknown; form_token: string; pow: string; website: string }
    expect(body.answers).toEqual({ mail: 'a@b.ma' })
    expect(body.form_token).toBe('tok.sig')
    expect(body.pow).not.toBe('')
    expect(body.website).toBe('')
  })

  test('a link that does not answer shows one neutral page', async () => {
    backend({ 'GET /public/surveys/abc': () => apiError(404, 'not_found') })
    renderApp('/s/abc')
    expect(await screen.findByTestId('public-survey-gone-title')).toHaveTextContent('indisponible')
  })

  test('a rate-limited read says when to try again', async () => {
    backend({ 'GET /public/surveys/abc': () => apiError(429, 'rate_limited', { 'Retry-After': '42' }) })
    renderApp('/s/abc')
    expect(await screen.findByTestId('public-survey-gone-text')).toHaveTextContent('Réessayez dans 42 s.')
  })

  test('a device that already answered is told so; a used form token refreshes the form', async () => {
    let reads = 0
    backend({
      'GET /public/surveys/abc': () => json(200, { survey: { ...SURVEY, pow_bits: 0, form_token: `t${++reads}.sig` } }),
      'POST /public/surveys/abc/responses': () => (reads < 2 ? apiError(400, 'form_token_used') : apiError(409, 'already_answered')),
    })
    renderApp('/s/abc')
    fireEvent.change(await screen.findByTestId('public-survey-form-q-mail-input'), { target: { value: 'a@b.ma' } })
    fireEvent.click(screen.getByTestId('public-survey-form-submit'))
    expect(await screen.findByTestId('public-survey-form-error')).toHaveTextContent('Envoyez de nouveau')
    expect(screen.getByTestId('public-survey-form-q-mail-input')).toHaveValue('a@b.ma')
    fireEvent.click(screen.getByTestId('public-survey-form-submit'))
    expect(await screen.findByTestId('public-survey-already')).toBeInTheDocument()
  })
})
