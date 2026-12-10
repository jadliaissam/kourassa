import { describe, expect, test } from 'vitest'
import type { Rule, SurveyForm } from '../workspace/surveys-api'
import { deriveKey, dropKeys, formProblems, newQuestion, renameKey, shown, toDraft, toForm, type DForm } from './survey-form'

const rule = (question: string, op: string, value?: unknown): Rule => ({ action: 'show', when: { question, op, value } })

const form = (): DForm =>
  toDraft({
    pages: [
      {
        id: 'p1', title: '', description: '', logic: null,
        questions: [
          { id: 'a', key: 'age', type: 'number', label: 'Âge', help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null },
          { id: 'b', key: 'why', type: 'long_text', label: 'Pourquoi', help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: rule('age', 'gt', 18) },
        ],
      },
      { id: 'p2', title: '', description: '', logic: rule('age', 'lt', 10), questions: [] },
    ],
  })

describe('keys', () => {
  test('derived from the label: no accents, underscores, a leading letter, unique', () => {
    expect(deriveKey('Votre prénom ?', new Set())).toBe('votre_prenom')
    expect(deriveKey('123', new Set())).toBe('question')
    expect(deriveKey('Âge', new Set(['age']))).toBe('age_2')
    expect(deriveKey('', new Set())).toBe('question')
  })

  test('renaming a key rewrites the rules, deleting a question drops them', () => {
    const renamed = renameKey(form(), 'age', 'years')
    expect(renamed.pages[0]!.questions[1]!.logic!.when.question).toBe('years')
    expect(renamed.pages[1]!.logic!.when.question).toBe('years')
    const dropped = dropKeys(form(), new Set(['age']))
    expect(dropped.pages[0]!.questions[1]!.logic).toBeNull()
    expect(dropped.pages[1]!.logic).toBeNull()
  })
})

describe('the draft and the body of PUT …/form', () => {
  test('a round trip keeps the form, drops the local fields and an empty default', () => {
    const f: SurveyForm = { pages: [{ id: 'p', title: 't', description: '', logic: null, questions: [{ id: 'q', key: 'k', type: 'yes_no', label: 'L', help: '', placeholder: '', required: true, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null }] }] }
    expect(toForm(toDraft(f))).toEqual(f)
    const d = toDraft(f)
    d.pages[0]!.questions[0]!.default_value = ''
    expect(toForm(d).pages[0]!.questions[0]!.default_value).toBeNull()
  })

  test('new questions: choices start with two options, a Likert grid with five columns and a row', () => {
    const d = toDraft({ pages: [{ id: 'p', title: '', description: '', logic: null, questions: [] }] })
    expect(newQuestion('single_choice', 'Q', d).options.map((o) => o.value)).toEqual(['1', '2'])
    const l = newQuestion('likert', 'Q', d)
    expect(l.options).toHaveLength(5)
    expect(l.rows).toHaveLength(1)
    expect(newQuestion('short_text', 'Mon nom', d).key).toBe('mon_nom')
  })
})

describe('the checks the builder mirrors', () => {
  const ctx = { anonymous: false, publicAccess: false }
  test('a clean form has no problem', () => {
    expect(formProblems(form(), ctx)).toEqual([])
  })

  test('empty label, duplicate key, missing options, a rule naming a later question', () => {
    const d = form()
    d.pages[0]!.questions[0]!.label = ' '
    d.pages[0]!.questions[1]!.key = 'age'
    d.pages[0]!.questions.push(newQuestion('single_choice', 'Choix', d))
    d.pages[0]!.questions[2]!.options = []
    d.pages[0]!.questions[0]!.logic = rule('why', 'is_empty')
    const codes = formProblems(d, ctx).map((p) => p.code)
    expect(codes).toEqual(expect.arrayContaining(['label', 'key_taken', 'options', 'rule']))
  })

  test('an institutional-ID question is a problem on an anonymous or public survey only', () => {
    const d = form()
    d.pages[0]!.questions[0]!.type = 'short_text'
    d.pages[0]!.questions[0]!.institutional_id = true
    expect(formProblems(d, ctx)).toEqual([])
    expect(formProblems(d, { anonymous: true, publicAccess: false }).map((p) => p.code)).toEqual(['institutional'])
    expect(formProblems(d, { anonymous: false, publicAccess: true }).map((p) => p.code)).toEqual(['institutional'])
  })
})

describe('rules (the preview)', () => {
  const types = { age: 'number', pick: 'multiple_choice', yes: 'yes_no' } as const
  test('comparisons per type', () => {
    expect(shown(rule('age', 'gt', 18), { age: 20 }, types)).toBe(true)
    expect(shown(rule('age', 'gt', 18), { age: 3 }, types)).toBe(false)
    expect(shown(rule('age', 'gt', 18), {}, types)).toBe(false)
    expect(shown(rule('pick', 'contains', 'a'), { pick: ['a', 'b'] }, types)).toBe(true)
    expect(shown(rule('yes', 'equals', true), { yes: true }, types)).toBe(true)
    expect(shown(rule('age', 'is_empty'), {}, types)).toBe(true)
  })

  test('hide, groups and no rule', () => {
    expect(shown(null, {}, types)).toBe(true)
    expect(shown({ action: 'hide', when: rule('age', 'gt', 18).when }, { age: 20 }, types)).toBe(false)
    expect(shown({ action: 'show', when: { any: [rule('age', 'lt', 5).when, rule('yes', 'equals', true).when] } }, { age: 20, yes: true }, types)).toBe(true)
    expect(shown({ action: 'show', when: { all: [rule('age', 'lt', 5).when, rule('yes', 'equals', true).when] } }, { age: 20, yes: true }, types)).toBe(false)
  })
})
