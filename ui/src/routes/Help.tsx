import { useState, type ReactNode } from 'react'
import { useHashScroll } from '../lib/useHashScroll'
import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'
import { ErrorNote, Input, Mono, Section } from '../components/ui'
import { Tip } from '../components/Tip'
import { Link } from '../lib/router'
import { operatorCommand } from '../lib/operatorCommand'
import { serverRegistrationCommand } from '../lib/serverRegistrationCommand'
import { TagSelector } from '../components/TagSelector'
import { policyQuery } from '../lib/policyQuery'
import { headboardUrl, insecureInstallUrl, sshAgentInstallCommand } from '../lib/sshAccess'

/** Headboard's own ideas, one line each: what the rest of the app assumes you know. */
const HOW: [string, string][] = [
  ['Effective rules', "Computed by Headscale's own policy engine inside Headboard, so what you see is what the server enforces."],
  ['Policy changes', 'Edits are staged; nothing reaches Headscale until Save policy, and Headscale refuses a policy whose tests fail.'],
  ['Accounts and users', 'An account signs in to Headboard and has a role; a Headscale user owns devices. Link them on People.'],
  ['Roles', 'Owner, admin, network admin, auditor and member: from everything, down to only your own devices.'],
  ['Sudo PIN', 'Dangerous actions ask for your 6-digit PIN, then stay unlocked for 5 minutes.'],
  ['SSH access', 'Access control › SSH rules says who may connect; SSH access writes their keys onto servers through an agent.'],
  ['Approvals', 'Devices join through a pending request that someone approves on Keys; routes are approved on Devices.'],
]

