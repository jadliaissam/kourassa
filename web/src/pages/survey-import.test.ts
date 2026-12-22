import { describe, expect, test } from 'vitest'
import { toDraft, toForm, type DForm } from './survey-form'
import { aiPrompt, importForm } from './survey-import'

const current = (): DForm =>
  toDraft({
    pages: [
      {
        id: 'p1', title: '', description: '', logic: null,
        questions: [{ id: 'a', key: 'age', type: 'number', label: 'Âge', help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null }],
      },
    ],
  })

const run = (json: unknown, mode: 'append' | 'replace' = 'append', d: DForm = current()) => importForm(typeof json === 'string' ? json : JSON.stringify(json), d, mode)

describe('importForm', () => {
  test('pages with every kind of option, appended after the current form', () => {
    const r = run({
      pages: [
        {
          title: 'Avis',
          questions: [
            { type: 'rating', key: 'note', label: 'Note', required: true, settings: { min: 1, max: 5 } },
            { type: 'single_choice', key: 'reco', label: 'Recommandé ?', options: ['Oui', 'Non'] },
            { type: 'long_text', label: 'Pourquoi pas ?', logic: { action: 'show', when: { question: 'reco', op: 'equals', value: '2' } } },
          ],
        },
        {
          questions: [
            { type: 'likert', label: 'Accord', rows: ['Clair', 'Utile'], options: ['Non', 'Oui'] },
            { type: 'multiple_choice', label: 'Supports', options: ['Vidéos', { label: 'Aucun', exclusive: true }] },
            { type: 'yes_no', label: 'Présent ?', default_value: true },
          ],
        },
      ],
    })
    if (!r.ok) throw new Error(r.error.code)
    expect(r.pages).toBe(2)
    expect(r.questions).toBe(6)
    const form = toForm(r.form)
    expect(form.pages).toHaveLength(3)
    expect(form.pages[1]!.title).toBe('Avis')
    const qs = form.pages.flatMap((p) => p.questions)
    expect(qs.map((q) => q.key)).toEqual(['age', 'note', 'reco', 'pourquoi_pas', 'accord', 'supports', 'present'])
    expect(qs[2]!.options).toEqual([{ id: null, value: '1', label: 'Oui' }, { id: null, value: '2', label: 'Non' }])
    expect(qs[4]!.rows.map((o) => o.label)).toEqual(['Clair', 'Utile'])
    expect(qs[5]!.options[1]).toMatchObject({ value: '2', label: 'Aucun', exclusive: true })
    expect(qs[6]!.default_value).toBe('yes')
    expect(qs[1]!.settings).toEqual({ min: 1, max: 5 })
  })

  test('a bare list of questions and {questions} make one page; replace drops the current form', () => {
    const a = run([{ type: 'short_text', label: 'Nom' }], 'replace')
    const b = run({ questions: [{ type: 'short_text', label: 'Nom' }] }, 'replace')
    for (const r of [a, b]) {
      if (!r.ok) throw new Error(r.error.code)
      expect(r.form.pages).toHaveLength(1)
      expect(r.form.pages[0]!.questions.map((q) => q.key)).toEqual(['nom'])
    }
  })

  test('a key already taken gets a new one, and the rules naming it follow', () => {
    const r = run([
      { type: 'number', key: 'age', label: 'Âge du parent' },
      { type: 'short_text', label: 'Lequel ?', logic: { action: 'show', when: { all: [{ question: 'age', op: 'gt', value: 40 }] } } },
    ])
    if (!r.ok) throw new Error(r.error.code)
    const qs = r.form.pages[1]!.questions
    expect(qs[0]!.key).toBe('age_2')
    expect(qs[1]!.logic).toEqual({ action: 'show', when: { all: [{ question: 'age_2', op: 'gt', value: 40 }] } })
  })

  test('says what is wrong and where', () => {
    expect(run('{nope')).toEqual({ ok: false, error: { code: 'json', path: '' } })
    expect(run({ title: 'x' })).toMatchObject({ ok: false, error: { code: 'shape' } })
    expect(run({ pages: [] })).toMatchObject({ ok: false, error: { code: 'empty' } })
    expect(run([{ type: 'checkbox', label: 'x' }])).toEqual({ ok: false, error: { code: 'type', path: 'questions[0].type', detail: 'checkbox' } })
    expect(run([{ type: 'email', label: ' ' }])).toMatchObject({ ok: false, error: { code: 'label', path: 'questions[0].label' } })
    expect(run([{ type: 'short_text', label: 'x', settings: { min: 1 } }])).toMatchObject({ ok: false, error: { code: 'setting', detail: 'min' } })
    expect(run({ pages: [{ questions: [{ type: 'single_choice', label: 'x', options: 'a,b' }] }] })).toMatchObject({ ok: false, error: { code: 'options', path: 'pages[0].questions[0].options' } })
    expect(run([{ type: 'single_choice', label: 'x', options: [''] }])).toMatchObject({ ok: false, error: { code: 'option', path: 'questions[0].options[0]' } })
    expect(run([{ type: 'short_text', label: 'x', logic: { action: 'maybe' } }])).toMatchObject({ ok: false, error: { code: 'logic' } })
    expect(run({ pages: Array.from({ length: 20 }, () => ({ questions: [{ type: 'yes_no', label: 'x' }] })) })).toMatchObject({ ok: false, error: { code: 'pages', detail: '20' } })
  })
})

describe('aiPrompt', () => {
  test('names the topic, the language, every type and asks for JSON only', () => {
    const p = aiPrompt({ topic: 'le cours de réseaux', language: 'ar', count: 8 })
    expect(p).toContain('le cours de réseaux')
    expect(p).toContain('en arabe')
    expect(p).toContain('Environ 8 questions')
    for (const type of ['short_text', 'likert', 'ranking', 'slider', 'statement']) expect(p).toContain(type)
    expect(p).toContain('UNIQUEMENT avec un objet JSON')
  })

  test('its own example imports cleanly', () => {
    const p = aiPrompt({ topic: '', language: 'fr', count: 10 })
    const example = p.slice(p.indexOf('Exemple complet :') + 'Exemple complet :'.length).trim()
    const r = run(example, 'replace')
    expect(r).toMatchObject({ ok: true, pages: 2, questions: 5 })
  })
})
