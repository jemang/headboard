import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link2, Mail, Pencil, UserPlus } from 'lucide-react'
import { api, isCancelledSudo, type Account, type SetupLink, type TailnetUser } from '../lib/api'
import { linkableUsers, memberEmailProblem, memberUsernameProblem, profileReady, suggestUsername } from '../lib/members'
import { USER_NAME_MAX } from '../lib/userName'
import { Button, ErrorNote, FormField, Input, Modal, Mono } from './ui'
import { Combobox } from './Combobox'

const USERNAME_HINT = "Their name in the tailnet and in the policy, like alice. 2 to 63 characters, starts with a letter; letters, digits, '-', '.' and '_'."

export interface NewMember {
  email: string
  displayName: string
  username: string
  headscaleUserId?: number
}

/**
 * Add a person who signs in with a password of their own choosing. The form
 * is remounted each time it opens (key), so it always starts empty.
 */
export function AddMemberDialog({
  open,
  users,
  accounts,
  busy,
  error,
  onAdd,
  onClose,
}: {
  open: boolean
  users: TailnetUser[]
  accounts: Account[]
  busy: boolean
  error: unknown
  onAdd: (m: NewMember) => void
  onClose: () => void
}) {
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [username, setUsername] = useState('')
  // Until the person edits the username it follows the address or the chosen user.
  const [usernameEdited, setUsernameEdited] = useState(false)
  const [existing, setExisting] = useState('')

  const candidates = linkableUsers(users, accounts)
  const emailProblem = memberEmailProblem(email)
  const usernameProblem = memberUsernameProblem(username)
  const ready = email !== '' && username !== '' && !emailProblem && !usernameProblem

  const onEmail = (v: string) => {
    setEmail(v)
    if (!usernameEdited && existing === '') setUsername(suggestUsername(v))
  }

  const onExisting = (v: string) => {
    setExisting(v)
    const user = candidates.find((u) => String(u.id) === v)
    if (user) {
      // Keeping the user's name keeps every policy line that names them.
      setUsername(user.name)
      setUsernameEdited(false)
      if (name === '' && user.displayName) setName(user.displayName)
    } else if (!usernameEdited) {
      setUsername(suggestUsername(email))
    }
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Add member"
      description="They get a one-time link to choose their own password."
      icon={UserPlus}
      onSubmit={() => {
        if (ready && !busy) onAdd({ email, displayName: name.trim(), username, headscaleUserId: existing === '' ? undefined : Number(existing) })
      }}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" icon={UserPlus} disabled={!ready || busy}>
            {busy ? 'Adding…' : 'Add member'}
          </Button>
        </>
      }
    >
      {error ? <ErrorNote error={error} /> : null}

      <FormField label="E-mail" hint="What they sign in with." error={emailProblem}>
        <Input type="email" value={email} onChange={onEmail} placeholder="alice@example.com" className="w-full" invalid={emailProblem !== null} autoFocus />
      </FormField>

      <FormField label="Name" hint="Optional.">
        <Input value={name} onChange={setName} placeholder="Alice Tan" className="w-full" />
      </FormField>

      {candidates.length > 0 && (
        <FormField label="Existing Headscale user" hint="Choose one when this person already has devices, so they keep them.">
          <Combobox
            aria-label="Existing Headscale user"
            value={existing}
            onChange={onExisting}
            className="w-full"
            options={[
              { value: '', label: 'None: created at their first sign-in' },
              ...candidates.map((u) => ({ value: String(u.id), label: `${u.name} (${u.devices} device${u.devices === 1 ? '' : 's'})` })),
            ]}
          />
        </FormField>
      )}

      <FormField label="Username" hint={USERNAME_HINT} error={usernameProblem}>
        <Input
          value={username}
          onChange={(v) => {
            setUsername(v)
            setUsernameEdited(true)
          }}
          placeholder="alice"
          className="w-full font-mono"
          invalid={usernameProblem !== null}
        />
      </FormField>
    </Modal>
  )
}

/**
 * The setup link, shown once. Closing it is the only way out, so it is not
 * lost to a stray click. It can be copied, and mailed to the account's own
 * address when the server can send mail. Remounted per link (key), so "sent"
 * never carries over to another link.
 */