export function Help({ capabilities }: { capabilities: string[] }) {
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  // Empty, like the other fields: a ready command for a guessed subnet is easy to run by mistake.
  const [cidrs, setCidrs] = useState('')
  const [exitNode, setExitNode] = useState('')
  const [pingTarget, setPingTarget] = useState('')
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const policy = useQuery(policyQuery(capabilities))
  const url = registrationInfo.data?.headscalePublicUrl
  useHashScroll(registrationInfo.status)

  return (
    <div className="space-y-6">
      <header>
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          Help
          <Tip label="About these commands" content="These commands contain no key and do not connect a device by themselves: running one creates a request that you approve in Headboard." />
        </h1>
        <p className="text-sm text-muted-foreground">Copy a command, run it on the device, then approve it in Headboard.</p>
      </header>

      <Section title="How Headboard works">
        <dl className="divide-y divide-border rounded-xl border border-border bg-surface-1 text-sm">
          {HOW.map(([term, text]) => (
            <div key={term} className="grid gap-1 px-4 py-2.5 sm:grid-cols-[11rem_1fr] sm:gap-4">
              <dt className="font-medium">{term}</dt>
              <dd className="text-muted-foreground">{text}</dd>
            </div>
          ))}
        </dl>
      </Section>

      <Section title="Install Tailscale" actions={<span className="text-xs text-muted-foreground">Linux and macOS</span>}>
        <div className="grid gap-3">
          <CommandCard
            title="Install the Tailscale client"
            command="curl -fsSL https://tailscale.com/install.sh | sh"
            note="Installing the client does not connect the device to anything. Windows, iOS, and Android install from their own app store instead."
          />
        </div>
      </Section>

      <Section title="Enrol and assign">
        {(registrationInfo.error || policy.error) && <ErrorNote error={registrationInfo.error ?? policy.error} />}
        <div className="grid gap-3 xl:grid-cols-2">
          <article className="min-w-0 space-y-3 rounded-lg border border-border bg-surface-0 p-3">
            <h2 className="text-sm font-semibold">Enrol a device</h2>
            <Link to="/keys#enrol" className="inline-flex h-11 items-center rounded-lg border border-border bg-surface-1 px-3 text-sm font-medium hover:border-accent-500/40 md:h-9">
              Open enrolment
            </Link>
          </article>
          <CommandCard
            title="Enrol a tagged server"
            description="Attach a service tag when the server starts registration."
            command={url && selectedTags.length ? serverRegistrationCommand(url, 'tagged', selectedTags.join(',')) : ''}
            pending={!registrationInfo.error && !url}
            emptyHint="Select at least one saved tag to generate the command."
            note={<>Every tag must be allowed by your policy’s <code>tagOwners</code>, and the request still needs approval in <Link to="/keys" className="text-accent-700 underline underline-offset-2 dark:text-accent-400">Keys</Link>.</>}
          >
            <Field label="Tags declared in tag owners">
              {policy.isLoading
                ? <p className="text-xs text-muted-foreground">Loading saved tag owners…</p>
                : <TagSelector tags={policy.data?.tokens.tags ?? []} value={selectedTags} onChange={setSelectedTags} />}
            </Field>
          </CommandCard>
        </div>
      </Section>

      <Section title="Route traffic">
        <div className="grid gap-3 xl:grid-cols-2">
          <CommandCard
            title="Advertise subnet routes"
            description="Expose private networks behind an already enrolled Linux router."
            command={operatorCommand('advertise-subnet', cidrs)}
            emptyHint="Enter one or more CIDR routes to generate the command."
            note="Enable IP forwarding on the router, then approve the advertised routes in its device details on Devices."
          >
            <Field label="CIDR routes"><Input value={cidrs} onChange={setCidrs} placeholder="10.0.0.0/24,192.168.1.0/24" /></Field>
          </CommandCard>
          <CommandCard
            title="Accept approved routes"
            description="Let this device use approved subnet routes."
            command={operatorCommand('accept-routes')}
            note="This does not advertise a route or grant access. The tailnet policy still determines which traffic is permitted."
          />
          <CommandCard
            title="Advertise an exit node"
            description="Offer this device as a gateway for other devices’ internet traffic."
            command={operatorCommand('advertise-exit')}
            note="Enable IP forwarding, then approve the exit node in its device details on Devices before anyone can use it."
          />
          <CommandCard
            title="Use an exit node"
            description="Send this device’s internet traffic through an approved exit node."
            command={operatorCommand('use-exit', exitNode)}
            emptyHint="Enter the approved exit node hostname to generate the command."
            note="The chosen exit node must be approved, and policy must allow this device to use internet routing."
          >
            <Field label="Exit node hostname"><Input value={exitNode} onChange={setExitNode} placeholder="gateway" /></Field>
          </CommandCard>
        </div>
        <p className="text-xs text-muted-foreground">
          Platform-specific IP-forwarding instructions are in the{' '}
          <a className="text-accent-700 underline underline-offset-2 dark:text-accent-400" href="https://headscale.net/stable/ref/routes/" target="_blank" rel="noreferrer">Headscale routing guide</a>.
        </p>
      </Section>

      <Section title="Secure access and diagnose">
        <div className="grid gap-3 xl:grid-cols-2">
          <CommandCard
            title="Enable Tailscale SSH"
            description="Run a Tailscale SSH server on this device."
            command={operatorCommand('enable-ssh')}
            note="Your SSH policy remains authoritative: enabling the server alone does not grant anyone access."
          />
          <CommandCard title="Inspect connection status" description="List peers, addresses, and the current device state." command={operatorCommand('status')} note="Run this first when a device does not appear or cannot reach a peer." />
          <CommandCard title="Check network paths" description="Check direct-connect and relay conditions for this device." command={operatorCommand('netcheck')} note="Use the output to investigate firewall, NAT, or relay-only connectivity." />
          <CommandCard
            title="Ping a tailnet device"
            description="Test Tailscale reachability to a device by its hostname."
            command={operatorCommand('ping', pingTarget)}
            emptyHint="Enter a device hostname to generate the command."
            note="A successful ping only proves reachability; application access is still governed by policy."
          >
            <Field label="Device hostname"><Input value={pingTarget} onChange={setPingTarget} placeholder="db-1" /></Field>
          </CommandCard>
        </div>
      </Section>

      {capabilities.includes('manage:users') && <SignInForHeadscale loginServer={url} />}
      {capabilities.includes('manage:ssh') && <SshKeyAgent />}
    </div>
  )
}

