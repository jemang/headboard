import { useState } from 'react'
import { registrationDoneMessage, registrationIdHint } from '../lib/formHints'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, ensureSudo, sudoActive, type Account, type Device, type Me, type Role, type TailnetUser } from '../lib/api'
import { Badge, Button, Confirm, Drawer, EnvText, Empty, ErrorNote, Input, Mono, Section, Status } from '../components/ui'
import { Tip } from '../components/Tip'
import { Cell, Row, SpanRow, Table } from '../components/Table'
import { Loading, SkeletonRows } from '../components/Skeleton'
import { useToast } from '../components/toastContext'
import { Check, Fingerprint, GitMerge, KeyRound, Pencil, ShieldCheck, Trash2, UserPlus, UserRound, Users, X } from 'lucide-react'
import { canRemovePasskeys } from '../lib/passkey'
import { countOf } from '../lib/plural'
import { SshKeysSection } from '../components/SshKeysSection'
import { duplicateAccountEmails } from '../lib/duplicateAccountEmails'
import { apiKeyLifetime as keyLifetime, expiryFromDays, lifetimeTone } from '../lib/apiKeyControls'
import { reminderStatusLine } from '../lib/notifyPrefs'
import { cn } from '../lib/cn'
import { expiresIn } from '../lib/dashboard'
import { linkSuggestion } from '../lib/linkSuggestion'
import { preAuthHardening, preAuthKeyState, preAuthSummary } from '../lib/preAuthHardening'
import { linkNeedsAttention, userLink } from '../lib/userLink'
import { serverRegistrationCommand, type ServerRegistrationKind } from '../lib/serverRegistrationCommand'
import { Link } from '../lib/router'
import { useRouter } from '../lib/routerContext'
import { useHashScroll } from '../lib/useHashScroll'
import { MD, useMediaQuery } from '../lib/useMediaQuery'
import { CardList, ListRow } from '../components/ListRow'
import { devicesForOwner, ownerBoardHref } from '../lib/ownerDevices'
import { duplicateAdvice, duplicateUserNames, mergePairs, userOptionLabel, type MergePair } from '../lib/duplicateUserNames'
import { MergeUserDialog } from '../components/MergeUserDialog'
import { TagSelector } from '../components/TagSelector'
import { USER_NAME_MAX, USER_NAME_RULE, userNameProblem } from '../lib/userName'
import { preAuthRevokeMessage, testEmailMessage } from '../lib/keyMessages'
import { policyQuery } from '../lib/policyQuery'

const roles: Role[] = ['owner', 'admin', 'network-admin', 'auditor', 'member']

/** What a role can do, for the confirmation before changing someone's role. */
const ROLE_POWER: Record<Role, string> = {
  owner: 'Owners can do everything, including making or removing other owners and changing Settings.',
  admin: 'Admins manage devices, policy, people, keys and SSH access.',
  'network-admin': 'Network admins manage devices, routes and policy, but not people, keys or SSH access.',
  auditor: 'Auditors can read everything and change nothing.',
  member: 'Members see only their own devices and what those devices can reach.',
}

/** Headscale users and Headboard accounts, side by side — because linking them
 *  is the one thing that has to happen for a member to see anything. */
