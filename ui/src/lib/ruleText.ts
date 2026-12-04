/**
 * Huma's schema failures in words about the entered value. Kept free of
 * imports so lib/api.ts can use it for every error message (toasts too).
 */
export function describeRule(message: string, value?: string): string {
  const max = message.match(/expected length <= (\d+)/)
  if (max) return value === undefined ? `too long: at most ${max[1]} characters` : `too long: ${value.length} characters, at most ${max[1]}`

  const min = message.match(/expected length >= (\d+)/)
  if (min) return !value ? (min[1] === '1' ? 'it cannot be empty' : `too short: at least ${min[1]} characters`) : `too short: ${value.length} characters, at least ${min[1]}`

  const pattern = message.match(/expected string to match pattern (.+)$/)
  if (pattern) {
    const bad = value === undefined ? null : firstBadCharacter(pattern[1], value)
    if (bad === ' ') return 'spaces are not allowed'
    if (bad !== null) return `'${bad}' is not allowed here`

    return 'it does not have the required form'
  }

  const required = message.match(/expected required property (\S+) to be present/)
  if (required) return `${required[1]} is missing`

  return message
}

/** The first character that makes `value` fail a simple ^[first][rest]*$ pattern, when one can be named. */
function firstBadCharacter(pattern: string, value: string): string | null {
  let re: RegExp
  try {
    re = new RegExp(pattern)
  } catch {
    return null
  }
  for (let i = 1; i <= value.length; i++) {
    // the shortest prefix that cannot start a match names the culprit
    const prefix = value.slice(0, i)
    if (!re.test(prefix) && !re.test(prefix + 'a') && !re.test(prefix + '0')) return value[i - 1]
  }

  return null
}
