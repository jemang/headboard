/**
 * Headscale's rule for user names, as its own code checks it on create and
 * rename (hscontrol/util.ValidateUsername in the pinned v0.29.3). The server
 * runs that exact function before calling Headscale; this copy only lets the
 * form say what is wrong before anything is sent.
 */
export const USER_NAME_RULE =
  "A user name is 2 to 63 characters, starts with a letter, and has only letters, digits, '-', '.', '_' and at most one '@'."

/** Headboard's own cap (the API schema's maxLength); Headscale's rule has no upper bound. */
export const USER_NAME_MAX = 63

/**
 * Why Headscale would refuse the name, as one short sentence; null when it is
 * fine. The checks are Headscale's; the words are plain, because the form
 * shows only this sentence as the error (the full rule stays in the help line).
 */
export function userNameProblem(name: string): string | null {
  if (name === '') return null // nothing typed yet: the button is off, no message
  // Headscale counts bytes and looks at the first byte
  if (new TextEncoder().encode(name).length < 2) return 'Too short: at least 2 characters.'
  if (!/^\p{L}/u.test(name)) return 'It must start with a letter.'
  if ([...name].length > USER_NAME_MAX) return `Too long: ${[...name].length} characters, at most ${USER_NAME_MAX}.`

  let at = 0
  for (const ch of name) {
    if (/^[\p{L}\p{Nd}._-]$/u.test(ch)) continue
    if (ch === '@') {
      if (++at > 1) return "Only one '@' is allowed."
      continue
    }

    return /\s/u.test(ch) ? 'Spaces are not allowed.' : `'${ch}' is not allowed in a user name.`
  }

  return null
}
