import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { MailWarning, Save } from 'lucide-react'
import { api, type Me, type NotifyPrefs } from '../lib/api'
import { Button, ErrorNote, Input, Section } from '../components/ui'
import { useToast } from '../components/toastContext'
import { deliverableEmail, mailTarget } from '../lib/notifyPrefs'
import { SEVERITY } from '../lib/notifications'
import { cn } from '../lib/cn'

function prefsOf(me: Me): NotifyPrefs {
  return {
    email: me.user.notifyEmail ?? '',
    critical: me.user.emailCritical ?? true,
    important: me.user.emailImportant ?? true,
    info: me.user.emailInfo ?? false,
  }
}

const ROWS: { id: 'critical' | 'important' | 'info'; hint: string }[] = [
  { id: 'critical', hint: 'Headscale unreachable, Headboard’s API key expiring within 3 days, repeated failed sign-ins, a policy that does not compile.' },
  { id: 'important', hint: 'Changes other admins make (keys, policy, roles), approvals waiting, keys expiring within 2 weeks.' },
  { id: 'info', hint: 'Routine changes such as a device deleted. Off by default; they are always in the list.' },
]

/**
 * Your own notification e-mail. Only owners and admins get notifications, and
 * only you can change yours: the server takes no account id. In-app is always on.
 */
export function NotifySection({ me }: { me: Me }) {
  const toast = useToast()
  const qc = useQueryClient()
  const saved = prefsOf(me)
  const [prefs, setPrefs] = useState<NotifyPrefs>(saved)

  const save = useMutation({
    mutationFn: () => api.setNotifyPrefs({ ...prefs, email: prefs.email.trim() }),
    onSuccess: (next) => {
      qc.setQueryData(['me'], next)
      void qc.invalidateQueries({ queryKey: ['key-reminder'] })
      toast.ok('Notification settings saved')
    },
  })

  const trimmed = prefs.email.trim()
  const badEmail = trimmed !== '' && !deliverableEmail(trimmed)
  const changed =
    trimmed !== saved.email || prefs.critical !== saved.critical || prefs.important !== saved.important || prefs.info !== saved.info
  const target = mailTarget({ email: me.user.email, notifyEmail: trimmed }, prefs)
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
        <p className="text-sm text-muted-foreground">
          Headboard raises a notification for every owner and admin when something needs attention. You always see them under
          the bell; here you choose which ones you also get by e-mail.
        </p>

        <fieldset className="space-y-2">
          <legend className="mb-1 text-xs text-muted-foreground">E-mail me</legend>
          {ROWS.map((r) => {
            const sev = SEVERITY[r.id]

            return (
              <label key={r.id} className="flex items-start gap-3 rounded-lg border border-border bg-surface-1 px-3 py-2.5 text-sm">
                <input
                  type="checkbox"
                  className="mt-1"
                  checked={prefs[r.id]}
                  onChange={(e) => setPrefs({ ...prefs, [r.id]: e.target.checked })}
                />
                <span className="space-y-0.5">
                  <span className={cn('inline-flex items-center gap-1.5 font-medium', sev.text)}>
                    <span aria-hidden className={cn('size-2 rounded-full', sev.dot)} />
                    {sev.label}
                    {r.id === 'critical' && prefs.critical && <span className="font-normal text-muted-foreground">· on unless you turn it off</span>}
                  </span>
                  <span className="block text-xs text-muted-foreground">{r.hint}</span>
                </span>
              </label>
            )
          })}
          <p className="text-xs text-muted-foreground">In-app notifications are always on.</p>
        </fieldset>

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
          {target.address ? (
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

        <Button type="submit" variant="primary" icon={Save} disabled={!changed || badEmail || save.isPending}>
          {save.isPending ? 'Saving…' : 'Save'}
        </Button>
      </form>
    </Section>
  )
}
