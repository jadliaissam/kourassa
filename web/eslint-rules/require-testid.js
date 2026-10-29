// Every intrinsic JSX element (lowercase tag such as <div>, <button>) must
// carry a data-testid attribute; literal values must be kebab-case and unique
// within the file. Components (capitalized or member tags such as <Foo>,
// <motion.div>) are exempt: the ui/ kit takes a required testId prop instead,
// except third-party DOM components listed in the `components` option
// (default ['Link']). Identical literals in mutually exclusive branches are
// still reported as duplicates; give each branch its own id.
// Roadmap 2.7: naming is <screen>-<element>[-<variant>]; dynamic ids (for
// example `roster-row-${id}`) are allowed and only literal values are checked.

const ATTR = 'data-testid'
const KEBAB = /^[a-z0-9]+(?:-[a-z0-9]+)*$/

function tagName(name) {
  if (name.type === 'JSXIdentifier') return name.name
  if (name.type === 'JSXNamespacedName') return `${name.namespace.name}:${name.name.name}`
  return null // JSXMemberExpression: a component
}

function isIntrinsic(name) {
  const tag = tagName(name)
  return tag !== null && /^[a-z]/.test(tag)
}

/** Literal string value of a JSX attribute, or null when it is dynamic. */
function literalValue(value) {
  if (!value) return null
  if (value.type === 'Literal' && typeof value.value === 'string') return value.value
  if (value.type === 'JSXExpressionContainer') {
    const e = value.expression
    if (e.type === 'Literal' && typeof e.value === 'string') return e.value
    if (e.type === 'TemplateLiteral' && e.expressions.length === 0) return e.quasis[0].value.cooked
  }
  return null
}

/** @type {import('eslint').Rule.RuleModule} */
const rule = {
  meta: {
    type: 'problem',
    docs: { description: 'Require a unique kebab-case data-testid on every intrinsic JSX element' },
    schema: [
      {
        type: 'object',
        properties: { components: { type: 'array', items: { type: 'string' }, uniqueItems: true } },
        additionalProperties: false,
      },
    ],
    messages: {
      missing: '<{{tag}}> needs a data-testid attribute (kebab-case <screen>-<element>[-<variant>]).',
      empty: '<{{tag}}> has an empty data-testid.',
      format: 'data-testid "{{value}}" must be kebab-case (lowercase letters, digits and single dashes).',
      duplicate: 'data-testid "{{value}}" is already used in this file.',
    },
  },
  create(context) {
    const seen = new Set()
    // Third-party components that render DOM themselves (e.g. TanStack <Link>)
    // and must therefore be given a data-testid like intrinsic elements.
    const components = new Set(context.options[0]?.components ?? ['Link'])
    const required = (name) => isIntrinsic(name) || components.has(tagName(name))
    return {
      JSXOpeningElement(node) {
        const attr = node.attributes.find(
          (a) => a.type === 'JSXAttribute' && a.name.type === 'JSXIdentifier' && a.name.name === ATTR,
        )
        if (!attr) {
          if (required(node.name)) context.report({ node, messageId: 'missing', data: { tag: tagName(node.name) } })
          return
        }
        if (!attr.value) {
          context.report({ node: attr, messageId: 'empty', data: { tag: tagName(node.name) ?? 'element' } })
          return
        }
        const value = literalValue(attr.value)
        if (value === null) return
        if (value === '') {
          context.report({ node: attr, messageId: 'empty', data: { tag: tagName(node.name) ?? 'element' } })
        } else if (!KEBAB.test(value)) {
          context.report({ node: attr, messageId: 'format', data: { value } })
        } else if (seen.has(value)) {
          context.report({ node: attr, messageId: 'duplicate', data: { value } })
        } else {
          seen.add(value)
        }
      },
    }
  },
}

export default rule
