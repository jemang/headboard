/** The shortest password the server accepts (internal/auth/setup.go). */
export const MIN_PASSWORD = 12

/**
 * The token of a setup link. It sits after the "#", which a browser never
 * sends to a server, so it is in no access log on the way here.
 */
export function setupToken(hash: string): string {
  return hash.replace(/^#/, '')
}

/** What is wrong with the two password fields, or null when they can be sent or are still being typed. */
export function setupProblem(password: string, confirm: string): string | null {
  if (password === '') return null
  if (password.length < MIN_PASSWORD) return `Use at least ${MIN_PASSWORD} characters.`
  if (confirm !== '' && confirm !== password) return 'The two passwords do not match.'

  return null
}
