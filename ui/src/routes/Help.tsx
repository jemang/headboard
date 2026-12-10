import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'
import { ErrorNote, Input, Mono, Section } from '../components/ui'
import { Link } from '../lib/router'
import { operatorCommand } from '../lib/operatorCommand'
import { serverRegistrationCommand } from '../lib/serverRegistrationCommand'
import { TagSelector } from '../components/TagSelector'
import { policyQuery } from '../lib/policyQuery'

export function Help({ capabilities }: { capabilities: string[] }) {
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const [cidrs, setCidrs] = useState('192.168.1.0/24')
  const [exitNode, setExitNode] = useState('')
  const [pingTarget, setPingTarget] = useState('')
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const policy = useQuery(policyQuery(capabilities))
  const url = registrationInfo.data?.headscalePublicUrl

  return (
    <div className="space-y-6">
      <header>
        <h1 className="text-display font-semibold lg:text-page">Help</h1>
        <p className="max-w-3xl text-sm text-muted-foreground">
          Copy a command, run it on the target device, then use Headboard to approve its registration and routes.
          These commands do not contain a key or automatically connect a device.
        </p>
      </header>

      <Section title="Install Tailscale" actions={<span className="text-xs text-muted-foreground">Linux and macOS</span>}>
        <div className="grid gap-3">
          <CommandCard
            title="Install the Tailscale client"
            description="Install the client on a device that does not have it yet, before enrolling it below."
            command="curl -fsSL https://tailscale.com/install.sh | sh"
            note="Installing the client does not connect the device to anything. Windows, iOS, and Android install from their own app store instead."
          />
        </div>
      </Section>

      <Section title="Enrol and assign" actions={<span className="text-xs text-muted-foreground">manual approval required</span>}>
        {(registrationInfo.error || policy.error) && <ErrorNote error={registrationInfo.error ?? policy.error} />}
        <div className="grid gap-3 xl:grid-cols-2">
          <article className="min-w-0 space-y-3 rounded-lg border border-border bg-surface-0 p-3">
            <div>
              <h2 className="text-sm font-semibold">Enrol a device</h2>
              <p className="mt-0.5 text-sm text-muted-foreground">
                The enrolment command and the registration approval live together on the Keys page.
              </p>
            </div>
            <Link to="/keys#enrol" className="inline-flex h-10 items-center rounded-lg border border-border bg-surface-1 px-3 text-sm font-medium hover:border-accent-500/40 md:h-9">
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

      <Section title="Route traffic" actions={<span className="text-xs text-muted-foreground">review before approving</span>}>
        <div className="grid gap-3 xl:grid-cols-2">
          <CommandCard
            title="Advertise subnet routes"
            description="Expose private networks behind an already enrolled Linux router."
            command={operatorCommand('advertise-subnet', cidrs)}
            emptyHint="Enter one or more CIDR routes to generate the command."
            note={<>Enable IP forwarding on the router, then explicitly approve the advertised routes from its <Link to="/devices" className="text-accent-700 underline underline-offset-2 dark:text-accent-400">device details</Link>.</>}
          >
            <Field label="CIDR routes"><Input value={cidrs} onChange={setCidrs} placeholder="10.0.0.0/24,192.168.1.0/24" /></Field>
          </CommandCard>
          <CommandCard
            title="Accept approved routes"
            description="Let this device use subnet routes that another device has already advertised and Headboard has approved."
            command={operatorCommand('accept-routes')}
            note="This does not advertise a route or grant access. The tailnet policy still determines which traffic is permitted."
          />
          <CommandCard
            title="Advertise an exit node"
            description="Offer this device as a gateway for other devices’ internet traffic."
            command={operatorCommand('advertise-exit')}
            note={<>Enable IP forwarding, then explicitly approve the exit node in its <Link to="/devices" className="text-accent-700 underline underline-offset-2 dark:text-accent-400">device details</Link> before anyone can use it.</>}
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
    </div>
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
  description: string
  command: string
  note: ReactNode
  children?: ReactNode
  emptyHint?: string
  pending?: boolean
}) {
  return (
    <article className="min-w-0 space-y-3 rounded-lg border border-border bg-surface-0 p-3">
      <div>
        <h2 className="text-sm font-semibold">{title}</h2>
        <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>
      </div>
      {children}
      {command ? (
        <div className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1.5">
          <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
          <Mono compact label={/command$/i.test(title) ? title.toLowerCase() : `${title.toLowerCase()} command`} value={command} className="shrink-0" />
        </div>
      ) : <p className="text-xs text-muted-foreground">{pending ? 'Loading the Headscale address…' : emptyHint}</p>}
      <p className="text-xs leading-5 text-muted-foreground">{note}</p>
    </article>
  )
}
