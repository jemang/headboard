import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MailWarning, RotateCcw, Save } from 'lucide-react'
import { api, type KindPrefs, type Me, type NotifyPrefs, type Severity } from '../lib/api'
import { Badge, Button, ErrorNote, Input, Section } from '../components/ui'
import { useToast } from '../components/toastContext'
import { Tip } from '../components/Tip'
import { deliverableEmail, mailTarget } from '../lib/notifyPrefs'
import { SEVERITY } from '../lib/notifications'
import { SEVERITIES, effectiveEmail, kindChanges, kindsOf, overridesOf, severityHint, type KindOverrides } from '../lib/notifyKinds'
import { cn } from '../lib/cn'

function prefsOf(me: Me): NotifyPrefs {
  return {
    email: me.user.notifyEmail ?? '',
    critical: me.user.emailCritical ?? true,
    important: me.user.emailImportant ?? true,
    info: me.user.emailInfo ?? false,
  }
}

const NO_KINDS: KindPrefs[] = []
const NO_OVERRIDES: KindOverrides = {}

/**
 * Your own notification e-mail. Only owners and admins get notifications, and
 * only you can change yours: the server takes no account id. In-app is always on.
 */
export function NotifySection({ me }: { me: Me }) {
  const toast = useToast()
  const qc = useQueryClient()
  const saved = prefsOf(me)
  const [prefs, setPrefs] = useState<NotifyPrefs>(saved)
  const kindsQuery = useQuery({ queryKey: ['notify-prefs'], queryFn: api.notifyPrefs })
  // Whether this server sends e-mail at all; until it does, nothing chosen below is sent.
  const server = useQuery({ queryKey: ['key-reminder'], queryFn: api.keyReminder })
  const mailOff = server.data?.enabled === false
  const kinds = kindsQuery.data?.kinds ?? NO_KINDS
  const savedOverrides = kindsQuery.data ? overridesOf(kindsQuery.data.kinds) : NO_OVERRIDES
  // null until the person changes a kind: then the draft replaces what was saved
  const [draft, setDraft] = useState<KindOverrides | null>(null)
  const overrides = draft ?? savedOverrides
  const changes = kindChanges(savedOverrides, overrides)

  const save = useMutation({
    mutationFn: () => api.setNotifyPrefs({ ...prefs, email: prefs.email.trim(), ...(changes.length ? { kinds: changes } : {}) }),
    onSuccess: async (next) => {
      qc.setQueryData(['me'], next)
      void qc.invalidateQueries({ queryKey: ['key-reminder'] })
      await qc.invalidateQueries({ queryKey: ['notify-prefs'] })
      setDraft(null)
      toast.ok('Notification settings saved')
    },
  })

  const switches: Record<Severity, boolean> = { critical: prefs.critical, important: prefs.important, info: prefs.info }
  const trimmed = prefs.email.trim()
  const badEmail = trimmed !== '' && !deliverableEmail(trimmed)
  const changed =
    trimmed !== saved.email ||
    prefs.critical !== saved.critical ||
    prefs.important !== saved.important ||
    prefs.info !== saved.info ||
    changes.length > 0
  const target = mailTarget({ email: me.user.email, notifyEmail: trimmed }, prefs, Object.values(overrides).some(Boolean))
  const signInDeliverable = deliverableEmail(me.user.email)

  return (
    <Section title="Notifications" id="notifications">
      <form
        className="max-w-xl space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
          Which notifications you also get by e-mail. They always appear under the bell.
          <Tip
            label="How e-mail choices work"
            content="Choose by severity, and for any single kind. A choice for a kind wins over its severity switch; default means the severity switch decides."
          />
        </p>

        {mailOff && (
          <div role="alert" className="flex gap-2 rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm" data-testid="mail-off">
            <MailWarning className="mt-0.5 size-4 shrink-0 text-warn" aria-hidden />
            <span>
              <span className="font-medium">E-mail is off on this server.</span> Nothing below is sent until <code className="font-mono">HEADBOARD_SMTP_HOST</code> is set; your
              choices are kept for then.
            </span>
          </div>
        )}

        <fieldset className="space-y-2">
          <legend className="mb-1 text-xs text-muted-foreground">E-mail me, by severity</legend>
          {SEVERITIES.map((id) => {
            const sev = SEVERITY[id]
            const hint = severityHint(kinds, id)

            return (
              <label key={id} className="flex items-start gap-3 rounded-lg border border-border bg-surface-1 px-3 py-2.5 text-sm">
                <input type="checkbox" className="mt-1" checked={prefs[id]} onChange={(e) => setPrefs({ ...prefs, [id]: e.target.checked })} />
                <span className="space-y-0.5">
                  <span className={cn('inline-flex items-center gap-1.5 font-medium', sev.text)}>
                    <span aria-hidden className={cn('size-2 rounded-full', sev.dot)} />
                    {sev.label}
                    {id === 'critical' && prefs.critical && <span className="font-normal text-muted-foreground">· on unless you turn it off</span>}
                  </span>
                  {hint && <span className="block text-xs text-muted-foreground">{hint}</span>}
                </span>
              </label>
            )
          })}
        </fieldset>

        {kinds.length > 0 && (
          // 24 switches at once is too many to take in: they open on demand.
          <details className="group rounded-lg border border-border bg-surface-1 px-3 py-2" open={Object.keys(overrides).length > 0 || undefined}>
            <summary className="flex min-h-11 cursor-pointer items-center text-sm font-medium md:min-h-8">
              Choose per kind{Object.keys(overrides).length > 0 ? ` (${Object.keys(overrides).length} set by you)` : ''}
            </summary>
            <div className="pt-2">
              <KindEmailList kinds={kinds} switches={switches} overrides={overrides} onChange={setDraft} unsaved={changes.length > 0} mailOff={mailOff} />
            </div>
          </details>
        )}
        {kindsQuery.error && <ErrorNote error={kindsQuery.error} />}

        {!prefs.critical && (
          <div role="alert" className="flex gap-2 rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm">
            <MailWarning className="mt-0.5 size-4 shrink-0 text-warn" aria-hidden />
            <span>
              You will get no e-mail about critical events. When Headboard&apos;s key expires the dashboard stops syncing with
              Headscale without telling you, and an outage or a locked account waits until you next open Headboard.
            </span>
          </div>
        )}

        <label className="block space-y-1">
          <span className="text-xs text-muted-foreground">Send them to (optional)</span>
          <Input type="email" value={prefs.email} onChange={(v) => setPrefs({ ...prefs, email: v })} placeholder={signInDeliverable ? me.user.email : 'you@example.com'} />
          {badEmail ? (
            <span className="block text-xs text-danger">Give one plain address that can receive mail, such as ops@example.com.</span>
          ) : (
            <span className="block text-xs text-muted-foreground">
              Empty means your sign-in address{signInDeliverable ? '' : ', which cannot receive mail'}.
            </span>
          )}
        </label>

        <p className="text-sm" data-testid="mail-target">
          {mailOff ? null : target.address ? (
            <>
              E-mail goes to <span className="font-medium">{target.address}</span>.
            </>
          ) : target.reason === 'all-off' ? (
            <span className="text-warn">You get no notification e-mail.</span>
          ) : (
            <span className="text-warn">E-mail cannot reach you: {target.tried || 'your sign-in address'} is not an address that can receive mail. Add one above.</span>
          )}
        </p>

        {save.error && <ErrorNote error={save.error} />}

        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" variant="primary" icon={Save} disabled={!changed || badEmail || save.isPending}>
            {save.isPending ? 'Saving…' : 'Save'}
          </Button>
          {/* A reset or a toggle only changes the form; the old choices apply until Save. */}
          <span role="status" className="text-sm text-warn" data-testid="unsaved">
            {changed && !save.isPending ? 'Unsaved changes: e-mails follow your saved settings until you save.' : ''}
          </span>
        </div>
      </form>
    </Section>
  )
}