const LINK = 'text-accent-700 underline underline-offset-2 dark:text-accent-400'

/** Headboard as Headscale's identity provider: turning it on, adding people, and moving users that already exist. */
function SignInForHeadscale({ loginServer }: { loginServer?: string }) {
  const people = <Link to="/people" className={LINK}>People</Link>
  const settings = <Link to="/settings" className={LINK}>Settings</Link>

  return (
    <Section id="sign-in-for-headscale" title="Sign-in for Headscale">
      <div className="grid gap-3 xl:grid-cols-3">
        <StepsCard
          title="Turn it on"
          description="Headscale then signs people in against Headboard."
          note="The secret is shared by Headboard and Headscale and is never stored or shown by Headboard. The signing key is kept encrypted with it; if the database may have been copied, replace the key with the last command."
          steps={[
            { text: 'Generate a secret.', command: 'openssl rand -hex 32', label: 'secret command' },
            {
              text: <>Add it to Headboard’s <code>.env</code>, make sure <code>HEADSCALE_PUBLIC_URL</code> is set there too, and restart Headboard.</>,
              command: 'HEADBOARD_OIDC_PROVIDER_SECRET=<the secret>',
              label: 'environment line',
            },
            { text: <>On {settings}, copy the <code>oidc</code> block into Headscale’s <code>config.yaml</code>, put the same secret in it, and restart Headscale.</> },
            { text: 'Later, to replace the key that signs sign-ins:', command: 'docker exec <container> headboard oidc-rotate-key', label: 'key rotation command' },
          ]}
        />
        <StepsCard
          title="Add a member"
          description="One account in Headboard; they connect their own devices."
          note="The setup link works once and for 72 hours. A member sees only their own devices in Headboard. Rejecting their account on People stops new sign-ins at once."
          steps={[
            { text: <>On {people}, choose Add member. Send them the setup link it shows.</> },
            { text: 'They open the link and choose their own password.' },
            {
              text: 'On their device they run this, sign in with their e-mail and password, and confirm.',
              command: loginServer ? `tailscale up --login-server ${loginServer}` : '',
              label: 'device sign-in command',
              hint: 'The Headscale address is not known yet.',
            },
          ]}
        />
        <StepsCard
          title="Move existing users"
          description="For people who already signed in through another provider."
          note="Each statement gives a Headscale user the identifier Headscale looks for at the next sign-in through Headboard, so the person keeps their user, devices and addresses. Without it Headscale would make a second user with the same name, and the policy would stop compiling. Headboard only prints the statements; it never opens Headscale’s database."
          steps={[
            { text: <>On {people}, open each person’s account and choose More, Convert to password account. Send them the link it shows.</> },
            { text: 'Print the statements.', command: 'docker exec <container> headboard oidc-identifiers', label: 'identifier command' },
            { text: 'Stop Headscale, back up its database, run the statements against it, change its oidc block, and start it.' },
          ]}
        />
      </div>
    </Section>
  )
}

