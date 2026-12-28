/**
 * What a sudo-gated request does, in words, so the PIN prompt can say what it
 * is unlocking instead of "the change you just made". Keyed on the request the
 * server refused; null for one not listed, and the prompt falls back to a
 * general line. Mirrors the list in internal/api/sudo_test.go.
 */
const ACTIONS: [method: string, path: RegExp, label: string][] = [
  ['PUT', /^\/api\/devices\/\d+\/tags$/, "Changing a device's tags"],
  ['PUT', /^\/api\/devices\/\d+\/routes$/, "Changing a device's routes"],
  ['POST', /^\/api\/devices\/\d+\/expire$/, "Expiring a device's key"],
  ['PUT', /^\/api\/devices\/\d+\/important$/, "Changing a device's offline alert"],
  ['POST', /^\/api\/devices\/\d+\/reassign$/, 'Reassigning a device'],
  ['DELETE', /^\/api\/devices\/\d+$/, 'Removing a device'],
  ['DELETE', /^\/api\/users\/\d+$/, 'Deleting a user'],
  ['POST', /^\/api\/users\/\d+\/rename$/, 'Renaming a user'],
  ['POST', /^\/api\/users\/\d+\/merge$/, 'Merging two users'],
  ['POST', /^\/api\/users\/\d+\/ssh-keys$/, 'Adding an SSH key'],
  ['DELETE', /^\/api\/ssh-keys\/\d+$/, 'Removing an SSH key'],
  ['PUT', /^\/api\/accounts\/\d+\/headscale-user$/, 'Linking an account'],
  ['PUT', /^\/api\/accounts\/\d+\/role$/, "Changing someone's role"],
  ['PUT', /^\/api\/accounts\/\d+\/admission$/, 'Approving or rejecting an account'],
  ['POST', /^\/api\/accounts$/, 'Adding a member'],
  ['POST', /^\/api\/accounts\/\d+\/setup-link$/, 'Making a setup link'],
  ['POST', /^\/api\/accounts\/\d+\/setup-link\/email$/, 'E-mailing a setup link'],
  ['PUT', /^\/api\/accounts\/\d+\/username$/, "Changing someone's username"],
  ['PUT', /^\/api\/accounts\/\d+\/profile$/, "Changing someone's name or e-mail"],
  ['DELETE', /^\/api\/accounts\/\d+$/, 'Deleting an account'],
  ['POST', /^\/api\/accounts\/\d+\/convert$/, 'Converting an account to a password account'],
  ['PUT', /^\/api\/policy$/, 'Saving the policy'],
  ['POST', /^\/api\/preauth-keys\//, 'Revoking a pre-auth key'],
  ['POST', /^\/api\/headscale-keys$/, 'Creating an API key'],
  ['POST', /^\/api\/headscale-keys\/[^/]+\/expire$/, 'Revoking an API key'],
  ['DELETE', /^\/api\/headscale-keys\/[^/]+$/, 'Deleting an API key'],
  ['DELETE', /^\/api\/preauth-keys\/[^/]+$/, 'Deleting a pre-auth key'],
  ['POST', /^\/api\/registrations\/approve$/, 'Approving a registration'],
  ['POST', /^\/api\/registrations\/reject$/, 'Rejecting a registration'],
  ['POST', /^\/api\/ssh\/agents$/, 'Adding an agent'],
  ['POST', /^\/api\/ssh\/agents\/\d+\/rotate$/, "Rotating an agent's token"],
  ['POST', /^\/api\/ssh\/agents\/\d+\/update$/, 'Updating an agent'],
  ['DELETE', /^\/api\/ssh\/agents\/\d+$/, 'Revoking an agent'],
  ['PUT', /^\/api\/ssh\/access\//, 'Changing SSH access'],
  ['DELETE', /^\/api\/ssh\/access\//, 'Removing a server from SSH access'],
  ['POST', /^\/api\/ssh\/targets\//, 'Binding a server to an agent'],
  ['DELETE', /^\/api\/ssh\/targets\//, 'Unbinding a server'],
  ['POST', /^\/api\/me\/password$/, 'Changing your password'],
  ['PUT', /^\/api\/me\/notifications$/, 'Changing your notification settings'],
  ['POST', /^\/api\/key-reminders\/test$/, 'Sending a test e-mail'],
  ['PUT', /^\/api\/settings\//, 'Changing a setting'],
  ['DELETE', /^\/api\/settings\//, 'Resetting a setting'],
]

export function sudoActionLabel(method: string | undefined, path: string): string | null {
  const m = (method ?? 'GET').toUpperCase()
  const p = path.split('?')[0]

  return ACTIONS.find(([am, re]) => am === m && re.test(p))?.[2] ?? null
}
