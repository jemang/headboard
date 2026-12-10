import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { MergePlan, TailnetUser } from '../lib/api'
import { MergeUserDialog } from './MergeUserDialog'

const users: TailnetUser[] = [
  { id: 3, name: 'erin', email: 'erin@example.com', devices: 0 },
  { id: 4, name: 'erin', email: 'erin@other.example', providerId: 'oidc/erin', devices: 0 },
]

const plan: MergePlan = {
  name: 'erin',
  keep: { id: 4, name: 'erin', email: 'erin@other.example', providerId: 'oidc/erin' },
  remove: { id: 3, name: 'erin', email: 'erin@example.com' },
  stale: [],
  waiting: [],
  activeKeys: [],
  oldKeys: 0,
  sameEmail: false,
  emailNote: 'The e-mails differ (hand-made erin@example.com, identity provider erin@other.example), so Headboard did not merge them automatically. Merge only if they are the same person.',
}

function render(p: MergePlan, needsPin = false) {
  const qc = new QueryClient()
  qc.setQueryData(['user-merge-plan', 3, 4], p)

  return renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <MergeUserDialog pair={{ keep: users[1], remove: users[0] }} users={users} busy={false} needsPin={needsPin} onConfirm={() => {}} onCancel={() => {}} />
    </QueryClientProvider>,
  )
}

// #71: a pair the automatic merge skipped says why before anyone merges it.
describe('MergeUserDialog', () => {
  it('says when the e-mails differ, and still allows the merge', () => {
    const html = render(plan)
    expect(html).toContain('Same person?')
    expect(html).toContain('The e-mails differ (hand-made erin@example.com, identity provider erin@other.example)')
    expect(html.slice(html.lastIndexOf('<button'))).not.toMatch(/disabled=""/)
  })

  it('shows no note when the e-mails match', () => {
    expect(render({ ...plan, emailNote: undefined, sameEmail: true })).not.toContain('Same person?')
  })
})

// #77 and #80: what happens after the merge, and the PIN, are said up front.
describe('MergeUserDialog up front', () => {
  const note = "Headscale keeps the policy in a file, so Headboard cannot refresh the devices' peer lists after the merge. Afterwards, run tailscale down and then tailscale up on the affected devices, or restart their tailscaled."

  it('says a file-mode policy cannot be refreshed, and names the button for it', () => {
    const html = render({ ...plan, peerRefresh: 'file', peerRefreshNote: note })
    expect(html).toContain('Peer lists:')
    expect(html).toContain('keeps the policy in a file')
    expect(html).not.toContain('saves the policy again')
    expect(html).toContain('Merge without refresh')
  })

  it('promises the refresh only when Headboard can save the policy', () => {
    const html = render({ ...plan, peerRefresh: 'save' })
    expect(html).toContain('saves the policy again')
    expect(html).not.toContain('Peer lists:')
    expect(html).toContain('Merge users')
  })

  it('says the sudo PIN comes next when sudo is off', () => {
    expect(render(plan, true)).toContain('asks for your sudo PIN next')
    expect(render(plan, false)).not.toContain('sudo PIN')
  })
})