export function SetupLinkDialog({ link, onClose }: { link: SetupLink | null; onClose: () => void }) {
  const mail = useMutation({
    // The token is the part after "#": the server keeps only its hash, so it
    // is handed back to be mailed.
    mutationFn: (l: SetupLink) => api.mailSetupLink(l.account.id, l.setupUrl.slice(l.setupUrl.indexOf('#') + 1)),
  })

  return (
    <Modal
      open={link !== null}
      onClose={onClose}
      title="Setup link"
      description={link ? `Send this to ${link.account.email}. It is shown only now.` : undefined}
      icon={Link2}
      dismissible={false}
      footer={
        <>
          {link?.canEmail && (
            <Button icon={Mail} disabled={mail.isPending || mail.isSuccess} onClick={() => mail.mutate(link)}>
              {mail.isPending ? 'Sending…' : mail.isSuccess ? 'Sent' : 'Send by e-mail'}
            </Button>
          )}
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      {link && (
        <>
          {mail.error && !isCancelledSudo(mail.error) ? <ErrorNote error={mail.error} /> : null}
          {mail.isSuccess && (
            <p role="status" className="rounded-lg border border-ok/40 bg-ok/10 px-3 py-2 text-sm">
              Sent to {link.account.email}.
            </p>
          )}
          <div className="flex items-start gap-2">
            <p className="min-w-0 flex-1 select-all break-all rounded-lg border border-border bg-surface-0 px-3 py-2 font-mono text-xs leading-5">{link.setupUrl}</p>
            <Mono compact value={link.setupUrl} label="the setup link" className="shrink-0" />
          </div>
          <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
            <li>It works once, until {new Date(link.expiresAt).toLocaleString()}.</li>
            <li>A new link makes this one stop working.</li>
          </ul>
        </>
      )}
    </Modal>
  )
}

/** Set the name Headscale gives an account's user. Remounted per account (key). */
export function UsernameDialog({
  account,
  busy,
  error,
  onSave,
  onClose,
}: {
  account: Account | null
  busy: boolean
  error: unknown
  onSave: (username: string) => void
  onClose: () => void
}) {
  const [username, setUsername] = useState(account?.username ?? '')
  const problem = memberUsernameProblem(username)
  const ready = username !== '' && !problem && username !== (account?.username ?? '')

  return (
    <Modal
      open={account !== null}
      onClose={onClose}
      title="Set username"
      description={
        account?.username
          ? 'Their Headscale user is renamed at their next sign-in. Policy lines that name the old username stop matching.'
          : 'Needed before this account can sign in to Headscale through Headboard.'
      }
      icon={Pencil}
      onSubmit={() => {
        if (ready && !busy) onSave(username)
      }}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" icon={Pencil} disabled={!ready || busy}>
            {busy ? 'Saving…' : 'Save username'}
          </Button>
        </>
      }
    >
      {error ? <ErrorNote error={error} /> : null}
      <FormField label="Username" hint={USERNAME_HINT} error={problem}>
        <Input value={username} onChange={setUsername} placeholder="alice" className="w-full font-mono" invalid={problem !== null} autoFocus />
      </FormField>
      {[...username].length > USER_NAME_MAX - 20 && (
        <p className="font-mono text-xs tabular-nums text-muted-foreground">
          {[...username].length}/{USER_NAME_MAX}
        </p>
      )}
    </Modal>
  )
}

/**
 * Change the e-mail and name of an account that signs in with a password.
 * Remounted for each account (key), so it opens with that account's values.
 */
export function ProfileDialog({
  account,
  busy,
  error,
  onSave,
  onClose,
}: {
  /** The account being edited; null while the dialog is closed. */
  account: Account | null
  busy: boolean
  error: unknown
  onSave: (profile: { email: string; displayName: string }) => void
  onClose: () => void
}) {
  const [email, setEmail] = useState(account?.email ?? '')
  // A member added without a name carries the e-mail as its name; show that as an empty field.
  const [name, setName] = useState(account && account.displayName !== account.email ? account.displayName : '')
  const problem = memberEmailProblem(email.trim())
  const ready = account !== null && profileReady(account, email, name)

  return (
    <Modal
      open={account !== null}
      onClose={onClose}
      title="Edit name and e-mail"
      icon={Pencil}
      onSubmit={() => {
        if (ready && !busy) onSave({ email: email.trim(), displayName: name.trim() })
      }}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" icon={Pencil} disabled={!ready || busy}>
            {busy ? 'Saving…' : 'Save changes'}
          </Button>
        </>
      }
    >
      {error ? <ErrorNote error={error} /> : null}
      <FormField label="E-mail" hint="What they sign in with." error={problem}>
        <Input type="email" value={email} onChange={setEmail} placeholder="alice@example.com" className="w-full" invalid={problem !== null} autoFocus />
      </FormField>
      <FormField label="Name" hint="Optional.">
        <Input value={name} onChange={setName} placeholder="Alice Tan" className="w-full" />
      </FormField>
    </Modal>
  )
}
