// Trusted Types (M8-T09, security/trusted-types). The CSP of the web nginx
// (web/nginx/security.conf) sets `require-trusted-types-for 'script'`: an
// HTML sink (innerHTML, dangerouslySetInnerHTML) then takes a TrustedHTML
// value only, never a string, so text that skipped the sanitizer cannot
// reach the DOM as markup. The one way to make that value is the
// `sanitize-html` policy here: its input is Markdown source, rendered and
// sanitized by renderMarkdown (marked, then DOMPurify with the allow-list;
// raw HTML in the source shows as text). DOMPurify parses with its own
// internal `dompurify` policy, which the CSP lists too.
//
// Without Trusted Types (jsdom, an older browser) the sanitized string is
// used as before. If the policy cannot be created (a name the CSP does not
// list, a second creation), the string is used too and the enforcing
// browser refuses the sink: it fails closed.
// Spec: docs/specs/web-app.md ("Trusted Types and security headers").
import { renderMarkdown } from './render'

/** The policy's name, listed by the CSP's trusted-types directive. */
export const POLICY_NAME = 'sanitize-html'

interface HTMLPolicy {
  createHTML(input: string): TrustedHTML
}

interface PolicyFactory {
  createPolicy(name: string, rules: { createHTML: (input: string) => string }): HTMLPolicy
}

let policy: HTMLPolicy | null | undefined

function createPolicy(): HTMLPolicy | null {
  const factory = (globalThis as { trustedTypes?: PolicyFactory }).trustedTypes
  if (!factory || typeof factory.createPolicy !== 'function') return null
  try {
    return factory.createPolicy(POLICY_NAME, { createHTML: (source) => renderMarkdown(source) })
  } catch (err) {
    console.warn(`Trusted Types policy ${POLICY_NAME} could not be created`, err)
    return null
  }
}

/**
 * Markdown source as safe HTML for an HTML sink: a TrustedHTML from the
 * `sanitize-html` policy, or the sanitized string without Trusted Types.
 */
export function markdownHTML(source: string): TrustedHTML | string {
  if (policy === undefined) policy = createPolicy()
  return policy ? policy.createHTML(source) : renderMarkdown(source)
}
