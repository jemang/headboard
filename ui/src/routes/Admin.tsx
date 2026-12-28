import { useEffect, useState } from 'react'
import { registrationDoneMessage, registrationIdHint } from '../lib/formHints'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, ensureSudo, sudoActive, type Account, type Device, type Me, type Role, type SetupLink, type TailnetUser } from '../lib/api'
import { Badge, Button, Confirm, DetailRow, Drawer, EnvText, Empty, ErrorNote, FormField, Input, Menu, Modal, Mono, Section, Select, Status, type MenuItem } from '../components/ui'
import { Tip } from '../components/Tip'
import { Cell, Row, SpanRow, Table } from '../components/Table'
import { Loading, SkeletonRows } from '../components/Skeleton'
import { useToast } from '../components/toastContext'
import { Ban, Check, Fingerprint, GitMerge, KeyRound, Mail, Pencil, Plus, Search, Server, ShieldCheck, Trash2, UserPlus, UserRound, Users, X } from 'lucide-react'
import { canRemovePasskeys } from '../lib/passkey'
import { countOf } from '../lib/plural'
import { SshKeysSection } from '../components/SshKeysSection'
import { duplicateAccountEmails } from '../lib/duplicateAccountEmails'
import { apiKeyLifetime as keyLifetime, expiryFromDays, lifetimeTone } from '../lib/apiKeyControls'
import { reminderStatusLine } from '../lib/notifyPrefs'
import { cn } from '../lib/cn'
import { expiresIn } from '../lib/dashboard'
import { linkSuggestion } from '../lib/linkSuggestion'
import { linkedUserName } from '../lib/members'
import { preAuthHardening, preAuthKeyState, preAuthSummary } from '../lib/preAuthHardening'
import { linkNeedsAttention, userLink } from '../lib/userLink'
import { serverRegistrationCommand, type ServerRegistrationKind } from '../lib/serverRegistrationCommand'
import { Link } from '../lib/router'
import { useRouter } from '../lib/routerContext'
import { useHashScroll } from '../lib/useHashScroll'
import { usePageAction } from '../lib/pageAction'
import { listPeople, PEOPLE_FILTERS, usersWithoutAccount, type PeopleFilter } from '../lib/peopleUsers'
import { ChipRadios } from '../components/ChipRadios'
import { MD, useMediaQuery } from '../lib/useMediaQuery'
import { CardList, ListRow } from '../components/ListRow'
import { devicesForOwner, ownerBoardHref } from '../lib/ownerDevices'
import { duplicateAdvice, duplicateUserNames, mergePairs, userOptionLabel, type MergePair } from '../lib/duplicateUserNames'
import { MergeUserDialog } from '../components/MergeUserDialog'
import { AddMemberDialog, ProfileDialog, SetupLinkDialog, UsernameDialog, type NewMember } from '../components/MemberDialogs'
import { Combobox } from '../components/Combobox'
import { RoleBadge } from '../components/RoleBadge'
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

/** One row per person: an account with the Headscale user it is linked to.
 *  Users in Headscale that no account is linked to are listed apart, below. */