export function People({ me }: { me: Me }) {
  const qc = useQueryClient()
  const toast = useToast()
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers })
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: api.accounts })
  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices })
  const { search, navigate } = useRouter()
  const wide = useMediaQuery(MD)

  const [newUser, setNewUser] = useState('')
  const [selectedUserID, setSelectedUserID] = useState<number | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<TailnetUser | null>(null)
  const [mergeTarget, setMergeTarget] = useState<MergePair | null>(null)

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['tailnet-users'] })
    void qc.invalidateQueries({ queryKey: ['accounts'] })
  }

  const create = useMutation({
    mutationFn: (name: string) => api.createTailnetUser({ name }),
    onSuccess: (u) => {
      setNewUser('')
      invalidate()
      toast.ok(`Created ${u.name}`)
    },
    onError: toast.error,
  })

  const remove = useMutation({
    mutationFn: (id: number) => api.deleteTailnetUser(id),
    onSuccess: () => {
      invalidate()
      toast.ok(`Deleted ${deleteTarget?.name ?? 'user'}`)
      setDeleteTarget(null)
      setSelectedUserID(null)
    },
    onError: toast.error,
  })

  const merge = useMutation({
    mutationFn: async ({ pair, acceptNoRefresh }: { pair: MergePair; acceptNoRefresh: boolean }) => {
      // Ask for the PIN first, like the dialog said, rather than sending a
      // request the server refuses with sudo_required.
      if (!(await ensureSudo(me.sudoUntil))) throw new ApiError(403, 'sudo PIN not entered', 'sudo_required')
      return api.mergeTailnetUser(pair.remove.id, pair.keep.id, acceptNoRefresh)
    },
    onSuccess: (r) => {
      invalidate()
      void qc.invalidateQueries({ queryKey: ['devices'] })
      toast.ok(`Merged into ${r.plan.keep.name}; the hand-made user is gone`)
      if (r.warning) toast.error(r.warning)
      setMergeTarget(null)
      setSelectedUserID(null)
    },
    onError: (err) => {
      // A refusal changed nothing; a stop partway is in the message. Either
      // way the list may be out of date now.
      invalidate()
      setMergeTarget(null)
      toast.error(err)
    },
  })

  const renameUser = useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) => api.renameTailnetUser(id, name),
    onSuccess: (u) => {
      invalidate()
      toast.ok(`Renamed to ${u.name}`)
    },
    onError: toast.error,
  })

  const link = useMutation({
    mutationFn: ({ id, hsID }: { id: number; hsID: number | null }) => api.linkAccount(id, hsID),
    onSuccess: (a) => {
      invalidate()
      toast.ok(a.headscaleUserId ? 'Account linked' : 'Account unlinked')
    },
    onError: toast.error,
  })

  const role = useMutation({
    mutationFn: ({ id, r }: { id: number; r: Role }) => api.setAccountRole(id, r),
    onSuccess: (a) => {
      invalidate()
      setRoleChange(null)
      toast.ok(`${a.email} is now ${a.role}`)
    },
    onError: toast.error,
  })
  // A role change is a change of power, so it is confirmed first; the select
  // only proposes it.
  const [roleChange, setRoleChange] = useState<{ account: Account; r: Role } | null>(null)
  const proposeRole = (id: number, r: Role) => {
    const account = allAccounts.find((a) => a.id === id)
    if (account && account.role !== r) setRoleChange({ account, r })
  }
  const admission = useMutation({
    mutationFn: ({ id, state }: { id: number; state: 'active' | 'rejected' }) => api.setAccountAdmission(id, state),
    onSuccess: (account) => { invalidate(); toast.ok(`${account.email} is ${account.admission}`) },
    onError: toast.error,
  })

  // A lost device, or a person their identity provider disabled: a passkey
  // would still let them in, so an admin can take every one away.
  const authStatus = useQuery({ queryKey: ['auth-status'], queryFn: api.authStatus })
  const passkeysEnabled = authStatus.data?.passkeysEnabled ?? false
  const [unpasskey, setUnpasskey] = useState<Account | null>(null)
  const removePasskeys = useMutation({
    mutationFn: (id: number) => api.removeAccountPasskeys(id),
    onSuccess: (r) => {
      toast.ok(`Removed ${countOf(r.removed, 'passkey')} from ${unpasskey?.email ?? 'the account'}; they were signed out everywhere`)
      setUnpasskey(null)
    },
    onError: (err) => {
      setUnpasskey(null)
      toast.error(err)
    },
  })

  if (users.error && !users.data) return <ErrorNote error={users.error} />

  const duplicateNames = duplicateUserNames(users.data?.users ?? [])
  const pairs = mergePairs(users.data?.users ?? [])
  const canMerge = me.capabilities.includes('manage:users') && me.capabilities.includes('manage:devices')
  const duplicateEmails = duplicateAccountEmails(accounts.data?.accounts ?? [])

  const allAccounts = accounts.data?.accounts ?? []
  const pending = allAccounts.filter((a) => a.admission === 'pending' && a.id !== me.user.id)
  const settled = allAccounts.filter((a) => !pending.includes(a))
  const accountParam = search.get('account')
  const openAccount = (id: number) => navigate(`/people?account=${id}`)
  const decide = (id: number, state: 'active' | 'rejected') => admission.mutate({ id, state })

  return (
    <div className="space-y-6">
      <header>
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          People
          <Tip
            label="About accounts and users"
            content="An account signs in to Headboard and has a role. A Headscale user owns devices. Link each account to its user so policy and SSH access apply to the right person. Sign-ins through the identity provider link themselves; users made with the headscale CLI are linked by hand."
          />
        </h1>
        <p className="text-sm text-muted-foreground">Accounts sign in to Headboard; Headscale users own devices.</p>
      </header>

      {accounts.error && <ErrorNote error={accounts.error} />}

      {pending.length > 0 && (
        <Section title="Waiting for approval">
          <ul className="overflow-hidden rounded-xl border border-attention/35 bg-surface-1">
            {pending.map((a) => (
              <li key={a.id} className="flex flex-col gap-3 border-t border-border px-4 py-3 first:border-t-0 sm:flex-row sm:items-center sm:px-5">
                <button type="button" onClick={() => openAccount(a.id)} className="min-w-0 flex-1 text-left">
                  <span className="block truncate font-medium">{a.displayName || a.email}</span>
                  <span className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
                    <span className="min-w-0 break-all">{a.email}</span>
                    {duplicateEmails.has(a.email.toLowerCase()) && <Badge tone="danger">duplicate email</Badge>}
                  </span>
                </button>
                <div className="flex gap-2">
                  <Button variant="primary" icon={Check} disabled={admission.isPending} onClick={() => decide(a.id, 'active')} className="flex-1 sm:flex-none">
                    Approve
                  </Button>
                  <Button variant="danger" icon={X} disabled={admission.isPending} onClick={() => decide(a.id, 'rejected')} className="flex-1 sm:flex-none">
                    Reject
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </Section>
      )}

      <Section
        title="Headboard accounts"
        actions={<span className="text-xs text-muted-foreground">who can sign in</span>}
      >
        {!wide ? (
          accounts.isPending ? (
            <Loading label="Loading accounts"><SkeletonRows rows={2} cols={1} /></Loading>
          ) : (
            <CardList label="Headboard accounts">
              {settled.map((a) => (
                <ListRow
                  key={a.id}
                  title={a.displayName || a.email}
                  meta={`${a.email} · ${a.role}`}
                  trailing={<span className="flex items-center gap-2">{duplicateEmails.has(a.email.toLowerCase()) && <DuplicateEmail />}<AdmissionStatus admission={a.admission} /></span>}
                  onOpen={() => openAccount(a.id)}
                  openLabel={`Open ${a.email}`}
                />
              ))}
            </CardList>
          )
        ) : (
        <Table columns={['Identity', 'Admission', 'Role', 'Linked Headscale user']}>
          {accounts.isPending ? (
            <SpanRow columns={4}>
              <Loading label="Loading accounts">
                <SkeletonRows rows={2} cols={3} />
              </Loading>
            </SpanRow>
          ) : settled.length ? (
            settled.map((a) => (
                  <Row key={a.id}>
                    <Cell>
                      <button type="button" onClick={() => openAccount(a.id)} className="inline-flex min-h-6 items-center text-left font-medium underline-offset-4 hover:underline">
                        {a.displayName || a.email}
                      </button>
                      <div className="flex items-center gap-2 text-xs text-muted-foreground">
                        {a.email}
                        {duplicateEmails.has(a.email.toLowerCase()) && <DuplicateEmail />}
                      </div>
                    </Cell>
                    <Cell>
                      <AdmissionStatus admission={a.admission} />
                    </Cell>
                    <Cell>
                      <RoleSelect account={a} me={me} onChange={(r) => proposeRole(a.id, r)} />
                    </Cell>
                    <Cell>
                      <LinkSelect account={a} users={users.data?.users ?? []} onChange={(hsID) => link.mutate({ id: a.id, hsID })} />
                      <LinkHint account={a} users={users.data?.users ?? []} busy={link.isPending} onLink={(hsID) => link.mutate({ id: a.id, hsID })} />
                    </Cell>
                  </Row>
            ))
          ) : (
            <SpanRow columns={4}>
              <Empty
                icon={Users}
                title="No accounts yet"
                hint="The first person to sign in becomes the owner."
              />
            </SpanRow>
          )}
        </Table>
        )}
      </Section>

      <Section title="Headscale users" actions={<span className="text-xs text-muted-foreground">who own devices</span>}>
        {duplicateNames.size > 0 && (
          <DuplicateNamesNotice
            users={users.data?.users ?? []}
            names={duplicateNames}
            pairs={pairs}
            canMerge={canMerge}
            onMerge={setMergeTarget}
          />
        )}
        {!wide ? (
          users.isPending ? (
            <Loading label="Loading users"><SkeletonRows rows={3} cols={1} /></Loading>
          ) : (
            <CardList label="Headscale users">
              {users.data?.users.map((u) => (
                <ListRow
                  key={u.id}
                  title={<>{u.name}{duplicateNames.has(u.name.toLowerCase()) && <> <Badge tone="danger">duplicate name</Badge></>}</>}
                  meta={`${u.email ? `${u.email} · ` : ''}${u.devices} device${u.devices === 1 ? '' : 's'}`}
                  trailing={<UserLinkStatus user={u} accounts={allAccounts} short />}
                  onOpen={() => setSelectedUserID(u.id)}
                  openLabel={`Open ${u.name}`}
                />
              ))}
            </CardList>
          )
        ) : (
        <Table columns={['User', { label: 'Devices', align: 'right' }, 'Headboard account']}>
          {users.isPending ? (
            <SpanRow columns={3}>
              <Loading label="Loading users">
                <SkeletonRows rows={3} cols={3} />
              </Loading>
            </SpanRow>
          ) : (
            users.data?.users.map((u) => (
              <Row key={u.id} onClick={() => setSelectedUserID(u.id)} label={`Open ${u.name}`}>
                <Cell>
                  <div className="flex items-center gap-2">
                    <button type="button" data-row-open aria-label={`Open ${u.name}`} className="text-left font-medium">{u.name}</button>
                    {duplicateNames.has(u.name.toLowerCase()) && (
                      <Badge tone="danger">duplicate name</Badge>
                    )}
                    {u.providerId && duplicateNames.has(u.name.toLowerCase()) && <Badge>OIDC</Badge>}
                  </div>
                  {u.email && <div className="text-xs text-muted-foreground">{u.email}</div>}
                  {duplicateNames.has(u.name.toLowerCase()) && (
                    <div className="mt-1 max-w-prose text-xs text-danger">{duplicateAdvice(u, users.data?.users ?? [])}</div>
                  )}
                </Cell>
                <Cell align="right" muted={u.devices === 0}>
                  {u.devices > 0 ? (
                    // The row opens the user; the count opens their devices instead.
                    <span onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
                      <Link
                        to={ownerBoardHref(u)}
                        aria-label={`Show ${u.name}'s ${u.devices} device${u.devices === 1 ? '' : 's'} on the Devices board`}
                        className="inline-flex min-w-6 justify-end font-medium text-accent-700 underline underline-offset-2 dark:text-accent-400"
                      >
                        {u.devices}
                      </Link>
                    </span>
                  ) : (
                    u.devices
                  )}
                </Cell>
                <Cell>
                  <UserLinkStatus user={u} accounts={allAccounts} />
                </Cell>
              </Row>
            ))
          )}
        </Table>
        )}

        <NewUserForm value={newUser} onChange={setNewUser} busy={create.isPending} onCreate={() => create.mutate(newUser)} />
      </Section>

      <Confirm
        open={roleChange !== null}
        title={roleChange ? `Make ${roleChange.account.email} ${roleChange.r === 'admin' || roleChange.r === 'auditor' || roleChange.r === 'owner' ? `an ${roleChange.r}` : `a ${roleChange.r}`}?` : ''}
        body={roleChange ? `${ROLE_POWER[roleChange.r]} Their role changes from ${roleChange.account.role} on their next request.` : ''}
        confirmLabel="Change role"
        busy={role.isPending}
        onConfirm={() => roleChange && role.mutate({ id: roleChange.account.id, r: roleChange.r })}
        onCancel={() => setRoleChange(null)}
      />

      <AccountDrawer
        id={accountParam === null ? null : Number(accountParam)}
        accounts={allAccounts}
        loaded={accounts.isSuccess}
        users={users.data?.users ?? []}
        me={me}
        busy={admission.isPending}
        onRole={proposeRole}
        onLink={(id, hsID) => link.mutate({ id, hsID })}
        onDecide={decide}
        onRemovePasskeys={(a) => (canRemovePasskeys(a, me, passkeysEnabled) ? () => setUnpasskey(a) : undefined)}
        onClose={() => navigate('/people', { replace: true })}
      />

      <Confirm
        open={unpasskey !== null}
        title={`Remove every passkey of ${unpasskey?.email ?? 'this account'}?`}
        body="They are signed out everywhere and can sign in again with their password or identity provider. Use this for a lost device, or when their identity provider has disabled them."
        confirmLabel="Remove passkeys"
        onConfirm={() => unpasskey && removePasskeys.mutate(unpasskey.id)}
        onCancel={() => setUnpasskey(null)}
        busy={removePasskeys.isPending}
      />

      <UserDrawer
        user={users.data?.users.find((u) => u.id === selectedUserID)}
        duplicateName={selectedUserID !== null && duplicateNames.has(
          (users.data?.users.find((u) => u.id === selectedUserID)?.name ?? '').toLowerCase(),
        )}
        duplicateAdvice={duplicateAdvice(users.data?.users.find((u) => u.id === selectedUserID) ?? { id: -1, name: '', devices: 0 }, users.data?.users ?? [])}
        mergePair={canMerge ? pairs.find((p) => p.remove.id === selectedUserID || p.keep.id === selectedUserID) : undefined}
        onMerge={setMergeTarget}
        linkedAccount={accounts.data?.accounts.find((a) => a.headscaleUserId === selectedUserID)}
        accounts={accounts.data?.accounts ?? []}
        devices={devicesForOwner(devices.data?.devices ?? [], selectedUserID ?? -1)}
        devicesPending={devices.isPending}
        devicesError={devices.error}
        rename={renameUser}
        link={link}
        onDelete={(u) => setDeleteTarget(u)}
        onClose={() => setSelectedUserID(null)}
        canManageSsh={me.capabilities.includes('manage:ssh')}
      />

      <MergeUserDialog
        pair={mergeTarget}
        users={users.data?.users ?? []}
        busy={merge.isPending}
        needsPin={!sudoActive(me.sudoUntil)}
        onConfirm={(pair, acceptNoRefresh) => merge.mutate({ pair, acceptNoRefresh })}
        onCancel={() => setMergeTarget(null)}
      />

      <Confirm
        open={deleteTarget !== null}
        title={`Delete ${deleteTarget?.name ?? 'this user'}?`}
        body={
          <>
            <span className="font-mono">{deleteTarget?.name}</span> will be removed from Headscale.
            This only works while they own no devices.
          </>
        }
        confirmLabel="Delete user"
        onConfirm={() => deleteTarget && remove.mutate(deleteTarget.id)}
        onCancel={() => setDeleteTarget(null)}
      />
    </div>
  )
}

/** Admission as the dot-and-label status: active green, pending amber, rejected red. */
function AdmissionStatus({ admission }: { admission: Account['admission'] }) {
  return <Status ok={admission === 'active'} warn={admission === 'pending'} bad={admission === 'rejected'} label={admission} />
}

/** Two accounts with one e-mail are one person signing in two ways; the tip says what to do. */
function DuplicateEmail() {
  return (
    <Tip
      label="Duplicate e-mail"
      className="text-danger hover:text-danger"
      content="Another account has this e-mail: the same person signed in through a different identity provider address. Open the stray account and reject it, or change its role to member."
    >
      <Badge tone="danger">duplicate email</Badge>
    </Tip>
  )
}

/** A one-click link to the Headscale user this unlinked account most likely is. */
function LinkHint({ account, users, busy, onLink }: { account: Account; users: TailnetUser[]; busy: boolean; onLink: (hsID: number) => void }) {
  // A rejected account signs in to nothing, so linking it would only mislead.
  const match = account.admission === 'rejected' ? null : linkSuggestion(account, users)
  if (!match) return null

  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => onLink(match.id)}
      className="mt-1 flex min-h-11 items-center text-xs font-medium text-accent-700 underline-offset-4 hover:underline disabled:opacity-50 md:min-h-0 dark:text-accent-400"
    >
      Link to {match.name}?
    </button>
  )
}