/** The agent that writes SSH keys runs on other machines: how it gets there and stays current. */
function SshKeyAgent() {
  const health = useQuery({ queryKey: ['health'], queryFn: api.health })
  const running = health.data?.version.replace(/^v/, '')
  const url = headboardUrl()
  const sshAccess = <Link to="/ssh" className={LINK}>SSH access</Link>

  return (
    <Section title="SSH key agent">
      <div className="grid gap-3 xl:grid-cols-2">
        <StepsCard
          title="Install the agent"
          description="One agent per Proxmox host or plain server. It writes the SSH keys you assign."
          note="On a Proxmox host the agent reaches every container through pct; on a plain server it manages only that machine. It never creates unix accounts, and Headboard must be reached over https."
          steps={[
            { text: <>On {sshAccess}, under Agents, choose Add agent and name it. Its token is shown once.</> },
            {
              text: 'Run this as root on the host. It installs the agent as a service and asks for the token.',
              command: insecureInstallUrl(url) ? '' : sshAgentInstallCommand(url),
              label: 'agent install command',
              hint: 'Headboard is not reached over https here, and the installer refuses plain http.',
            },
            { text: <>Back on {sshAccess}, approve the server the agent reports, then add unix users and people.</> },
          ]}
        />
        <StepsCard
          title="Update the agent"
          description={running ? `This Headboard runs v${running}. Agents should match it.` : 'Agents should run the same version as Headboard.'}
          note="The agent is downloaded from this Headboard, so update Headboard first: an agent always updates to the version Headboard runs. The agent is not signed, so updating from the menu is off unless the host allows it: with it on, whoever controls Headboard can run code as root on that host."
          steps={[
            { text: <>On {sshAccess}, an agent that is behind is marked “agent … ≠ Headboard”.</> },
            {
              text: 'Run this as root on that host. It fetches the agent from this Headboard and restarts the service.',
              command: 'headboard-agent update',
              label: 'agent update command',
            },
            {
              text: <>To update from {sshAccess} instead (the agent’s menu, Update agent), the host has to allow it: add this line to <code>/etc/headboard-agent/config</code> and restart the service.</>,
              command: 'remote_update=yes',
              label: 'remote update setting',
            },
            { text: 'See what it runs and what it last did.', command: 'headboard-agent status', label: 'agent status command' },
          ]}
        />
      </div>
    </Section>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="block space-y-1"><span className="text-xs text-muted-foreground">{label}</span>{children}</label>
}

export function CommandCard({
  title,
  description,
  command,
  note,
  children,
  emptyHint = 'A value is required to generate this command.',
  pending = false,
}: {
  title: string
  description?: string
  command: string
  note: ReactNode
  children?: ReactNode
  emptyHint?: string
  pending?: boolean
}) {
  return (
    <article className="min-w-0 space-y-3 rounded-lg border border-border bg-surface-0 p-3">
      <div>
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          {title}
          <Tip label={`About ${title.toLowerCase()}`} content={note} />
        </h2>
        {description && <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>}
      </div>
      {children}
      {command
        ? <CommandRow command={command} label={/command$/i.test(title) ? title.toLowerCase() : `${title.toLowerCase()} command`} />
        : <p className="text-xs text-muted-foreground">{pending ? 'Loading the Headscale address…' : emptyHint}</p>}
    </article>
  )
}

function CommandRow({ command, label }: { command: string; label: string }) {
  return (
    <div className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1.5">
      <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
      <Mono compact label={label} value={command} className="shrink-0" />
    </div>
  )
}

interface Step {
  text: ReactNode
  /** Absent for a step done in Headboard; empty when the command cannot be given. */
  command?: string
  /** Names the copy button. */
  label?: string
  /** Shown in place of an empty command. */
  hint?: string
}

/** Commands that only make sense in order, so they are numbered in one card. */
function StepsCard({
  title,
  description,
  note,
  steps,
}: {
  title: string
  description: string
  note: ReactNode
  steps: Step[]
}) {
  return (
    <article className="min-w-0 space-y-3 rounded-lg border border-border bg-surface-0 p-3">
      <div>
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          {title}
          <Tip label={`About ${title.toLowerCase()}`} content={note} />
        </h2>
        <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>
      </div>
      <ol role="list" className="space-y-3">
        {steps.map((step, i) => (
          <li key={i} className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-x-2">
            <span aria-hidden className="font-mono text-xs leading-5 text-muted-foreground tabular-nums">{i + 1}.</span>
            <div className="min-w-0 space-y-1.5">
              <p className="text-sm">{step.text}</p>
              {step.command
                ? <CommandRow command={step.command} label={step.label ?? `step ${i + 1} command`} />
                : step.command === '' && step.hint && <p className="text-xs text-muted-foreground">{step.hint}</p>}
            </div>
          </li>
        ))}
      </ol>
    </article>
  )
}