export function People({ me }: { me: Me }) {
  const qc = useQueryClient()
  const toast = useToast()
  const users = useQuery({ queryKey: ['tailnet-users'], queryFn: api.tailnetUsers })
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: api.accounts })
  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices })
  const { search, navigate } = useRouter()
  const wide = useMediaQuery(MD)

  const [newUser, setNewUser] = useState<string | null>(null)
  usePageAction({ 'new-user': () => setNewUser('') })
  const [selectedUserID, setSelectedUserID] = useState<number | null>(null)
  // /people?user=<id> opens that user (a device's owner links here); the
  // parameter is then dropped so closing the sheet does not reopen it.
  const userParam = search.get('user')
  const accountList = accounts.data?.accounts
  useEffect(() => {
    // Wait for the accounts: the user may belong to a person, and then the
    // person is what opens.
    if (!userParam || !accountList) return
    const id = Number(userParam)
    const owner = accountList.find((a) => a.headscaleUserId === id)

    if (owner) {
      navigate(`/people?account=${owner.id}`, { replace: true })

      return
    }

    if (Number.isInteger(id) && id > 0) setSelectedUserID(id)
    navigate('/people', { replace: true })
  }, [userParam, accountList, navigate])
  const [peopleQuery, setPeopleQuery] = useState('')
  const [peopleFilter, setPeopleFilter] = useState<PeopleFilter>('all')
  const [deleteTarget, setDeleteTarget] = useState<TailnetUser | null>(null)
  const [mergeTarget, setMergeTarget] = useState<MergePair | null>(null)

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['tailnet-users'] })
    void qc.invalidateQueries({ queryKey: ['accounts'] })
  }

  const create = useMutation({
    mutationFn: (name: string) => api.createTailnetUser({ name }),
    onSuccess: (u) => {
      setNewUser(null)
      invalidate()
      toast.ok(`Created ${u.name}`)
    },
    // The refusal stays in the dialog, beside the name that caused it.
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
      if (!(await ensureSudo(me.sudoUntil, 'Merging two users'))) throw new ApiError(403, 'sudo PIN not entered', 'sudo_required')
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

  // Members: people added by hand, who choose their own password through a
  // one-time link. The counter remounts the form so it opens empty each time.
  const [addMember, setAddMember] = useState<number | null>(null)
  const [setupLink, setSetupLink] = useState<SetupLink | null>(null)
  const [usernameFor, setUsernameFor] = useState<Account | null>(null)
  const add = useMutation({
    mutationFn: (m: NewMember) => api.addMember(m),
    onSuccess: (r) => {
      setAddMember(null)
      setSetupLink(r)
      invalidate()
    },
    // The refusal stays in the dialog, beside the field that caused it.
  })
  const newLink = useMutation({
    mutationFn: (id: number) => api.newSetupLink(id),
    onSuccess: setSetupLink,
    onError: toast.error,
  })
  const saveUsername = useMutation({
    mutationFn: ({ id, username }: { id: number; username: string }) => api.setUsername(id, username),
    onSuccess: (a) => {
      setUsernameFor(null)
      invalidate()
      toast.ok(`${a.email} is ${a.username} in the tailnet`)
    },
  })

  const [profileFor, setProfileFor] = useState<Account | null>(null)
  const saveProfile = useMutation({
    mutationFn: ({ id, profile }: { id: number; profile: { email: string; displayName: string } }) => api.setProfile(id, profile),
    onSuccess: (a) => {
      setProfileFor(null)
      invalidate()
      toast.ok(`Saved ${a.email}`)
    },
    // The refusal stays in the dialog, beside the fields.
  })
  const [converting, setConverting] = useState<Account | null>(null)
  const convert = useMutation({
    mutationFn: (a: Account) => api.convertAccount(a.id),
    onSuccess: (link) => {
      setConverting(null)
      invalidate()
      setSetupLink(link)
    },
    onError: (err) => {
      setConverting(null)
      toast.error(err)
    },
  })
  const [deleting, setDeleting] = useState<Account | null>(null)
  const deleteAccount = useMutation({
    mutationFn: (a: Account) => api.deleteAccount(a.id),
    onSuccess: (_, a) => {
      setDeleting(null)
      navigate('/people', { replace: true })
      invalidate()
      toast.ok(`Deleted the account ${a.email}`)
    },
    onError: (err) => {
      setDeleting(null)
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
  // Searched, filtered, and the people owning the most devices first.
  const people = listPeople(settled, users.data?.users ?? [], peopleQuery, peopleFilter)
  const leftoverUsers = usersWithoutAccount(allAccounts, users.data?.users ?? [])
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
            content="A person is an account, which signs in to Headboard and has a role, with the Headscale user that owns their devices. The two are linked by themselves at the first device sign-in; a user made with the headscale CLI is linked by hand."
          />
        </h1>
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

      {duplicateNames.size > 0 && (
        <DuplicateNamesNotice
          users={users.data?.users ?? []}
          names={duplicateNames}
          pairs={pairs}
          canMerge={canMerge}
          onMerge={setMergeTarget}
        />
      )}

      {/* One row per person: the account and the Headscale user it is linked to. */}
      <section aria-label="People" className="space-y-3">
        <div className="flex flex-col gap-3 md:flex-row md:flex-wrap md:items-center">
          <div className="relative md:w-64">
            <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" strokeWidth={1.5} />
            <Input aria-label="Find a person" value={peopleQuery} onChange={setPeopleQuery} placeholder="Find a name or e-mail" className="w-full pl-9" />
          </div>
          <ChipRadios items={PEOPLE_FILTERS} value={peopleFilter} onChange={setPeopleFilter} label="Show people" />
          <span className="flex items-center gap-3 md:ml-auto">
            {accounts.data && (
              <span className="text-xs tabular-nums text-muted-foreground">
                {people.length === settled.length ? `${people.length} ${people.length === 1 ? 'person' : 'people'}` : `${people.length} of ${settled.length} people`}
              </span>
            )}
            <Button variant="primary" icon={UserPlus} onClick={() => { add.reset(); setAddMember((n) => (n ?? 0) + 1) }}>Add member</Button>
          </span>
        </div>

        {accounts.isSuccess && settled.length > 0 && people.length === 0 ? (
          <Empty icon={Users} title="Nobody matches" hint="Try another name, or show everyone." />
        ) : !wide ? (
          accounts.isPending ? (
            <Loading label="Loading people"><SkeletonRows rows={3} cols={1} /></Loading>
          ) : (
            <CardList label="People">
              {people.map(({ account: a, user: u }) => (
                <ListRow
                  key={a.id}
                  title={a.displayName || a.email}
                  meta={`${a.email} · ${a.role}${u ? ` · ${u.devices} device${u.devices === 1 ? '' : 's'}` : ''}`}
                  trailing={<span className="flex items-center gap-2">{duplicateEmails.has(a.email.toLowerCase()) && <DuplicateEmail />}<AdmissionStatus admission={a.admission} /></span>}
                  onOpen={() => openAccount(a.id)}
                  openLabel={`Open ${a.email}`}
                />
              ))}
            </CardList>
          )
        ) : (
        <Table columns={['Person', 'Admission', 'Role', 'Headscale user', { label: 'Devices', align: 'right' }]}>
          {accounts.isPending ? (
            <SpanRow columns={5}>
              <Loading label="Loading people">
                <SkeletonRows rows={3} cols={4} />
              </Loading>
            </SpanRow>
          ) : people.length ? (
            people.map(({ account: a, user: u }) => (
              <Row key={a.id} onClick={() => openAccount(a.id)} label={`Open ${a.email}`}>
                <Cell>
                  <button type="button" data-row-open aria-label={`Open ${a.email}`} className="text-left font-medium">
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
                <Cell><RoleBadge role={a.role} /></Cell>
                <Cell>
                  <span className="flex flex-wrap items-center gap-2">
                    <LinkedUser account={a} users={users.data?.users ?? []} />
                    {u && duplicateNames.has(u.name.toLowerCase()) && <Badge tone="danger">duplicate name</Badge>}
                  </span>
                </Cell>
                <Cell align="right" muted={!u || u.devices === 0}>
                  <DeviceCount user={u} />
                </Cell>
              </Row>
            ))
          ) : (
            <SpanRow columns={5}>
              <Empty
                icon={Users}
                title="No accounts yet"
                hint="The first person to sign in becomes the owner."
              />
            </SpanRow>
          )}
        </Table>
        )}
      </section>

      {/* What is left over: users in Headscale that nobody signs in as here. */}
      <Section
        title="Headscale users without an account"
        tip={<Tip label="About users without an account" content="A service user, a user made with the Headscale command line, or someone who left. Open one to link it to an account, rename it or delete it." />}
        actions={<Button variant="ghost" icon={Plus} onClick={() => { create.reset(); setNewUser('') }}>New Headscale user</Button>}
      >
        {users.isPending ? (
          <Loading label="Loading users"><SkeletonRows rows={2} cols={wide ? 3 : 1} /></Loading>
        ) : leftoverUsers.length === 0 ? (
          <p className="text-sm text-muted-foreground">None. Every Headscale user belongs to a person above.</p>
        ) : !wide ? (
          <CardList label="Headscale users without an account">
            {leftoverUsers.map((u) => (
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
        ) : (
        <Table columns={['User', 'Sign-in', { label: 'Devices', align: 'right' }]}>
          {leftoverUsers.map((u) => (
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
              <Cell>
                <UserLinkStatus user={u} accounts={allAccounts} />
              </Cell>
              <Cell align="right" muted={u.devices === 0}>
                <DeviceCount user={u} />
              </Cell>
            </Row>
          ))}
        </Table>
        )}
      </Section>

      <NewUserDialog
        value={newUser}
        onChange={setNewUser}
        busy={create.isPending}
        error={create.error}
        onCreate={(name) => create.mutate(name)}
      />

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
        onUsername={(a) => { saveUsername.reset(); setUsernameFor(a) }}
        onSetupLink={(a) => newLink.mutate(a.id)}
        linkBusy={newLink.isPending}
        onProfile={(a) => { saveProfile.reset(); setProfileFor(a) }}
        onDelete={setDeleting}
        onConvert={setConverting}
        onClose={() => navigate('/people', { replace: true })}
        devices={devices.data?.devices ?? []}
        devicesPending={devices.isPending}
        devicesError={devices.error}
        canManageSsh={me.capabilities.includes('manage:ssh')}
        onOpenUser={(userID) => {
          navigate('/people', { replace: true })
          setSelectedUserID(userID)
        }}
      />

      <AddMemberDialog
        key={addMember ?? 0}
        open={addMember !== null}
        users={users.data?.users ?? []}
        accounts={allAccounts}
        busy={add.isPending}
        error={add.error}
        onAdd={(m) => add.mutate(m)}
        onClose={() => setAddMember(null)}
      />

      <SetupLinkDialog key={setupLink?.setupUrl ?? 'none'} link={setupLink} onClose={() => setSetupLink(null)} />

      <UsernameDialog
        key={usernameFor?.id ?? 0}
        account={usernameFor}
        busy={saveUsername.isPending}
        error={saveUsername.error}
        onSave={(username) => usernameFor && saveUsername.mutate({ id: usernameFor.id, username })}
        onClose={() => setUsernameFor(null)}
      />

      <ProfileDialog
        key={`profile-${profileFor?.id ?? 0}`}
        account={profileFor}
        busy={saveProfile.isPending}
        error={saveProfile.error}
        onSave={(profile) => profileFor && saveProfile.mutate({ id: profileFor.id, profile })}
        onClose={() => setProfileFor(null)}
      />

      <Confirm
        open={converting !== null}
        title={`Convert ${converting?.email ?? 'this account'} to a password account?`}
        body={
          'They sign in with this e-mail and a password from now on, not through the identity provider. Their role, sudo PIN, passkeys and Headscale user stay. ' +
          (converting?.id === me.user.id
            ? 'You get a one-time link: open it to choose your password.'
            : 'You get a one-time link to send them, to choose the password.')
        }
        confirmLabel="Convert account"
        onConfirm={() => converting && convert.mutate(converting)}
        onCancel={() => setConverting(null)}
        busy={convert.isPending}
      />

      <Confirm
        open={deleting !== null}
        title={`Delete the account ${deleting?.email ?? ''}?`}
        body={
          deleting?.local
            ? 'They can no longer sign in to Headboard or connect new devices through it. Their Headscale user and its devices stay, listed under Headscale users without an account. This cannot be undone.'
            : 'They are signed out and the account is removed. Their Headscale user and its devices stay. If they sign in through the identity provider again, a new account is made and waits for approval.'
        }
        confirmLabel="Delete account"
        onConfirm={() => deleting && deleteAccount.mutate(deleting)}
        onCancel={() => setDeleting(null)}
        busy={deleteAccount.isPending}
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

/** How many devices a Headscale user owns; the count opens them on the Devices board. */
function DeviceCount({ user }: { user: TailnetUser | null }) {
  if (!user) return <span aria-label="no Headscale user, so no devices">—</span>
  if (user.devices === 0) return <>0</>

  return (
    // The row opens the person; the count opens their devices instead.
    <span onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
      <Link
        to={ownerBoardHref(user)}
        aria-label={`Show ${user.name}'s ${user.devices} device${user.devices === 1 ? '' : 's'} on the Devices board`}
        className="inline-flex min-w-6 justify-end font-medium text-accent-700 underline underline-offset-2 dark:text-accent-400"
      >
        {user.devices}
      </Link>
    </span>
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

/** The linked Headscale user as plain text; it is changed in the account's details. */
function LinkedUser({ account, users }: { account: Account; users: TailnetUser[] }) {
  const name = linkedUserName(account, users)

  return name === null ? <span className="text-muted-foreground">Not linked</span> : <span className="font-mono">{name}</span>
}

function RoleSelect({ account, me, onChange }: { account: Account; me: Me; onChange: (r: Role) => void }) {
  return (
    <Select
      aria-label={`Role for ${account.email}`}
      value={account.role}
      disabled={account.id === me.user.id}
      onChange={(v) => onChange(v as Role)}
      className="w-full"
    >
      {roles.map((r) => (
        <option key={r} value={r}>
          {r}
        </option>
      ))}
    </Select>
  )
}

function LinkSelect({ account, users, onChange }: { account: Account; users: TailnetUser[]; onChange: (hsID: number | null) => void }) {
  return (
    <Combobox
      aria-label={`Headscale user for ${account.email}`}
      value={account.headscaleUserId ?? ''}
      onChange={(v) => onChange(v === '' ? null : Number(v))}
      className="w-full"
      options={[
        { value: '', label: '— not linked —' },
        ...users.map((u) => ({ value: String(u.id), label: userOptionLabel(u, users) })),
      ]}
    />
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
  onUsername,
  onSetupLink,
  linkBusy,
  onProfile,
  onDelete,
  onConvert,
  onClose,
  devices,
  devicesPending,
  devicesError,
  canManageSsh,
  onOpenUser,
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
  onUsername: (a: Account) => void
  onSetupLink: (a: Account) => void
  linkBusy: boolean
  onProfile: (a: Account) => void
  onDelete: (a: Account) => void
  onConvert: (a: Account) => void
  onClose: () => void
  /** Every device; the person's own are picked out by their Headscale user. */
  devices: Device[]
  devicesPending: boolean
  devicesError: unknown
  canManageSsh: boolean
  /** Opens the Headscale user itself, for the rare things done to it: rename, merge, delete. */
  onOpenUser: (id: number) => void
}) {
  const a = id === null ? undefined : accounts.find((x) => x.id === id)
  const user = a?.headscaleUserId === undefined ? undefined : users.find((u) => u.id === a.headscaleUserId)
  // An owner's sign-in is an owner's business; the server refuses anyone else.
  const mayChange = a !== undefined && (a.role !== 'owner' || me.capabilities.includes('manage:owners'))
  const gone = id !== null && loaded && !a
  const removePasskeys = a ? onRemovePasskeys(a) : undefined
  // An owner's admission is an owner's decision; the server refuses anyone else.
  const mayDecide = mayChange && a.id !== me.user.id
  // Rare and destructive, so they sit behind More and are never the biggest target.
  const more: MenuItem[] = []
  if (a) {
    // Your own account too: an owner who signs in through the provider moves themself.
    if (!a.local && mayChange) more.push({ label: 'Convert to password account', icon: KeyRound, hint: 'Keeps role, PIN and devices', onSelect: () => onConvert(a) })
    if (removePasskeys) more.push({ label: 'Remove passkeys', icon: Fingerprint, hint: 'Signs them out everywhere', onSelect: removePasskeys })
    if (mayDecide) more.push({ label: 'Delete account', icon: Trash2, danger: true, separated: more.length > 0, onSelect: () => onDelete(a) })
  }
  const frame = 'divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface-1 text-sm shadow-card'

  return (
    <Drawer
      open={id !== null && (a !== undefined || gone)}
      onClose={onClose}
      title={a ? a.displayName || a.email : 'Account'}
      icon={UserRound}
      subtitle={a && <span className="text-xs">{a.email}</span>}
      actions={a && (mayDecide || more.length > 0) && (
        <div className="flex w-full flex-wrap items-center gap-2">
          {/* Admission can always be changed: a rejected account can be let
              back in, and an active one shut out. */}
          {mayDecide && a.admission !== 'active' && (
            <Button variant="primary" icon={Check} disabled={busy} onClick={() => onDecide(a.id, 'active')}>{a.admission === 'rejected' ? 'Let back in' : 'Approve'}</Button>
          )}
          {mayDecide && a.admission !== 'rejected' && (
            <Button variant="danger" icon={X} disabled={busy} onClick={() => onDecide(a.id, 'rejected')}>Reject</Button>
          )}
          {more.length > 0 && <Menu label={`More actions for ${a.email}`} text="More" className="ml-auto" items={more} />}
        </div>
      )}
    >
      {gone && <p className="text-sm text-muted-foreground">That account no longer exists.</p>}
      {a && (
        <div className="space-y-6">
          {/* One row per fact, label left and value right, as on a device's page. */}
          <dl className={frame}>
            <DetailRow term="Name" action={a.local && mayChange && <Button icon={Pencil} onClick={() => onProfile(a)}>Edit</Button>}>
              <span className="break-words">{a.displayName || a.email}</span>
            </DetailRow>
            <DetailRow term="E-mail">
              <span className="break-all">{a.email}</span>
              {!a.local && <p className="mt-1 text-xs text-muted-foreground">Name and e-mail come from the identity provider at each sign-in. Change them there.</p>}
            </DetailRow>
            <DetailRow term="Admission">
              <AdmissionStatus admission={a.admission} />
            </DetailRow>
            <DetailRow term="Signed up">{new Date(a.createdAt).toLocaleString()}</DetailRow>
          </dl>

          <Section title="Access">
            <dl className={frame}>
              <DetailRow term="Role">
                <RoleSelect account={a} me={me} onChange={(r) => onRole(a.id, r)} />
                {a.id === me.user.id && <p className="mt-1 text-xs text-muted-foreground">You cannot change your own role.</p>}
              </DetailRow>
              <DetailRow term="Headscale user">
                <LinkSelect account={a} users={users} onChange={(hsID) => onLink(a.id, hsID)} />
                <LinkHint account={a} users={users} busy={busy} onLink={(hsID) => onLink(a.id, hsID)} />
              </DetailRow>
            </dl>
          </Section>

          <Section title="Sign-in">
            <dl className={frame}>
              <DetailRow term="Username" action={mayChange && <Button icon={Pencil} onClick={() => onUsername(a)}>{a.username ? 'Change' : 'Set username'}</Button>}>
                {a.username ? <span className="break-all font-mono">{a.username}</span> : <span className="text-muted-foreground">Not set</span>}
              </DetailRow>
              {a.local && (
                <DetailRow
                  term="Password"
                  action={mayDecide && (
                    <Button icon={KeyRound} disabled={linkBusy} onClick={() => onSetupLink(a)}>
                      {linkBusy ? 'Making a link…' : 'New setup link'}
                    </Button>
                  )}
                >
                  <Status ok={a.passwordSet === true} warn={!a.passwordSet} label={a.passwordSet ? 'Set' : 'Not set yet'} />
                  {a.id === me.user.id && <p className="mt-1 text-xs text-muted-foreground">Change your own password from your account page.</p>}
                </DetailRow>
              )}
            </dl>
          </Section>

          {/* What belongs to their Headscale user sits here too, so a person is one place. */}
          {user && canManageSsh && <SshKeysSection userId={user.id} userName={user.name} />}

          {user && (
            <Section
              title="Devices"
              actions={
                <button
                  type="button"
                  onClick={() => onOpenUser(user.id)}
                  className="inline-flex min-h-11 items-center text-sm font-medium text-accent-700 underline-offset-4 hover:underline md:min-h-0 dark:text-accent-400"
                >
                  Headscale user {user.name}
                </button>
              }
            >
              <OwnerDevices name={user.name} href={ownerBoardHref(user)} devices={devicesForOwner(devices, user.id)} pending={devicesPending} error={devicesError} />
            </Section>
          )}
        </div>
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
      <p className="font-medium">Policy rules naming these users fail.</p>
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
  rename: { mutate: (vars: { id: number; name: string }, opts?: { onSuccess?: () => void }) => void; isPending: boolean; error: unknown; reset: () => void }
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
      actions={user && (
        <div className="flex w-full flex-wrap items-center gap-2">
          <Button icon={Pencil} onClick={() => { rename.reset(); setRenaming(user.name) }}>Rename</Button>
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
                <Status ok label="yes" />
              ) : linkedAccount ? (
                <span className="text-sm text-muted-foreground">none (created with the CLI); linked by hand below</span>
              ) : (
                <Status ok={false} warn label="none (created with the CLI); link an account below" />
              )}
            </Field>
            <Field label="Linked Headboard account" wide>
              <Combobox
                aria-label="Linked Headboard account"
                value={linkedAccount?.id ?? ''}
                onChange={(v) => {
                  if (!user) return

                  if (v === '') {
                    if (linkedAccount) link.mutate({ id: linkedAccount.id, hsID: null })
                  } else {
                    link.mutate({ id: Number(v), hsID: user.id })
                  }
                }}
                className="w-full"
                options={[
                  { value: '', label: '— not linked —' },
                  ...accounts.map((a) => ({
                    value: String(a.id),
                    label: `${a.email} (${a.role})`,
                    hint: a.displayName && a.displayName !== a.email ? a.displayName : undefined,
                  })),
                ]}
              />
            </Field>
          </dl>

          {canManageSsh && <SshKeysSection userId={user.id} userName={user.name} />}

          <Section title="Devices">
            <OwnerDevices name={user.name} href={ownerBoardHref(user)} devices={devices} pending={devicesPending} error={devicesError} />
          </Section>
        </div>
      )}

      <Modal
        open={user !== undefined && renaming !== null}
        onClose={() => setRenaming(null)}
        title={`Rename ${user?.name ?? 'user'}`}
        description="Policy rules that name this user by the old name stop matching."
        icon={Pencil}
        onSubmit={() => {
          if (!user || renaming === null || renaming === '' || userNameProblem(renaming)) return
          rename.mutate({ id: user.id, name: renaming }, { onSuccess: () => setRenaming(null) })
        }}
        footer={
          <>
            <Button onClick={() => setRenaming(null)}>Cancel</Button>
            <Button type="submit" variant="primary" icon={Check} disabled={renaming === null || renaming === '' || renaming === user?.name || userNameProblem(renaming) !== null || rename.isPending}>
              {rename.isPending ? 'Renaming…' : 'Rename'}
            </Button>
          </>
        }
      >
        {rename.error ? <ErrorNote error={rename.error} /> : null}
        <FormField label="New name" hint={USER_NAME_RULE} error={renaming === null ? null : userNameProblem(renaming)}>
          <Input
            value={renaming ?? ''}
            onChange={setRenaming}
            className="w-full"
            invalid={renaming !== null && userNameProblem(renaming) !== null}
          />
        </FormField>
        <NameCount name={renaming ?? ''} />
      </Modal>
    </Drawer>
  )
}

/** Create a Headscale user, with Headscale's name rule checked as you type. */
function NewUserDialog({
  value,
  onChange,
  busy,
  error,
  onCreate,
}: {
  /** The name being typed; null while the dialog is closed. */
  value: string | null
  onChange: (v: string | null) => void
  busy: boolean
  error: unknown
  onCreate: (name: string) => void
}) {
  const name = value ?? ''
  const problem = userNameProblem(name)

  return (
    <Modal
      open={value !== null}
      onClose={() => onChange(null)}
      title="New Headscale user"
      description="For a user nobody signs in as, such as a service. To add a person, use Add member."
      icon={UserPlus}
      onSubmit={() => {
        if (name !== '' && !problem && !busy) onCreate(name)
      }}
      footer={
        <>
          <Button onClick={() => onChange(null)}>Cancel</Button>
          <Button type="submit" variant="primary" icon={UserPlus} disabled={name === '' || problem !== null || busy}>
            {busy ? 'Creating…' : 'Create user'}
          </Button>
        </>
      }
    >
      {error ? <ErrorNote error={error} /> : null}
      <FormField label="User name" hint={USER_NAME_RULE} error={problem}>
        <Input value={name} onChange={onChange} placeholder="e.g. alice" className="w-full" invalid={problem !== null} />
      </FormField>
      <NameCount name={name} />
    </Modal>
  )
}

/** A counter only once the name cap is in sight. */
function NameCount({ name }: { name: string }) {
  const length = [...name].length
  if (length <= USER_NAME_MAX - 20) return null

  return (
    <p className={cn('font-mono text-xs tabular-nums text-muted-foreground', length > USER_NAME_MAX && 'text-danger')}>
      {length}/{USER_NAME_MAX}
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
  const [mintingApiKey, setMintingApiKey] = useState(false)
  const [confirmRevokeKeys, setConfirmRevokeKeys] = useState(false)
  const [revokingApiKey, setRevokingApiKey] = useState<string | null>(null)
  const [revokingPreAuth, setRevokingPreAuth] = useState<string | null>(null)
  const [deletingPreAuth, setDeletingPreAuth] = useState<string | null>(null)
  const [deletingApiKey, setDeletingApiKey] = useState<string | null>(null)
  const [approving, setApproving] = useState(false)
  const [serverCommand, setServerCommand] = useState(false)
  usePageAction({
    approve: deviceManager ? () => setApproving(true) : undefined,
    'enrol-server': deviceManager ? () => setServerCommand(true) : undefined,
    'new-api-key': admin ? () => setMintingApiKey(true) : undefined,
  })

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
      void qc.invalidateQueries({ queryKey: ['api-keys'] })
    },
    // A refusal shows in the dialog that asked.
  })
  const closeApiKeyDialog = () => {
    setMintingApiKey(false)
    setApiKey(null)
    createApi.reset()
  }

  const revokeApi = useMutation({
    mutationFn: (prefix: string) => api.expireApiKey(prefix),
    onSuccess: () => {
      toast.ok('API key revoked')
      void qc.invalidateQueries({ queryKey: ['api-keys'] })
    },
    onError: toast.error,
    onSettled: () => setRevokingApiKey(null),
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
    onSettled: () => setRevokingPreAuth(null),
  })
  const deletePreAuth = useMutation({
    mutationFn: (id: string) => api.deletePreAuthKey(id),
    onSuccess: (_, id) => {
      void qc.invalidateQueries({ queryKey: ['preauth-keys'] })
      toast.ok(`Pre-auth key ${id} deleted`)
    },
    onError: toast.error,
    onSettled: () => setDeletingPreAuth(null),
  })
  const deleteApi = useMutation({
    mutationFn: (prefix: string) => api.deleteApiKey(prefix),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['api-keys'] })
      toast.ok('API key deleted')
    },
    onError: toast.error,
    onSettled: () => setDeletingApiKey(null),
  })
  const revokePreAuth = useMutation({
    mutationFn: api.revokeActivePreAuthKeys,
    onSuccess: (result) => {
      void qc.invalidateQueries({ queryKey: ['preauth-keys'] })
      const msg = preAuthRevokeMessage(result)
      if (msg.ok) toast.ok(msg.text)
      else toast.error(msg.text)
    },
    onError: toast.error,
    onSettled: () => setConfirmRevokeKeys(false),
  })
  const hardening = preAuthHardening(keys.data?.keys ?? [])

  useHashScroll(`${keys.status}${headscaleKeys.status}${users.status}`)
  const wide = useMediaQuery(MD)

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
        <div>
          <h1 className="text-display font-semibold lg:text-page">Keys</h1>
          <p className="text-sm text-muted-foreground">
            {preAuthSummary(admin, keys.isSuccess, hardening.active.length)}
          </p>
        </div>
        {deviceManager && (
          <Button variant="primary" icon={ShieldCheck} onClick={() => setApproving(true)} className="max-sm:w-full max-sm:justify-center">
            Approve a registration
          </Button>
        )}
      </header>

      {/* In-page links, named like the headings they jump to; styled as links so
          they are not mistaken for the filter chips on other pages. */}
      <nav aria-label="Sections" className="-mx-4 flex gap-x-5 overflow-x-auto px-4 [scrollbar-width:none] md:mx-0 md:px-0 [&::-webkit-scrollbar]:hidden">
        {[
          { to: '/keys#enrol', label: 'Enrol a device', show: true },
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

      <EnrolDevice onServer={deviceManager ? () => setServerCommand(true) : undefined} />

      {admin && !hardening.compliant && (
        <Section title="Automatic enrolment risk">
          <div className="space-y-3 rounded-lg border border-warn/40 bg-warn/10 p-3 text-sm">
            <p>{hardening.active.length} active pre-auth key{hardening.active.length === 1 ? '' : 's'} can still enrol a device without approval.</p>
            <Button variant="danger" icon={Ban} onClick={() => setConfirmRevokeKeys(true)}>Revoke all active keys</Button>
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
                  {state === 'active' ? (
                    <Button variant="danger" icon={Ban} ariaLabel={`Revoke pre-auth key ${k.id}`} onClick={() => setRevokingPreAuth(k.id)}>Revoke</Button>
                  ) : (
                    <Menu label={`Actions for pre-auth key ${k.id}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: () => setDeletingPreAuth(k.id) }]} />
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
                  {/* A key that still works is revoked, with its own button. One that cannot enrol anything is only tidied away. */}
                  {state === 'active' ? (
                    <Button variant="danger" icon={Ban} ariaLabel={`Revoke pre-auth key ${k.id}`} onClick={() => setRevokingPreAuth(k.id)}>
                      Revoke
                    </Button>
                  ) : (
                    <Menu label={`Actions for pre-auth key ${k.id}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: () => setDeletingPreAuth(k.id) }]} />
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
          actions={<Button icon={Plus} onClick={() => setMintingApiKey(true)}>New API key</Button>}
        >
          {keyReminder.data && (
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span className={cn('inline-flex flex-1 items-center gap-1', reminderStatusLine(keyReminder.data).tone === 'warn' && 'text-warn')} data-testid="reminder-status">
                {reminderStatusLine(keyReminder.data).text}
                <Tip label="About expiry reminders" content={<EnvText text={reminderStatusLine(keyReminder.data).hint} />} />
              </span>
              {keyReminder.data.enabled && (
                <Button
                  variant="ghost"
                  icon={Mail}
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
                      <Button variant="danger" icon={Ban} ariaLabel={`Revoke API key ${k.prefix}`} onClick={() => setRevokingApiKey(k.prefix)}>
                        Revoke
                      </Button>
                    )}
                    {expired && !k.protected && (
                      <Menu label={`Actions for API key ${k.prefix}`} items={[{ label: 'Delete', icon: Trash2, danger: true, onSelect: () => setDeletingApiKey(k.prefix) }]} />
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
        </Section>
      )}

      <Modal
        open={mintingApiKey}
        onClose={closeApiKeyDialog}
        dismissible={!apiKey}
        title={apiKey ? 'Copy the API key now' : 'New Headscale API key'}
        description={apiKey ? apiKey.warning : 'A full-access key for server-to-server automation. It is shown once and cannot be retrieved again.'}
        icon={KeyRound}
        onSubmit={apiKey ? undefined : () => { if (apiKeyExpiry && !createApi.isPending) createApi.mutate() }}
        footer={apiKey ? (
          <Button variant="primary" icon={Check} onClick={closeApiKeyDialog}>I&apos;ve copied it</Button>
        ) : (
          <>
            <Button onClick={closeApiKeyDialog}>Cancel</Button>
            <Button type="submit" variant="primary" icon={KeyRound} disabled={!apiKeyExpiry || createApi.isPending}>
              {createApi.isPending ? 'Minting…' : 'Mint API key'}
            </Button>
          </>
        )}
      >
        {apiKey ? (
          <div className="flex items-center gap-2 rounded-lg bg-surface-2 p-2">
            <code className="min-w-0 flex-1 select-all break-all font-mono text-xs">{apiKey.key}</code>
            <Mono compact label="the API key" value={apiKey.key} className="shrink-0 bg-surface-1" />
          </div>
        ) : (
          <>
            {createApi.error ? <ErrorNote error={createApi.error} /> : null}
            <div className="flex flex-wrap gap-3">
              <FormField label="Key lifetime" className="min-w-40 flex-1">
                <Select value={apiKeyLifetime} onChange={setApiKeyLifetime} className="w-full">
                  <option value="30">30 days</option>
                  <option value="90">90 days</option>
                  <option value="180">180 days</option>
                  <option value="365">365 days</option>
                  <option value="custom">Custom…</option>
                </Select>
              </FormField>
              {apiKeyLifetime === 'custom' && (
                <FormField
                  label="Days"
                  className="w-28"
                  error={customApiKeyDays !== '' && !apiKeyExpiry ? 'A positive whole number.' : null}
                >
                  <Input value={customApiKeyDays} onChange={setCustomApiKeyDays} placeholder="e.g. 45" className="w-full" invalid={customApiKeyDays !== '' && !apiKeyExpiry} />
                </FormField>
              )}
            </div>
            {apiKeyExpiry && (
              <p className="text-sm text-muted-foreground">
                Expires in <strong className="font-medium text-foreground">{apiKeyDays} day{Number(apiKeyDays) === 1 ? '' : 's'}</strong>,
                on {new Date(Date.now() + Number(apiKeyDays) * 86_400_000).toLocaleDateString()}.
              </p>
            )}
          </>
        )}
      </Modal>

      <Confirm
        open={revokingApiKey !== null}
        title={`Revoke API key ${revokingApiKey ?? ''}…?`}
        body="Any automation using it stops working immediately. This cannot be undone."
        confirmLabel="Revoke key"
        onConfirm={() => revokingApiKey && revokeApi.mutate(revokingApiKey)}
        onCancel={() => setRevokingApiKey(null)}
        busy={revokeApi.isPending}
      />
      <Confirm
        open={deletingApiKey !== null}
        title={`Delete API key ${deletingApiKey ?? ''}…?`}
        body="It has expired and can no longer be used. Deleting removes it from this list for good."
        confirmLabel="Delete key"
        onConfirm={() => deletingApiKey && deleteApi.mutate(deletingApiKey)}
        onCancel={() => setDeletingApiKey(null)}
        busy={deleteApi.isPending}
      />
      <Confirm
        open={deletingPreAuth !== null}
        title={`Delete pre-auth key ${deletingPreAuth ?? ''}?`}
        body="It can no longer enrol a device. Deleting removes it from this list for good; devices that joined with it stay on the tailnet."
        confirmLabel="Delete key"
        onConfirm={() => deletingPreAuth && deletePreAuth.mutate(deletingPreAuth)}
        onCancel={() => setDeletingPreAuth(null)}
        busy={deletePreAuth.isPending}
      />
      <Confirm
        open={revokingPreAuth !== null}
        title={`Revoke pre-auth key ${revokingPreAuth ?? ''}?`}
        body="No further device can enrol with it. Devices that already joined stay on the tailnet."
        confirmLabel="Revoke key"
        onConfirm={() => revokingPreAuth && expireKey.mutate(revokingPreAuth)}
        onCancel={() => setRevokingPreAuth(null)}
        busy={expireKey.isPending}
      />
      <Confirm
        open={confirmRevokeKeys}
        title={`Revoke ${hardening.active.length === 1 ? 'the active pre-auth key' : `all ${hardening.active.length} active pre-auth keys`}?`}
        body="After this, every device joins only through an approved registration. Devices that already joined stay on the tailnet."
        confirmLabel="Revoke all"
        onConfirm={() => revokePreAuth.mutate()}
        onCancel={() => setConfirmRevokeKeys(false)}
        busy={revokePreAuth.isPending}
      />

      {deviceManager && (
        <>
          <ApproveRegistrationDialog open={approving} onClose={() => setApproving(false)} users={users.data?.users ?? []} />
          <ServerCommandDialog open={serverCommand} onClose={() => setServerCommand(false)} capabilities={me.capabilities} onApprove={() => { setServerCommand(false); setApproving(true) }} />
        </>
      )}
    </div>
  )
}

function EnrolDevice({ onServer }: { onServer?: () => void }) {
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const command = registrationInfo.data?.headscalePublicUrl
    ? serverRegistrationCommand(registrationInfo.data.headscalePublicUrl, 'standard', '')
    : ''

  return (
    <Section
      id="enrol"
      title="Enrol a device"
      tip={<Tip label="How enrolment works" content="Running the command creates a pending request only. Send its hskey-authreq-… ID to an owner, admin or network admin, who approves it with Approve a registration." />}
      actions={onServer && <Button icon={Server} onClick={onServer}>Enrol a server</Button>}
    >
      <p className="text-sm text-muted-foreground">Run this on the device; it joins once approved.</p>
      {registrationInfo.error && <ErrorNote error={registrationInfo.error} />}
      {command ? (
        <CommandLine command={command} label="device enrolment command" />
      ) : !registrationInfo.error && <p className="text-xs text-muted-foreground">Loading the Headscale address…</p>}
    </Section>
  )
}

/** A command on one scrolling line with its copy button. */
function CommandLine({ command, label }: { command: string; label: string }) {
  return (
    <div className="flex items-center gap-2 rounded-lg bg-surface-2 py-1.5 pl-3 pr-1.5">
      <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-xs">{command}</code>
      <Mono compact label={label} value={command} className="shrink-0 bg-surface-1" />
    </div>
  )
}

/** A command for a tagged server, subnet router or exit node. */
function ServerCommandDialog({ open, onClose, capabilities, onApprove }: { open: boolean; onClose: () => void; capabilities: string[]; onApprove: () => void }) {
  const [serverKind, setServerKind] = useState<ServerRegistrationKind>('tagged')
  const [serverValue, setServerValue] = useState('')
  const [selectedTags, setSelectedTags] = useState<string[]>([])
  const registrationInfo = useQuery({ queryKey: ['registration-info'], queryFn: api.registrationInfo })
  const policy = useQuery(policyQuery(capabilities))

  const needsServerValue = serverKind === 'tagged' || serverKind === 'subnet'
  const commandValue = serverKind === 'tagged' ? selectedTags.join(',') : serverValue.trim()
  const command = registrationInfo.data?.headscalePublicUrl && (!needsServerValue || commandValue)
    ? serverRegistrationCommand(registrationInfo.data.headscalePublicUrl, serverKind, commandValue)
    : ''

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      title="Enrol a server"
      description="Run the command on the server; it joins once approved."
      icon={Server}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" icon={ShieldCheck} onClick={onApprove}>Approve a registration</Button>
        </>
      }
    >
      {(registrationInfo.error || policy.error) && <ErrorNote error={registrationInfo.error ?? policy.error} />}

      <FormField label="Server type">
        <Select
          value={serverKind}
          onChange={(v) => {
            setServerKind(v as ServerRegistrationKind)
            setServerValue('')
            setSelectedTags([])
          }}
          className="w-full sm:w-56"
        >
          <option value="tagged">Tagged server</option>
          <option value="subnet">Subnet router</option>
          <option value="exit">Exit node</option>
        </Select>
      </FormField>
      {serverKind === 'tagged' && (
        <FormField group label="Tags" hint="Only tags declared in tag owners can be used.">
          {policy.isLoading
            ? <p className="text-xs text-muted-foreground">Loading saved tag owners…</p>
            : <TagSelector tags={policy.data?.tokens.tags ?? []} value={selectedTags} onChange={setSelectedTags} />}
        </FormField>
      )}
      {serverKind === 'subnet' && (
        <FormField label="Subnet routes" hint="Comma-separated CIDRs this server advertises.">
          <Input value={serverValue} onChange={setServerValue} placeholder="10.0.0.0/24,192.168.1.0/24" className="w-full font-mono text-xs" />
        </FormField>
      )}

      <div>
        <p className="mb-1.5 text-sm font-medium">Command</p>
        {command ? (
          <CommandLine command={command} label="server registration command" />
        ) : (
          <p className="rounded-lg border border-dashed border-border px-3 py-2.5 text-xs text-muted-foreground">
            {needsServerValue
              ? serverKind === 'tagged' ? 'Select at least one saved tag to generate the command.' : 'Enter subnet routes to generate the command.'
              : 'Loading the Headscale address…'}
          </p>
        )}
      </div>
    </Modal>
  )
}

/**
 * Approve or reject a registration by the id the device printed.
 *
 * A form rather than an inbox, because Headscale v0.29.3 offers approve, reject
 * and register by auth id and nothing that enumerates what is pending. The id
 * travels out of band: the Tailscale client prints it on the device, and the
 * person enrolling passes it on. Headscale main's /api/v2 is expected to expose
 * the queue, at which point this becomes a list.
 *
 * On success the dialog closes and a toast names the device; a refusal stays
 * in the dialog with the id still in the field.
 */
function ApproveRegistrationDialog({ open, onClose, users }: { open: boolean; onClose: () => void; users: TailnetUser[] }) {
  const qc = useQueryClient()
  const [authId, setAuthId] = useState('')
  const [user, setUser] = useState('')
  const toast = useToast()

  const finish = (msg: string) => {
    toast.ok(msg)
    void qc.invalidateQueries({ queryKey: ['devices'] })
    setAuthId('')
    setUser('')
    onClose()
  }

  const approve = useMutation({
    mutationFn: () => api.approveRegistration(authId.trim(), user || undefined),
    onSuccess: (res) => finish(registrationDoneMessage('approved', authId, res.device)),
  })

  const reject = useMutation({
    mutationFn: () => api.rejectRegistration(authId.trim()),
    onSuccess: () => finish(registrationDoneMessage('rejected', authId)),
  })

  // Approve and Reject share one error slot. Each button clears the other's
  // old error, so the slot shows what the last click returned.
  const idHint = registrationIdHint(authId)
  const ready = authId.trim().length > 13 && idHint === null
  const busy = approve.isPending || reject.isPending
  const close = () => {
    approve.reset()
    reject.reset()
    onClose()
  }

  return (
    <Modal
      open={open}
      onClose={close}
      title="Approve a registration"
      description="Paste the ID the device printed after tailscale up."
      icon={ShieldCheck}
      onSubmit={() => {
        if (!ready || busy) return
        reject.reset()
        approve.mutate()
      }}
      footer={
        <>
          <Button variant="danger" icon={X} disabled={!ready || busy} onClick={() => { approve.reset(); reject.mutate() }} className="mr-auto">
            {reject.isPending ? 'Rejecting…' : 'Reject'}
          </Button>
          <Button onClick={close}>Cancel</Button>
          <Button type="submit" variant="primary" icon={ShieldCheck} disabled={!ready || busy}>
            {approve.isPending ? 'Approving…' : 'Approve'}
          </Button>
        </>
      }
    >
      {(approve.error || reject.error) && <ErrorNote error={approve.error ?? reject.error} />}

      <FormField label="Registration ID" error={idHint}>
        <Input
          invalid={idHint !== null}
          value={authId}
          onChange={setAuthId}
          placeholder="hskey-authreq-…"
          className="w-full font-mono text-xs"
        />
      </FormField>

      <FormField label="Assign to" hint="Leave as requested to keep the user the device signed in as.">
        <Combobox
          aria-label="Assign to"
          value={user}
          onChange={setUser}
          className="w-full"
          options={[
            { value: '', label: '— as requested —' },
            ...users.map((u) => ({ value: u.name, label: userOptionLabel(u, users) })),
          ]}
        />
      </FormField>
    </Modal>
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