function RoleSelect({ account, me, onChange }: { account: Account; me: Me; onChange: (r: Role) => void }) {
  return (
    <select
      aria-label={`Role for ${account.email}`}
      value={account.role}
      disabled={account.id === me.user.id}
      onChange={(e) => onChange(e.target.value as Role)}
      className="h-11 w-full rounded-lg border border-border bg-surface-1 px-2 text-sm disabled:opacity-50 md:h-9 md:w-auto"
    >
      {roles.map((r) => (
        <option key={r} value={r}>
          {r}
        </option>
      ))}
    </select>
  )
}

function LinkSelect({ account, users, onChange }: { account: Account; users: TailnetUser[]; onChange: (hsID: number | null) => void }) {
  return (
    <select
      aria-label={`Headscale user for ${account.email}`}
      value={account.headscaleUserId ?? ''}
      onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))}
      className="h-11 w-full rounded-lg border border-border bg-surface-1 px-2 text-sm md:h-9 md:w-auto"
    >
      <option value="">— not linked —</option>
      {users.map((u) => (
        <option key={u.id} value={u.id}>
          {userOptionLabel(u, users)}
        </option>
      ))}
    </select>
  )
}

/** One account: admission, role and the Headscale user it is linked to. */
function AccountDrawer({
  id,
  accounts,
  loaded,
  users,
  me,
  busy,
  onRole,
  onLink,
  onDecide,
  onRemovePasskeys,
  onClose,
}: {
  id: number | null
  accounts: Account[]
  loaded: boolean
  users: TailnetUser[]
  me: Me
  busy: boolean
  onRole: (id: number, r: Role) => void
  onLink: (id: number, hsID: number | null) => void
  onDecide: (id: number, state: 'active' | 'rejected') => void
  /** The remove action for an account, undefined where it is not offered. */
  onRemovePasskeys: (a: Account) => (() => void) | undefined
  onClose: () => void
}) {
  const a = id === null ? undefined : accounts.find((x) => x.id === id)
  const gone = id !== null && loaded && !a
  const removePasskeys = a ? onRemovePasskeys(a) : undefined

  return (
    <Drawer
      open={id !== null && (a !== undefined || gone)}
      onClose={onClose}
      title={a ? a.displayName || a.email : 'Account'}
      icon={UserRound}
      subtitle={a && <span className="text-xs">{a.email}</span>}
      actions={a && a.id !== me.user.id && (
        // Admission can always be changed: a rejected account can be let back
        // in, and an active one shut out.
        <>
          {a.admission !== 'active' && (
            <Button variant="primary" icon={Check} disabled={busy} onClick={() => onDecide(a.id, 'active')}>{a.admission === 'rejected' ? 'Let back in' : 'Approve'}</Button>
          )}
          {a.admission !== 'rejected' && (
            <Button variant="danger" icon={X} disabled={busy} onClick={() => onDecide(a.id, 'rejected')} className="ml-auto">Reject</Button>
          )}
        </>
      )}
    >
      {gone && <p className="text-sm text-muted-foreground">That account no longer exists.</p>}
      {a && (
        <dl className="grid gap-4 text-sm">
          <Field label="Admission">
            <AdmissionStatus admission={a.admission} />
          </Field>
          <Field label="Signed up">{new Date(a.createdAt).toLocaleString()}</Field>
          <Field label="Role">
            <RoleSelect account={a} me={me} onChange={(r) => onRole(a.id, r)} />
            {a.id === me.user.id && <p className="mt-1 text-xs text-muted-foreground">You cannot change your own role.</p>}
          </Field>
          <Field label="Linked Headscale user">
            <LinkSelect account={a} users={users} onChange={(hsID) => onLink(a.id, hsID)} />
            <LinkHint account={a} users={users} busy={busy} onLink={(hsID) => onLink(a.id, hsID)} />
          </Field>
          {removePasskeys && (
            <Field label="Passkeys">
              <Button variant="danger" icon={Fingerprint} onClick={removePasskeys}>Remove passkeys</Button>
              <p className="mt-1 text-xs text-muted-foreground">Signs them out everywhere. Their password or identity provider still works.</p>
            </Field>
          )}
        </dl>
      )}
    </Drawer>
  )
}

