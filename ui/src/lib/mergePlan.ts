import type { MergePlan, TailnetUser } from './api'
import { countOf } from './plural'

/** The confirm dialog's list for a user merge, one plain sentence each. */
export function mergePlanLines(plan: MergePlan, users: TailnetUser[]): string[] {
  const keep = `${plan.keep.name} (OIDC)`
  const lines = [
    `Keeps ${keep}${plan.keep.email ? `, ${plan.keep.email}` : ''}.`,
    `Deletes the hand-made ${plan.remove.name} from Headscale, as the last step.`,
  ]

  if (plan.stale.length) {
    lines.push(
      `${countOf(plan.stale.length, 'device')} already signed in as ${keep}: ${plan.stale.map((d) => d.name).join(', ')}. ${plan.stale.length === 1 ? 'Its old record' : 'Their old records'} under the hand-made user ${plan.stale.length === 1 ? 'is' : 'are'} removed.`,
    )
  } else if (!plan.waiting.length) {
    lines.push('No devices to move: the hand-made user owns none.')
  }

  lines.push(`SSH keys and SSH access of the hand-made user move to ${keep}.`)

  const removeLinked = users.find((u) => u.id === plan.remove.id)?.linkedAccountId
  const keepLinked = users.find((u) => u.id === plan.keep.id)?.linkedAccountId
  if (removeLinked && keepLinked) {
    lines.push(`Its Headboard account is unlinked, because ${keep} already has one.`)
  } else if (removeLinked) {
    lines.push(`Its linked Headboard account moves to ${keep}.`)
  }

  if (plan.peerRefresh === 'save') {
    lines.push(`Then Headboard saves the policy again unchanged, so connected devices get fresh peer lists.`)
  }

  if (plan.oldKeys) {
    lines.push(`${countOf(plan.oldKeys, 'used or expired pre-auth key')} ${plan.oldKeys === 1 ? 'is' : 'are'} deleted with it; ${plan.oldKeys === 1 ? 'it' : 'they'} cannot enrol anything.`)
  }

  return lines
}
