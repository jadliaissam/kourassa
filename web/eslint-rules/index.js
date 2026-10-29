// Local ESLint plugin with the project's custom rules; registered as
// "kourassa" in eslint.config.js.
import requireTestid from './require-testid.js'

export default {
  meta: { name: 'eslint-plugin-kourassa' },
  rules: { 'require-testid': requireTestid },
}