/** Above the users table while names collide: what is wrong and what to do,
 *  with the merge for each pair the server can merge. */
function DuplicateNamesNotice({
  users,
  names,
  pairs,
  canMerge,
  onMerge,
}: {
  users: TailnetUser[]
  names: Set<string>
  pairs: MergePair[]
  canMerge: boolean
  onMerge: (pair: MergePair) => void
}) {
  const unpaired = [...names].filter((n) => !pairs.some((p) => p.keep.name.toLowerCase() === n)).sort()

  return (
    <div role="region" aria-label="Duplicate user names" className="mb-4 space-y-3 rounded-xl border border-danger/40 bg-danger/5 p-4 text-sm">
      <p>
        <span className="font-medium">Policy rules naming these users fail.</span>{' '}
        <span className="text-muted-foreground">
          Two Headscale users share a name, so <span className="font-mono">name@</span> is ambiguous and Headscale
          will not compile the policy until one name is left.
        </span>
      </p>
      <ul className="space-y-2">
        {pairs.map((p) => (
          <li key={p.keep.id} className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <span>
              <span className="font-mono">{p.keep.name}</span>: one came from the identity provider, the other was made by
              hand. Merge the hand-made one into it.
            </span>
            {canMerge ? (
              <Button icon={GitMerge} onClick={() => onMerge(p)} ariaLabel={`Merge the hand-made ${p.remove.name} into ${p.keep.name} (OIDC)`}>
                Merge into {p.keep.name} (OIDC)
              </Button>
            ) : (
              <span className="text-xs text-muted-foreground">An admin can merge them.</span>
            )}
          </li>
        ))}
        {unpaired.map((n) => {
          const count = users.filter((u) => u.name.toLowerCase() === n).length
          return (
            <li key={n}>
              <span className="font-mono">{n}</span>: {count} users share this name and none or several came from the
              identity provider, so they cannot be merged. Rename one, or delete the one nobody uses.
            </li>
          )
        })}
      </ul>
    </div>
  )
}

