import { useState, type ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { api, type Me } from '../lib/api'
import { Badge, Button, ErrorNote, Section, Status } from '../components/ui'
import { Tip } from '../components/Tip'
import { Tabs } from '../components/Tabs'
import { ChipRadios } from '../components/ChipRadios'
import { useToast } from '../components/toastContext'
import { Download, KeyRound, LockKeyhole, X } from 'lucide-react'
import { PinField } from '../components/Sudo'
import { pinSetupStatus } from '../lib/sudo'
import { useRouter } from '../lib/routerContext'
import { accountTabs, initials, pickAccountTab, pickSecuritySection, securitySections, signInMethod, type AccountTab, type SecuritySection } from '../lib/accountTabs'
import { mailTarget } from '../lib/notifyPrefs'
import { Link } from '../lib/router'
import { NotifySection } from './NotifySection'
import { PasskeysSection } from '../components/PasskeysSection'
import { useInstall } from '../lib/install'

/**
 * Your own account: who you are, how you sign in, and your notification
 * e-mail. The page is split into tabs so each one stays short. The tab lives
 * in the URL (#security, #notifications, or ?tab=), so links open the right
 * one and nothing is stored in the browser. Every panel stays mounted, only
 * hidden, so a half-filled form survives a tab switch.
 */
export function Account({ me }: { me: Me }) {
  const { hash, search, navigate } = useRouter()
  const tabs = accountTabs(me)
  const tab = pickAccountTab(hash, search, tabs)

  return (
    <div className="space-y-6">
      <h1 className="sr-only">Account</h1>
      <ProfileHeader me={me} />

      <div className="space-y-5">
        <Tabs
          items={tabs}
          value={tab}
          onChange={(id) => navigate(`/account#${id}`, { replace: true })}
          label="Account sections"
          idBase="account"
        />

        <Panel id="profile" tab={tab}>
          <ProfileTab me={me} />
          <InstallSection />
        </Panel>
        <Panel id="security" tab={tab}>
          <SecurityTab me={me} />
        </Panel>
        {tabs.some((t) => t.id === 'notifications') && (
          <Panel id="notifications" tab={tab}>
            <NotifySection me={me} />
          </Panel>
        )}
      </div>
    </div>
  )
}

function Panel({ id, tab, children }: { id: AccountTab; tab: AccountTab; children: ReactNode }) {
  return (
    <div role="tabpanel" id={`account-panel-${id}`} aria-labelledby={`account-tab-${id}`} hidden={tab !== id} className="space-y-8">
      {children}
    </div>
  )
}

/** Who is signed in, at a glance. Only what the server already reports. */
function ProfileHeader({ me }: { me: Me }) {
  const name = me.user.displayName.trim()

  return (
    <header className="flex min-w-0 items-center gap-4">
      <span
        aria-hidden
        className="grid size-14 shrink-0 place-items-center rounded-full bg-accent-500/15 text-lg font-semibold text-accent-700 dark:text-accent-400"
      >
        {initials(name, me.user.email)}
      </span>
      <div className="min-w-0 space-y-1">
        <p className="truncate text-display font-semibold lg:text-page" data-testid="profile-name">
          {name || me.user.email}
        </p>
        {name && name !== me.user.email && <p className="truncate text-sm text-muted-foreground">{me.user.email}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone="accent">{me.user.role}</Badge>
          <span className="text-xs text-muted-foreground">{me.local ? 'Local account' : 'Signs in with your identity provider'}</span>
        </div>
      </div>
    </header>
  )
}

function formatWhen(iso?: string): string | null {
  if (!iso) return null
  const d = new Date(iso)
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return null

  return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/**
 * "Install app", only where the browser offers it, and on iOS Safari (which
 * has no install prompt) a hint that can be dismissed for good.
 */
function InstallSection() {
  const install = useInstall()
  if (!install.canInstall && !install.iosHint) return null

  return (
    <Section title="App" id="install">
      {install.canInstall ? (
        <div className="max-w-2xl space-y-2">
          <p className="text-sm text-muted-foreground">Install Headboard to open it from your dock or home screen, in its own window.</p>
          <Button variant="primary" icon={Download} onClick={() => void install.promptInstall()}>
            Install app
          </Button>
        </div>
      ) : (
        <div role="note" className="flex max-w-2xl items-start gap-3 rounded-xl border border-border bg-surface-1 px-3 py-2.5 text-sm">
          <p className="flex-1">To install Headboard, tap Share, then Add to Home Screen.</p>
          <button type="button" aria-label="Dismiss the install hint" onClick={install.dismissIosHint} className="grid size-8 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-surface-2">
            <X aria-hidden className="size-4" />
          </button>
        </div>
      )}
    </Section>
  )
}

function ProfileTab({ me }: { me: Me }) {
  const admin = me.capabilities.includes('manage:keys')
  const target = admin
    ? mailTarget(me.user, { critical: me.user.emailCritical ?? true, important: me.user.emailImportant ?? true, info: me.user.emailInfo ?? false })
    : null
  const since = formatWhen(me.user.createdAt)
  const last = formatWhen(me.user.lastLoginAt)

  return (
    <Section title="Details" tip={<Tip label="About these details" content="What Headboard knows about this account. An owner or admin changes your role and Headscale link on the People page." />}>

      <dl className="max-w-2xl divide-y divide-border rounded-xl border border-border bg-surface-1 text-sm">
        <Row term="Role">
          <span className="font-mono text-xs">{me.user.role}</span>
        </Row>
        <Row term="Headscale user">
          <span className="flex flex-wrap items-center gap-x-2">
            <Status
              ok={me.linked}
              warn={!me.linked}
              label={me.linked ? 'linked to a Headscale user' : me.capabilities.includes('manage:users') ? 'not linked to a Headscale user' : 'not linked to a Headscale user — an admin has to link it'}
            />
            {/* Whoever can link accounts is pointed at the page that does it, not told to ask an admin. */}
            {!me.linked && me.capabilities.includes('manage:users') && (
              <Link to="/people" className="inline-flex min-h-11 items-center text-sm font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-0 dark:text-accent-400">
                Link it on People
              </Link>
            )}
          </span>
        </Row>
        <Row term="Sign-in">{signInMethod(me)}</Row>
        {target && (
          <Row term="Notification e-mail">
            {target.address ? (
              <span className="break-all">{target.address}</span>
            ) : target.reason === 'all-off' ? (
              <span className="text-muted-foreground">none: all e-mail is off</span>
            ) : (
              <span className="text-warn">none: {target.tried} cannot receive mail</span>
            )}
          </Row>
        )}
        {since && <Row term="Account created">{since}</Row>}
        {last && <Row term="Last sign-in">{last}</Row>}
      </dl>
    </Section>
  )
}

function Row({ term, children }: { term: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 px-3 py-2.5 sm:grid-cols-[11rem_1fr] sm:gap-3">
      <dt className="text-xs text-muted-foreground sm:text-sm">{term}</dt>
      <dd className="min-w-0">{children}</dd>
    </div>
  )
}

function SecurityTab({ me }: { me: Me }) {
  const toast = useToast()
  const status = useQuery({ queryKey: ['auth-status'], queryFn: api.authStatus })
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [done, setDone] = useState(false)

  const change = useMutation({
    mutationFn: () => api.changePassword(current, next),
    onSuccess: () => {
      setCurrent('')
      setNext('')
      setConfirm('')
      setDone(true)
      toast.ok('Password changed')
    },
  })

  const mismatch = confirm !== '' && next !== confirm
  const tooShort = next !== '' && next.length < 12
  const ready = current !== '' && next !== '' && !mismatch && !tooShort

  // One section at a time. The others stay mounted, so a half-typed password
  // survives a look at another sub-tab.
  const { hash, navigate } = useRouter()
  const sections = securitySections(me, status.data?.passkeysEnabled ?? false)
  const section = pickSecuritySection(hash, sections)
  const shown = (id: SecuritySection) => ({ hidden: section !== id, 'data-section': id })

  return (
    <>
      {sections.length > 1 && (
        <ChipRadios items={sections} value={section} onChange={(id) => navigate(`/account#${id}`, { replace: true })} label="Security sections" />
      )}

      <div {...shown('password')}>
      <Section title="Password" id="password">
        {me.local ? (
          <form
            className="max-w-sm space-y-3"
            onSubmit={(e) => {
              e.preventDefault()
              change.mutate()
            }}
          >
            <p className="text-sm text-muted-foreground">The password this local account signs in with. Changing it asks for the current one.</p>

            {change.error && <ErrorNote error={change.error} />}

            {done && (
              <div className="rounded-md border border-ok/40 bg-ok/10 px-3 py-2 text-sm">
                Password changed.
              </div>
            )}

            <Field
              label="Current password"
              value={current}
              onChange={setCurrent}
              autoComplete="current-password"
            />
            <Field
              label="New password"
              value={next}
              onChange={setNext}
              autoComplete="new-password"
              hint="At least 12 characters."
              problem={tooShort ? 'Too short — at least 12 characters.' : undefined}
            />
            <Field
              label="Confirm new password"
              value={confirm}
              onChange={setConfirm}
              autoComplete="new-password"
              problem={mismatch ? 'These do not match.' : undefined}
            />

            <Button type="submit" variant="primary" icon={KeyRound} disabled={!ready || change.isPending}>
              {change.isPending ? 'Changing…' : 'Change password'}
            </Button>
          </form>
        ) : (
          <p className="text-sm text-muted-foreground">
            This account signs in through your identity provider, so its password lives there.
          </p>
        )}
      </Section>
      </div>

      <div {...shown('passkeys')}>
        <PasskeysSection me={me} enabled={status.data?.passkeysEnabled ?? false} />
      </div>

      {me.pinSet && (
        <div {...shown('pin')}>
          <PinSection />
        </div>
      )}
    </>
  )
}

/** Change the sudo PIN. The server needs sudo, not a current-PIN field: without an open sudo window the save opens the PIN prompt. */
function PinSection() {
  const toast = useToast()
  const [pin, setPin] = useState('')
  const [confirm, setConfirm] = useState('')
  const change = useMutation({
    mutationFn: () => api.setPin(pin),
    onSuccess: () => {
      setPin('')
      setConfirm('')
      toast.ok('PIN changed')
    },
  })
  const { problem, hint } = pinSetupStatus(pin, confirm)

  return (
    <Section title="Sudo PIN" id="pin">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          change.mutate()
        }}
        className="max-w-md space-y-4"
      >
        <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
          Dangerous actions ask for this PIN.
          <Tip
            label="About the sudo PIN"
            content="After the PIN, dangerous actions stay unlocked for 5 minutes. Changing it needs sudo: if sudo is not already open, you are asked for the current PIN when you save."
          />
        </p>
        <PinField label="New PIN" value={pin} onChange={setPin} />
        <PinField label="Same PIN again" value={confirm} onChange={setConfirm} />
        {problem && <p role="alert" className="text-sm text-danger">{problem}</p>}
        {!problem && hint && <p className="text-sm text-muted-foreground">{hint}</p>}
        {change.error && <ErrorNote error={change.error} />}
        <Button type="submit" variant="primary" icon={LockKeyhole} disabled={pin.length !== 6 || confirm !== pin || problem !== null || change.isPending}>
          {change.isPending ? 'Saving…' : 'Change PIN'}
        </Button>
        <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
          Forgot it?
          <Tip
            label="How to clear a forgotten PIN"
            content={
              <>
                Someone with a shell on the Headboard container can clear it:{' '}
                <code className="font-mono">docker exec &lt;container&gt; headboard reset-pin --email you@example.com</code>
              </>
            }
          />
        </p>
      </form>
    </Section>
  )
}

function Field({
  label,
  value,
  onChange,
  autoComplete,
  hint,
  problem,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  autoComplete: string
  hint?: string
  problem?: string
}) {
  return (
    <label className="block space-y-1">
      <span className="text-xs text-muted-foreground">{label}</span>
      <input
        type="password"
        autoComplete={autoComplete}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="h-11 w-full rounded-lg border border-border bg-surface-1 px-3 text-sm md:h-9"
      />
      {problem ? (
        <span className="block text-xs text-danger">{problem}</span>
      ) : (
        hint && <span className="block text-xs text-muted-foreground">{hint}</span>
      )}
    </label>
  )
}
