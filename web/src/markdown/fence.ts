/** A Markdown code block of code: a fence longer than any run of backticks in it, so the code cannot close it (M5-T01b). */
export function fenced(code: string, language: string): string {
  const longest = Math.max(2, ...(code.match(/`+/g) ?? []).map((r) => r.length))
  const fence = '`'.repeat(longest + 1)
  return `${fence}${language === 'plaintext' ? '' : language}\n${code}\n${fence}`
}