function UserDrawer({
  user,
  duplicateName,
  duplicateAdvice: advice,
  mergePair,
  onMerge,
  linkedAccount,
  accounts,
  devices,
  devicesPending,
  devicesError,
  rename,
  link,
  onDelete,
  onClose,
  canManageSsh,
}: {
  user: TailnetUser | undefined
  duplicateName: boolean
  duplicateAdvice: string
  mergePair: MergePair | undefined
  onMerge: (pair: MergePair) => void
  linkedAccount: Account | undefined
  accounts: Account[]
  devices: Device[]
  devicesPending: boolean
  devicesError: unknown
  rename: { mutate: (vars: { id: number; name: string }) => void }
  link: { mutate: (vars: { id: number; hsID: number | null }) => void }
  onDelete: (user: TailnetUser) => void
  onClose: () => void
  canManageSsh: boolean
}) {
  const [renaming, setRenaming] = useState<string | null>(null)

  return (
    <Drawer
      open={user !== undefined}
      onClose={onClose}
      title={user?.name ?? 'User'}
      icon={UserRound}
      subtitle={user?.email && <span className="break-all text-xs">{user.email}</span>}
      actions={user && renaming === null && (
        <div className="flex w-full flex-wrap items-center gap-2">
          <Button icon={Pencil} onClick={() => setRenaming(user.name)}>Rename</Button>
          {/* A disabled control says why, in words beside it, not only in a tooltip. */}
          {user.devices > 0 && <span className="ml-auto text-xs text-muted-foreground">Owns {user.devices} device{user.devices === 1 ? '' : 's'}; remove or reassign them to delete.</span>}
          <Button icon={Trash2} variant="danger" disabled={user.devices > 0} onClick={() => onDelete(user)} className={user.devices > 0 ? '' : 'ml-auto'}>
            Delete user
          </Button>
        </div>
      )}
    >
      {user && (
        <div className="space-y-6">
          {duplicateName && advice && (
            <div className="space-y-2 rounded-lg border border-danger/40 bg-danger/5 p-3 text-sm">
              <p>{advice}</p>
              {mergePair && (
                <Button icon={GitMerge} onClick={() => onMerge(mergePair)}>
                  Merge into {mergePair.keep.name} (OIDC)
                </Button>
              )}
            </div>
          )}
          <dl className="grid grid-cols-2 gap-3 text-sm">
            <Field label="Name">
              <span className="flex items-center gap-2">
                {user.name}
                {duplicateName && <Badge tone="danger">duplicate name</Badge>}
              </span>
            </Field>
            <Field label="Display name">{user.displayName || '—'}</Field>
            <Field label="Devices">{user.devices}</Field>
            <Field label="OIDC identity">
              {user.providerId ? (
                <Status ok label="yes — links to its account on first sign-in" />
              ) : linkedAccount ? (
                <span className="text-sm text-muted-foreground">none (created with the CLI); linked by hand below</span>
              ) : (
                <Status ok={false} warn label="none (created with the CLI) — link an account below" />
              )}
            </Field>
            <Field label="Linked Headboard account" wide>
              <select
                aria-label="Linked Headboard account"
                value={linkedAccount?.id ?? ''}
                onChange={(e) => {
                  if (!user) return

                  if (e.target.value === '') {
                    if (linkedAccount) link.mutate({ id: linkedAccount.id, hsID: null })
                  } else {
                    link.mutate({ id: Number(e.target.value), hsID: user.id })
                  }
                }}
                className="h-11 w-full rounded-lg border border-border bg-surface-1 px-2 text-sm md:h-9"
              >
                <option value="">— not linked —</option>
                {accounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.email} ({a.role})
                  </option>
                ))}
              </select>
            </Field>
          </dl>

          {renaming !== null && (
          <Section title="Rename">
            <form
              className="space-y-1"
              onSubmit={(e) => {
                e.preventDefault()
                if (renaming === '' || userNameProblem(renaming)) return
                rename.mutate({ id: user.id, name: renaming })
                setRenaming(null)
              }}
            >
              <div className="flex w-full flex-col gap-2 sm:flex-row">
                <Input
                  value={renaming}
                  onChange={setRenaming}
                  autoFocus
                  className="flex-1"
                  aria-label={`New name for ${user.name}`}
                  aria-describedby="rename-user-problem rename-user-rule"
                  invalid={userNameProblem(renaming) !== null}
                />
                <Button type="submit" variant="primary" icon={Check} disabled={renaming === '' || userNameProblem(renaming) !== null}>
                  Save
                </Button>
                <Button variant="ghost" icon={X} onClick={() => setRenaming(null)}>
                  Cancel
                </Button>
              </div>
              <NameRule id="rename-user-rule" name={renaming} />
              <NameProblem id="rename-user-problem" problem={userNameProblem(renaming)} />
            </form>
          </Section>
          )}

          {canManageSsh && <SshKeysSection userId={user.id} userName={user.name} />}

          <Section title="Devices">
            <OwnerDevices name={user.name} href={ownerBoardHref(user)} devices={devices} pending={devicesPending} error={devicesError} />
          </Section>
        </div>
      )}
    </Drawer>
  )
}

/** Create a Headscale user, with Headscale's name rule checked as you type. */
function NewUserForm({ value, onChange, busy, onCreate }: { value: string; onChange: (v: string) => void; busy: boolean; onCreate: () => void }) {
  const problem = userNameProblem(value)

  return (
    <form
      className="space-y-1"
      onSubmit={(e) => {
        e.preventDefault()
        if (value !== '' && !problem) onCreate()
      }}
    >
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <Input
          value={value}
          onChange={onChange}
          placeholder="new username"
          className="w-full sm:w-56"
          aria-label="New Headscale user name"
          aria-describedby="new-user-problem new-user-rule"
          invalid={problem !== null}
        />
        <Tip label="User name rule" content={USER_NAME_RULE} />
        <Button type="submit" icon={UserPlus} disabled={value === '' || problem !== null || busy}>
          Create user
        </Button>
      </div>
      <NameRule id="new-user-rule" name={value} />
      <NameProblem id="new-user-problem" problem={problem} />
    </form>
  )
}

/** The rule for screen readers (sighted users get the tip by the field), and a counter near the cap. */
function NameRule({ id, name }: { id: string; name: string }) {
  const length = [...name].length

  return (
    <p id={id} className="flex gap-2 text-xs text-muted-foreground">
      <span className="sr-only">{USER_NAME_RULE}</span>
      {/* A counter only once the cap is in sight. */}
      {length > USER_NAME_MAX - 20 && (
        <span className={cn('shrink-0 font-mono tabular-nums', length > USER_NAME_MAX && 'text-danger')}>
          {length}/{USER_NAME_MAX}
        </span>
      )}
    </p>
  )
}

/**
 * The one reason a name is refused, under the help line. Only the reason: the
 * rule is already the help line above it (Retest 2 item 32).
 */
function NameProblem({ id, problem }: { id: string; problem: string | null }) {
  if (!problem) return null

  return (
    <p id={id} role="alert" className="text-xs text-danger">
      {problem}
    </p>
  )
}

function Field({ label, children, wide }: { label: string; children: React.ReactNode; wide?: boolean }) {
  return (
    <div className={wide ? 'col-span-2 min-w-0' : 'min-w-0'}>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5">{children}</dd>
    </div>
  )
}

function OwnerDevices({
  name,
  href,
  devices,
  pending,
  error,
}: {
  name: string
  /** The Devices board searched for this owner. */
  href: string
  devices: Device[]
  pending: boolean
  error: unknown
}) {
  const { navigate } = useRouter()

  if (pending) {
    return (
      <Loading label={`Loading ${name}'s devices`}>
        <SkeletonRows rows={2} cols={3} />
      </Loading>
    )
  }
  if (error) return <ErrorNote error={error} />

  return (
    <div className="space-y-3 text-left">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          Devices owned by <span className="font-medium text-foreground">{name}</span>
        </p>
        <Link to={href} className="inline-flex min-h-11 items-center text-sm font-medium text-accent-700 underline underline-offset-2 md:min-h-0 dark:text-accent-400">
          Show on the Devices board
        </Link>
      </div>
      {devices.length === 0 ? (
        <Empty icon={Users} title="No devices found" hint="The inventory changed while this view was open." />
      ) : (
        <CardList label={`Devices owned by ${name}`}>
          {devices.map((device) => (
            <ListRow
              key={device.id}
              title={<span title={device.name}>{device.name}</span>}
              trailing={<Status ok={device.online} label={device.online ? 'online' : 'offline'} />}
              meta={<span className="font-mono">{device.ips.join(' · ')}{device.tags?.length ? ` · ${device.tags.join(', ')}` : ''}</span>}
              onOpen={() => navigate(`/devices?device=${device.id}`)}
              openLabel={`Open ${device.name}`}
            />
          ))}
        </CardList>
      )}
    </div>
  )
}

