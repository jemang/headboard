/**
 * The server's rule for agent names (createSSHAgentInput in
 * internal/api/ssh_agents.go): 1 to 63 characters, a letter or digit first,
 * then letters, digits, '.', '_' or '-'.
 */
export const AGENT_NAME_RULE = "1 to 63 characters: a letter or digit first, then letters, digits, '.', '_' or '-'. No spaces."

/** What is wrong with the name; null when it is fine or nothing is typed yet. */
export function agentNameProblem(name: string): string | null {
  if (name === '') return null
  if (name.length > 63) return 'too long'
  if (!/^[A-Za-z0-9]/.test(name)) return 'it must start with a letter or digit'
  const bad = name.match(/[^A-Za-z0-9._-]/)
  if (bad) return bad[0] === ' ' ? 'spaces are not allowed' : `'${bad[0]}' is not allowed`

  return null
}