/**
 * Every notification kind with its own e-mail switch. Each row shows whether
 * the kind is mailed now and whether that comes from its severity switch
 * ("default") or a choice for this kind ("custom").
 */
export function KindEmailList({
  kinds,
  switches,
  overrides,
  onChange,
  unsaved = false,
  mailOff = false,
}: {
  kinds: KindPrefs[]
  switches: Record<Severity, boolean>
  overrides: KindOverrides
  onChange: (next: KindOverrides) => void
  /** The choices shown differ from the saved ones: the summary is a preview until Save. */
  unsaved?: boolean
  /** The server sends no e-mail, so the count would be a promise it cannot keep. */
  mailOff?: boolean
}) {
  const mailed = kinds.filter((k) => effectiveEmail(k, switches, overrides)).length
  const custom = Object.keys(overrides).length

  const set = (kind: string, email: boolean) => onChange({ ...overrides, [kind]: email })
  const reset = (kind: string) => {
    const next = { ...overrides }
    delete next[kind]
    onChange(next)
  }

  return (
    <fieldset className="space-y-3" data-testid="kind-email-list">
      <legend className="mb-1 text-xs text-muted-foreground">E-mail me, by kind</legend>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm" data-testid="kind-email-summary">
          {mailOff ? (
            <>Would e-mail <span className="font-medium">{mailed}</span> of {kinds.length} kinds once e-mail is on</>
          ) : (
            <>You get <span className="font-medium">{mailed}</span> of {kinds.length} kinds by e-mail</>
          )}
          {custom > 0 ? `; ${custom} set by you` : ''}.
          {unsaved && <span className="text-warn"> Preview, not saved yet.</span>}
        </p>
        {custom > 0 && (
          <Button variant="ghost" icon={RotateCcw} onClick={() => onChange({})}>
            Reset all to default
          </Button>
        )}
      </div>

      {SEVERITIES.map((sevId) => {
        const list = kindsOf(kinds, sevId)
        if (list.length === 0) return null
        const sev = SEVERITY[sevId]

        return (
          <div key={sevId} className="space-y-1.5">
            <h3 className={cn('inline-flex items-center gap-1.5 text-xs font-medium', sev.text)}>
              <span aria-hidden className={cn('size-2 rounded-full', sev.dot)} />
              {sev.label}
              <span className="font-normal text-muted-foreground">· default {switches[sevId] ? 'on' : 'off'}</span>
            </h3>
            <ul className="divide-y divide-border rounded-xl border border-border bg-surface-1">
              {list.map((k) => {
                const on = effectiveEmail(k, switches, overrides)
                const own = k.kind in overrides
                const id = `kind-email-${k.kind.replace(/[^a-z0-9]/gi, '-')}`

                return (
                  <li key={k.kind} className="flex items-start gap-3 px-3 py-2.5 text-sm" data-kind={k.kind} data-email={on} data-custom={own}>
                    <input
                      id={id}
                      type="checkbox"
                      role="switch"
                      className="mt-1"
                      checked={on}
                      // One name built from its parts, so it reads "Server offline, default, e-mailed"
                      // rather than whatever spacing the label's layout gives.
                      aria-label={`${k.label}, ${own ? 'custom' : 'default'}, ${on ? 'e-mailed' : 'not e-mailed'}`}
                      aria-describedby={`${id}-hint`}
                      onChange={(e) => set(k.kind, e.target.checked)}
                    />
                    <span className="min-w-0 flex-1 space-y-0.5">
                      <label htmlFor={id} className="flex flex-wrap items-center gap-1.5 font-medium">
                        {k.label}
                        <Badge tone={own ? 'accent' : 'neutral'}>{own ? 'custom' : 'default'}</Badge>
                      </label>
                      <span id={`${id}-hint`} className="block text-xs text-muted-foreground">
                        {k.description}
                      </span>
                    </span>
                    {own && (
                      <Button variant="ghost" icon={RotateCcw} ariaLabel={`Reset ${k.label} to default`} onClick={() => reset(k.kind)}>
                        Reset
                      </Button>
                    )}
                  </li>
                )
              })}
            </ul>
          </div>
        )
      })}
    </fieldset>
  )
}