export function Keys({ me }: { me: Me }) {
  const qc = useQueryClient()
  const toast = useToast()
  const admin = me.capabilities.includes('manage:keys')
  const deviceManager = me.capabilities.includes('manage:devices')

  const [apiKey, setApiKey] = useState<{ key: string; warning: string } | null>(null)
  const [apiKeyLifetime, setApiKeyLifetime] = useState('90')
  const [customApiKeyDays, setCustomApiKeyDays] = useState('')
  const [confirmApiKey, setConfirmApiKey] = useState(false)
  const [confirmRevokeKeys, setConfirmRevokeKeys] = useState(false)

  const keys = useQuery({ queryKey: ['preauth-keys'], queryFn: api.preAuthKeys, enabled: admin })
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers, enabled: admin })
  const headscaleKeys = useQuery({ queryKey: ['api-keys'], queryFn: api.apiKeys, enabled: admin })
  const keyReminder = useQuery({ queryKey: ['key-reminder'], queryFn: api.keyReminder, enabled: admin })

  const apiKeyDays = apiKeyLifetime === 'custom' ? customApiKeyDays : apiKeyLifetime
  const apiKeyExpiry = expiryFromDays(apiKeyDays)

  const createApi = useMutation({
    mutationFn: () => api.createApiKey(apiKeyExpiry),
    onSuccess: (res) => {
      setApiKey(res)
      setConfirmApiKey(false)
      void qc.invalidateQueries({ queryKey: ['api-keys'] })
    },
    onError: toast.error,
  })

  const revokeApi = useMutation({
    mutationFn: (prefix: string) => api.expireApiKey(prefix),
    onSuccess: () => {
      toast.ok('API key revoked')
      void qc.invalidateQueries({ queryKey: ['api-keys'] })
    },
    onError: toast.error,
  })
  const testReminder = useMutation({
    mutationFn: api.testKeyReminder,
    onSuccess: (res) => toast.ok(testEmailMessage(res.recipients)),
    onError: toast.error,
  })
  const expireKey = useMutation({
    mutationFn: (id: string) => api.expirePreAuthKey(id),
    onSuccess: (_, id) => {
      void qc.invalidateQueries({ queryKey: ['preauth-keys'] })
      toast.ok(`Pre-auth key ${id} revoked`)
    },
    onError: toast.error,
  })
  const revokePreAuth = useMutation({
    mutationFn: api.revokeActivePreAuthKeys,
    onSuccess: (result) => {
      setConfirmRevokeKeys(false)
      void qc.invalidateQueries({ queryKey: ['preauth-keys'] })
      const msg = preAuthRevokeMessage(result)
      if (msg.ok) toast.ok(msg.text)
      else toast.error(msg.text)
    },
    onError: toast.error,
  })
  const hardening = preAuthHardening(keys.data?.keys ?? [])

  useHashScroll(`${keys.status}${headscaleKeys.status}${users.status}`)
  const wide = useMediaQuery(MD)

  return (
    <div className="space-y-6">
      <header>
        <h1 className="text-display font-semibold lg:text-page">Keys</h1>
        <p className="text-sm text-muted-foreground">
          {preAuthSummary(admin, keys.isSuccess, hardening.active.length)}
        </p>
      </header>

      {/* In-page links, named like the headings they jump to; styled as links so
          they are not mistaken for the filter chips on other pages. */}
      <nav aria-label="Sections" className="-mx-4 flex gap-x-5 overflow-x-auto px-4 [scrollbar-width:none] md:mx-0 md:px-0 [&::-webkit-scrollbar]:hidden">
        {[
          { to: '/keys#enrol', label: 'Enrol a device', show: true },
          { to: '/keys#server', label: 'Enrol a server', show: deviceManager },
          { to: '/keys#approve', label: 'Approve a registration', show: deviceManager },
          { to: '/keys#preauth', label: 'Pre-auth keys', show: admin },
          { to: '/keys#apikeys', label: 'Headscale API keys', show: admin },
        ].filter((c) => c.show).map((c) => (
          <Link key={c.to} to={c.to} className="inline-flex min-h-11 shrink-0 items-center whitespace-nowrap text-sm font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-6 dark:text-accent-400">
            {c.label}
          </Link>
        ))}
      </nav>

      {(keys.error || headscaleKeys.error) && (
        <ErrorNote error={keys.error ?? headscaleKeys.error} />
      )}

      <EnrolDevice />

      {deviceManager && <ApproveRegistration users={users.data?.users ?? []} capabilities={me.capabilities} />}

      {admin && !hardening.compliant && (
        <Section title="Automatic enrolment risk">
          <div className="space-y-3 rounded-lg border border-warn/40 bg-warn/10 p-3 text-sm">
            <p>{hardening.active.length} active pre-auth key{hardening.active.length === 1 ? '' : 's'} can still enrol a device without approval.</p>
            {confirmRevokeKeys ? (
              <div className="flex flex-wrap gap-2"><Button variant="primary" disabled={revokePreAuth.isPending} onClick={() => revokePreAuth.mutate()}>{revokePreAuth.isPending ? 'Revoking…' : 'Revoke all active keys'}</Button><Button variant="ghost" onClick={() => setConfirmRevokeKeys(false)}>Cancel</Button></div>
            ) : <Button onClick={() => setConfirmRevokeKeys(true)}>Revoke all…</Button>}
          </div>
        </Section>
      )}

      {admin && <Section id="preauth" title="Pre-auth keys">
        {/* On a phone an empty table frame only clips its own message. */}
        {!wide && keys.isSuccess && keys.data.keys.length === 0 ? (
          <Empty icon={KeyRound} title="No pre-auth keys" hint="Headboard does not create pre-auth keys: every device joins through Enrol a device and is approved above." />
        ) : !wide && keys.isSuccess ? (
          // A phone gets stacked rows: a five-column table would scroll sideways and clip Expires.
          <ul className="divide-y divide-border rounded-xl border border-border bg-surface-1">
            {keys.data.keys.map((k) => {
              const state = preAuthKeyState(k)

              return (
                <li key={k.id} className="flex items-center gap-3 px-4 py-3 text-sm">
                  <span className="min-w-0 flex-1">
                    <span className="flex flex-wrap items-center gap-1.5">
                      <span className="font-mono text-xs">{k.id}</span>
                      <span className="font-medium">{k.user}</span>
                      {state === 'active' && <Badge tone="danger">can enrol</Badge>}
                    </span>
                    <span className="block text-xs text-muted-foreground">
                      {k.expiry ? (state === 'expired' ? 'expired' : expiresIn(k.expiry, Date.now())) : 'no expiry'}
                      {k.reusable ? ' · reusable' : ''}{k.used ? ' · used' : ''}{(k.tags ?? []).length ? ` · ${(k.tags ?? []).join(', ')}` : ''}
                    </span>
                  </span>
                  {state === 'active' && (
                    <Button variant="danger" disabled={expireKey.isPending} onClick={() => expireKey.mutate(k.id)}>Revoke</Button>
                  )}
                </li>
              )
            })}
          </ul>
        ) : (
        <Table columns={['Key', 'User', 'Flags', 'Tags', 'Expires', '']}>
          {keys.isPending ? (
            <SpanRow columns={6}>
              <Loading label="Loading keys">
                <SkeletonRows rows={2} cols={6} />
              </Loading>
            </SpanRow>
          ) : keys.data?.keys.length ? (
            keys.data.keys.map((k) => {
              const state = preAuthKeyState(k)

              return (
              <Row key={k.id}>
                {/* The id notifications name ("pre-auth key 3"), so a row can be matched to one. */}
                <Cell><span className="font-mono text-xs">{k.id}</span></Cell>
                <Cell>{k.user}</Cell>
                <Cell>
                  <div className="flex flex-wrap gap-1">
                    {state === 'active' && <Badge tone="danger">can enrol</Badge>}
                    {state === 'expired' && <Badge>expired</Badge>}
                    {k.used && <Badge>used</Badge>}
                    {k.reusable && <Badge>reusable</Badge>}
                    {k.ephemeral && <Badge>ephemeral</Badge>}
                  </div>
                </Cell>
                <Cell>
                  <div className="flex gap-1">
                    {(k.tags ?? []).map((t) => (
                      <Badge key={t} tone="accent">
                        {t}
                      </Badge>
                    ))}
                  </div>
                </Cell>
                <Cell muted>
                  {k.expiry ? <span title={new Date(k.expiry).toLocaleString()}>{state === 'expired' ? 'expired' : expiresIn(k.expiry, Date.now())}</span> : '—'}
                </Cell>
                <Cell align="right">
                  {state === 'active' && (
                    <Button variant="danger" disabled={expireKey.isPending} onClick={() => expireKey.mutate(k.id)}>
                      Revoke
                    </Button>
                  )}
                </Cell>
              </Row>
              )
            })
          ) : (
            <SpanRow columns={6}>
              <Empty
                icon={KeyRound}
                title="No pre-auth keys"
                hint="Headboard does not create pre-auth keys: every device joins through Enrol a device and is approved above."
              />
            </SpanRow>
          )}
        </Table>
        )}
      </Section>}

      {admin && (
        <Section
          id="apikeys"
          title="Headscale API keys"
          tip={<Tip label="About API keys" content="For trusted server-to-server automation only. A key grants full administrator access to this tailnet, cannot enrol a device, and has no read-only scope on Headscale v0.29." />}
        >

          <div className="flex flex-wrap items-end gap-2">
            <label className="block">
              <span className="text-xs text-muted-foreground">key lifetime</span>
              <select
                value={apiKeyLifetime}
                onChange={(event) => {
                  setApiKeyLifetime(event.target.value)
                  setConfirmApiKey(false)
                }}
                className="mt-1 block h-11 rounded-lg border border-border bg-surface-1 px-2 text-sm md:h-9"
              >
                <option value="30">30 days</option>
                <option value="90">90 days</option>
                <option value="180">180 days</option>
                <option value="365">365 days</option>
                <option value="custom">Custom…</option>
              </select>
            </label>
            {apiKeyLifetime === 'custom' && (
              <label className="block">
                <span className="text-xs text-muted-foreground">days</span>
                <Input
                  value={customApiKeyDays}
                  onChange={(value) => {
                    setCustomApiKeyDays(value)
                    setConfirmApiKey(false)
                  }}
                  placeholder="e.g. 45"
                  className="mt-1 w-28"
                />
              </label>
            )}
            <Button
              icon={KeyRound}
              disabled={!apiKeyExpiry || createApi.isPending}
              onClick={() => setConfirmApiKey(true)}
            >
              Create API key…
            </Button>
          </div>

          {apiKeyLifetime === 'custom' && customApiKeyDays !== '' && !apiKeyExpiry && (
            <p className="text-xs text-danger">Enter a positive whole number of days.</p>
          )}

          {confirmApiKey && apiKeyExpiry && (
            <div className="flex flex-wrap items-center gap-2 rounded-lg border border-warn/40 bg-warn/10 p-3 text-sm">
              <p className="flex-1">
                This will create a full-access API key that expires in <strong>{apiKeyDays} day{Number(apiKeyDays) === 1 ? '' : 's'}</strong>.
                It is shown once and cannot be retrieved again.
              </p>
              <Button variant="primary" icon={KeyRound} disabled={createApi.isPending} onClick={() => createApi.mutate()}>
                {createApi.isPending ? 'Minting…' : 'Mint API key'}
              </Button>
              <Button variant="ghost" onClick={() => setConfirmApiKey(false)}>Cancel</Button>
            </div>
          )}

          {apiKey && (
            <div className="space-y-2 rounded-md border border-warn/40 bg-warn/10 p-3">
              <p className="text-sm">{apiKey.warning}</p>
              <div className="flex items-center gap-2">
                <code className="flex-1 overflow-x-auto whitespace-nowrap rounded bg-surface-2 px-2 py-1.5 font-mono text-xs">
                  {apiKey.key}
                </code>
                <Mono
                  compact
                  label="the API key"
                  value={apiKey.key}
                  className="shrink-0 border border-border px-2 py-1.5"
                />
              </div>
              <Button variant="ghost" onClick={() => setApiKey(null)}>
                I&apos;ve copied it
              </Button>
            </div>
          )}

          {keyReminder.data && (
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span className={cn('inline-flex flex-1 items-center gap-1', reminderStatusLine(keyReminder.data).tone === 'warn' && 'text-warn')} data-testid="reminder-status">
                {reminderStatusLine(keyReminder.data).text}
                <Tip label="About expiry reminders" content={<EnvText text={reminderStatusLine(keyReminder.data).hint} />} />
              </span>
              {keyReminder.data.enabled && (
                <Button
                  variant="ghost"
                  disabled={testReminder.isPending || keyReminder.data.recipients === 0}
                  onClick={() => testReminder.mutate()}
                >
                  {testReminder.isPending ? 'Sending…' : 'Send test e-mail'}
                </Button>
              )}
            </div>
          )}

          <ul className="space-y-1">
            {headscaleKeys.data?.keys.map((k) => {
              const life = keyLifetime(k.expiration, Date.now())
              const expired = life.state === 'expired'
              const lifeTone = lifetimeTone(life.state)

              return (
                <li
                  key={k.id}
                  className={cn(
                    'flex flex-wrap items-center justify-between gap-3 rounded-md border bg-surface-1 px-3 py-2',
                    k.protected && lifeTone === 'danger' ? 'border-danger/40' : k.protected && lifeTone === 'warn' ? 'border-warn/40' : 'border-border',
                  )}
                >
                  <div className="min-w-0">
                    <code className="font-mono text-xs">{k.prefix}…</code>
                  </div>
                  <div className="ml-auto flex items-center gap-2">
                    {k.protected && (
                      <span className="inline-flex items-center gap-1">
                        <Badge tone="accent">used by Headboard</Badge>
                        <Tip label="About Headboard's key" content="Headboard uses this key to reach Headscale. When it expires, Headboard stops syncing." />
                      </span>
                    )}
                    {lifeTone ? (
                      <Badge tone={lifeTone}>{life.label}</Badge>
                    ) : (
                      <span
                        className="text-xs text-muted-foreground"
                        title={k.expiration ? new Date(k.expiration).toLocaleString() : undefined}
                      >
                        {life.label}
                      </span>
                    )}
                    {!expired && !k.protected && (
                      <Button
                        variant="ghost"
                        disabled={revokeApi.isPending}
                        onClick={() => {
                          if (window.confirm(`Revoke API key ${k.prefix}? Any automation using it will stop immediately.`)) {
                            revokeApi.mutate(k.prefix)
                          }
                        }}
                      >
                        Revoke
                      </Button>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        </Section>
      )}
    </div>
  )
}

/**
 * Approve a device that started registering itself.
 *
 * A form rather than an inbox, because Headscale v0.29.3 offers approve, reject
 * and register by auth id and nothing that enumerates what is pending. The id
 * travels out of band: the Tailscale client prints it on the device, and the
 * person enrolling passes it on. Headscale main's /api/v2 is expected to expose
 * the queue, at which point this becomes a list.
 */
function EnrolDevice() {
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const command = registrationInfo.data?.headscalePublicUrl
    ? serverRegistrationCommand(registrationInfo.data.headscalePublicUrl, 'standard', '')
    : ''

  return (
    <Section
      id="enrol"
      title="Enrol a device"
      tip={<Tip label="How enrolment works" content="Running the command creates a pending request only. Send its hskey-authreq-… ID to an owner, admin or network admin, who approves it below." />}
    >
      <p className="text-sm text-muted-foreground">Run this on the device; it joins once approved.</p>
      {registrationInfo.error && <ErrorNote error={registrationInfo.error} />}
      {command ? (
        <div className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1.5">
          <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
          <Mono compact label="device enrolment command" value={command} className="shrink-0" />
        </div>
      ) : !registrationInfo.error && <p className="text-xs text-muted-foreground">Loading the Headscale address…</p>}
    </Section>
  )
}

function ApproveRegistration({ users, capabilities }: { users: TailnetUser[]; capabilities: string[] }) {
  const qc = useQueryClient()
  const [authId, setAuthId] = useState('')
  const [user, setUser] = useState('')
  const [done, setDone] = useState<string | null>(null)
  const toast = useToast()
  const [serverKind, setServerKind] = useState<ServerRegistrationKind>('tagged')
  const [serverValue, setServerValue] = useState('')
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const policy = useQuery(policyQuery(capabilities))

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['devices'] })
    setAuthId('')
  }

  const approve = useMutation({
    mutationFn: () => api.approveRegistration(authId.trim(), user || undefined),
    onSuccess: (res) => {
      const msg = registrationDoneMessage('approved', authId, res.device)
      setDone(msg)
      toast.ok(msg)
      invalidate()
    },
  })

  const reject = useMutation({
    mutationFn: () => api.rejectRegistration(authId.trim()),
    onSuccess: () => {
      const msg = registrationDoneMessage('rejected', authId)
      setDone(msg)
      toast.ok(msg)
      invalidate()
    },
  })

  // Approve and Reject share one error slot. Each button clears the other's
  // old error, so the slot shows what the last click returned.
  const idHint = registrationIdHint(authId)
  const ready = authId.trim().length > 13 && idHint === null
  const needsServerValue = serverKind === 'tagged' || serverKind === 'subnet'
  const commandValue = serverKind === 'tagged' ? selectedTags.join(',') : serverValue.trim()
  const command = registrationInfo.data?.headscalePublicUrl && (!needsServerValue || commandValue)
    ? serverRegistrationCommand(registrationInfo.data.headscalePublicUrl, serverKind, commandValue)
    : ''

  return (
    <>
    <Section
      id="server"
      title="Enrol a server"
      tip={<Tip label="About server commands" content="A command for a tagged server, subnet router or exit node. Running it creates a pending request that joins only after you approve its hskey-authreq-… ID below." />}
    >
      {(registrationInfo.error || policy.error) && <ErrorNote error={registrationInfo.error ?? policy.error} />}

      <div className="space-y-3 rounded-lg border border-border bg-surface-1 p-3">
        <div className="flex flex-wrap items-end gap-2">
          <label>
            <span className="text-xs text-muted-foreground">Server type</span>
            <select
              value={serverKind}
              onChange={(e) => {
                setServerKind(e.target.value as ServerRegistrationKind)
                setServerValue('')
                setSelectedTags([])
              }}
              className="mt-1 block h-11 rounded-lg border border-border bg-surface-1 px-2 text-sm md:h-9"
            >
              <option value="tagged">Tagged server</option>
              <option value="subnet">Subnet router</option>
              <option value="exit">Exit node</option>
            </select>
          </label>
          {serverKind === 'tagged' && (
            <label className="min-w-64 flex-1">
              <span className="text-xs text-muted-foreground">Tags declared in tag owners</span>
              {policy.isLoading
                ? <p className="mt-1 text-xs text-muted-foreground">Loading saved tag owners…</p>
                : <TagSelector tags={policy.data?.tokens.tags ?? []} value={selectedTags} onChange={setSelectedTags} />}
            </label>
          )}
          {serverKind === 'subnet' && (
            <label className="min-w-64 flex-1">
              <span className="text-xs text-muted-foreground">Subnet routes</span>
              <Input value={serverValue} onChange={setServerValue} placeholder="10.0.0.0/24,192.168.1.0/24" className="mt-1" />
            </label>
          )}
        </div>

        {command ? (
          <div className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1.5">
            <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
            <Mono compact label="server registration command" value={command} className="shrink-0" />
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">
            {needsServerValue
              ? serverKind === 'tagged' ? 'Select at least one saved tag to generate the command.' : 'Enter subnet routes to generate the command.'
              : 'Loading the Headscale address…'}
          </p>
        )}
      </div>
    </Section>

    <Section id="approve" title="Approve a registration">
      {(approve.error || reject.error) && <ErrorNote error={approve.error ?? reject.error} />}

      {done && (
        <p role="status" className="rounded-md border border-ok/40 bg-ok/10 px-3 py-2 text-sm">
          {done}
        </p>
      )}

      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-72 flex-1">
          <span className="text-xs text-muted-foreground">Registration id</span>
          <Input
            aria-label="Registration id"
            aria-describedby={idHint ? 'registration-id-hint' : undefined}
            invalid={idHint !== null}
            value={authId}
            onChange={(v) => {
              setAuthId(v)
              setDone(null)
            }}
            placeholder="hskey-authreq-…"
            className="w-full"
          />
          {idHint && <p id="registration-id-hint" className="mt-1 text-xs text-danger">{idHint}</p>}
        </div>

        <div>
          <span className="text-xs text-muted-foreground">Assign to</span>
          <select
            aria-label="Assign to user"
            value={user}
            onChange={(e) => setUser(e.target.value)}
            className="block h-11 rounded-lg border border-border bg-surface-1 px-2 text-sm md:h-9"
          >
            <option value="">— as requested —</option>
            {users.map((u) => (
              <option key={u.id} value={u.name}>
                {userOptionLabel(u, users)}
              </option>
            ))}
          </select>
        </div>

        <div className="flex w-full gap-2 sm:w-auto">
          <Button
            variant="primary"
            icon={ShieldCheck}
            disabled={!ready || approve.isPending}
            onClick={() => { reject.reset(); approve.mutate() }}
            className="flex-1 justify-center sm:flex-none"
          >
            {approve.isPending ? 'Approving…' : 'Approve'}
          </Button>

          <Button variant="ghost" disabled={!ready || reject.isPending} onClick={() => { approve.reset(); reject.mutate() }} className="flex-1 justify-center sm:flex-none">
            Reject
          </Button>
        </div>
      </div>
    </Section>
    </>
  )
}

/** Which Headboard account signs in as a Headscale user, from the link itself. */
function UserLinkStatus({ user, accounts, short = false }: { user: TailnetUser; accounts: Account[]; short?: boolean }) {
  const l = userLink(user, accounts)
  const label = !short ? l.label : l.account ? 'linked' : l.ok ? 'on sign-in' : 'not linked'
  const status = <Status ok={l.ok} warn={linkNeedsAttention(l, user.devices)} label={label} />
  if (!l.hint || short) return status

  return (
    <span className="inline-flex items-center gap-1">
      {status}
      <Tip label={`About ${user.name}'s link`} content={l.hint} />
    </span>
  )
}
