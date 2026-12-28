import { useEffect, useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Lock, RotateCcw, TriangleAlert } from 'lucide-react'
import { api, isCancelledSudo, type Setting } from '../lib/api'
import { SETTING_GROUPS, SETTING_META, type SettingMeta } from '../lib/settings'
import { cn } from '../lib/cn'
import { Button, Confirm, ErrorNote, Input, Mono, Section, Status } from '../components/ui'
import { Link } from '../lib/router'
import { headscaleOidcYaml } from '../lib/members'
import { Loading, SkeletonRows } from '../components/Skeleton'
import { Tip } from '../components/Tip'
import { useToast } from '../components/toastContext'

/**
 * Owner-only options that change Headboard for everyone. The server decides
 * each value's source: an environment variable locks it (shown read-only,
 * never as a disabled form), otherwise it is saved here or left at its default.
 * A save the server refuses for want of the PIN opens the PIN prompt (lib/api).
 */
export function Settings() {
  const settings = useQuery({ queryKey: ['settings'], queryFn: api.settings })
  const byKey = new Map((settings.data?.settings ?? []).map((s) => [s.key, s]))

  return (
    <div className="space-y-8">
      <header>
        <h1 className="flex items-center gap-2 text-display font-semibold lg:text-page">
          Settings
          <Tip
            label="About settings"
            content="Saving asks for your PIN and is recorded in Activity. The Headscale address and key, identity provider, trusted proxies and mail server stay in the environment: a wrong value there could lock everyone out of this page."
          />
        </h1>
        <p className="text-sm text-muted-foreground">Changes apply to everyone.</p>
      </header>

      {settings.error && <ErrorNote error={settings.error} />}

      {SETTING_GROUPS.map((g) => (
        <Section key={g.title} title={g.title}>
          {settings.isPending ? (
            <Loading label={`Loading ${g.title} settings`}>
              <SkeletonRows rows={g.keys.length} cols={2} />
            </Loading>
          ) : (
            <ul className="divide-y divide-border rounded-xl border border-border bg-surface-1 shadow-card">
              {g.keys.map((key) => {
                const s = byKey.get(key)
                const meta = SETTING_META[key]

                return s && meta ? <SettingRow key={key} setting={s} meta={meta} /> : null
              })}
            </ul>
          )}
        </Section>
      ))}

      <HeadscaleSignIn />
    </div>
  )
}

/**
 * The built-in sign-in for Headscale: whether it is on, and what Headscale's
 * own config must say. Read-only: it is switched on in the environment,
 * because its secret must never be stored or shown here.
 */
function HeadscaleSignIn() {
  const provider = useQuery({ queryKey: ['oidc-provider'], queryFn: api.oidcProvider })
  const p = provider.data

  return (
    <Section title="Sign-in for Headscale" tip={<Tip label="About sign-in for Headscale" content="With this on, Headscale signs people in against Headboard: add a member on People and they connect their own devices, with no separate identity provider. It is switched on with HEADBOARD_OIDC_PROVIDER_SECRET in the environment." />}>
      {provider.error ? (
        <ErrorNote error={provider.error} />
      ) : !p ? (
        <Loading label="Loading sign-in for Headscale">
          <SkeletonRows rows={2} cols={2} />
        </Loading>
      ) : (
        <div className="space-y-4 rounded-xl border border-border bg-surface-1 p-4 shadow-card sm:p-5">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Status ok={p.enabled} bad={!p.enabled && !!p.problem} label={p.enabled ? 'On' : 'Off'} />
            {!p.enabled && p.problem && <span className="text-sm text-muted-foreground">A secret is set, but it cannot be used yet.</span>}
          </div>

          {!p.enabled && p.problem && <Note tone="warn">{p.problem}</Note>}

          {!p.enabled && (
            <p className="text-sm text-muted-foreground">
              To turn it on, follow <Link to="/help#sign-in-for-headscale" className="text-accent-700 underline underline-offset-2 dark:text-accent-400">Sign-in for Headscale</Link> on the Help page.
            </p>
          )}

          {p.enabled && (
            <>
              {p.headscale === 'callback-missing' && (
                <Note tone="warn">Headscale is not answering its sign-in callback (404). It may have started without sign-in: check its log, then restart it.</Note>
              )}
              {p.headscale === 'unknown' && <Note tone="warn">Headscale could not be asked whether it uses this sign-in.</Note>}
              {p.headscale === 'active' && (
                <p className="text-sm text-muted-foreground">Headscale answers its sign-in callback.</p>
              )}

              <dl className="grid gap-3 text-sm sm:grid-cols-[9rem_1fr] sm:gap-x-4">
                <dt className="text-muted-foreground">Issuer</dt>
                <dd className="min-w-0"><Mono value={p.issuer ?? ''} label="the issuer" className="max-w-full break-all text-left" /></dd>
                <dt className="text-muted-foreground">Client ID</dt>
                <dd className="min-w-0"><Mono value={p.clientId ?? ''} label="the client ID" /></dd>
                <dt className="text-muted-foreground">Redirect address</dt>
                <dd className="min-w-0"><Mono value={p.redirectUri ?? ''} label="the redirect address" className="max-w-full break-all text-left" /></dd>
              </dl>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="text-sm font-medium">For Headscale's config.yaml</h3>
                  <Mono compact value={headscaleOidcYaml({ issuer: p.issuer ?? '', clientId: p.clientId ?? '' })} label="the oidc block" />
                </div>
                <pre className="overflow-x-auto rounded-lg border border-border bg-surface-0 p-3 font-mono text-xs leading-5">{headscaleOidcYaml({ issuer: p.issuer ?? '', clientId: p.clientId ?? '' })}</pre>
                <p className="text-xs text-muted-foreground">The redirect address must be Headscale's server_url followed by /oidc/callback. Restart Headscale after changing its config.</p>
              </div>
            </>
          )}
        </div>
      )}
    </Section>
  )
}

function SettingRow({ setting: s, meta }: { setting: Setting; meta: SettingMeta }) {
  const qc = useQueryClient()
  const toast = useToast()
  const id = useId()
  const locked = s.source === 'environment'

  const apply = (next: Setting) => qc.setQueryData<{ settings: Setting[] }>(['settings'], (old) => old && { settings: old.settings.map((x) => (x.key === next.key ? next : x)) })

  const save = useMutation({
    mutationFn: (value: string) => api.updateSetting(s.key, value),
    onSuccess: (next) => {
      apply(next)
      toast.ok(`${meta.label}: saved`)
    },
    onError: (err) => {
      if (!isCancelledSudo(err)) toast.error(err)
    },
  })
  const reset = useMutation({
    mutationFn: () => api.resetSetting(s.key),
    onSuccess: (next) => {
      apply(next)
      toast.ok(`${meta.label}: back to the default`)
    },
    onError: (err) => {
      if (!isCancelledSudo(err)) toast.error(err)
    },
  })
  const busy = save.isPending || reset.isPending
  // A switch changes Headboard for everyone at once, so it is confirmed first.
  const [pendingSwitch, setPendingSwitch] = useState<string | null>(null)
  const help = s.kind === 'choice' && meta.choices ? `${meta.help} ${Object.values(meta.choices).join(' ')}` : meta.help

  return (
    <li className="grid gap-3 px-4 py-4 md:grid-cols-[minmax(0,1fr)_minmax(0,20rem)] md:gap-6" data-setting={s.key} data-source={s.source}>
      <div className="min-w-0 space-y-1">
        <div className="flex items-center gap-1.5">
          <label htmlFor={`${id}-control`} className="text-sm font-medium text-foreground">
            {meta.label}
          </label>
          <Tip label={`About ${meta.label}`} content={help} />
        </div>
        {/* The help lives in the tip; screen readers still get it with the control. */}
        <span id={`${id}-help`} className="sr-only">
          {help}
        </span>
        <SourceLine setting={s} busy={busy} onReset={() => reset.mutate()} />
        {s.problem && <Note tone="warn">{s.problem}</Note>}
        {s.unavailable && <Note tone="warn">Not available: {s.unavailable}</Note>}
      </div>

      <div className="min-w-0 md:pt-0.5">
        {locked ? (
          <LockedValue setting={s} meta={meta} id={`${id}-control`} />
        ) : s.kind === 'bool' ? (
          <SwitchControl id={`${id}-control`} setting={s} meta={meta} busy={busy} describedBy={`${id}-help`} onChange={setPendingSwitch} />
        ) : s.kind === 'choice' ? (
          <ChoiceControl id={`${id}-control`} setting={s} meta={meta} busy={busy} onChange={(v) => save.mutate(v)} />
        ) : (
          <TextControl
            id={`${id}-control`}
            setting={s}
            meta={meta}
            busy={save.isPending}
            describedBy={`${id}-help`}
            error={save.error && !isCancelledSudo(save.error) ? save.error : null}
            onSave={(v) => save.mutate(v)}
          />
        )}
      </div>

      <Confirm
        open={pendingSwitch !== null}
        title={`Turn ${pendingSwitch === 'on' ? 'on' : 'off'} ${meta.label.toLowerCase()}?`}
        body={`${(pendingSwitch === 'on' ? meta.on : meta.off) ?? ''} This applies to everyone.`}
        confirmLabel={pendingSwitch === 'on' ? 'Turn on' : 'Turn off'}
        busy={save.isPending}
        onConfirm={() => {
          if (pendingSwitch) save.mutate(pendingSwitch)
          setPendingSwitch(null)
        }}
        onCancel={() => setPendingSwitch(null)}
      />
    </li>
  )
}

/** Where the value comes from, and the way back to the default when it was saved here. */
function SourceLine({ setting: s, busy, onReset }: { setting: Setting; busy: boolean; onReset: () => void }) {
  if (s.source === 'environment') {
    return (
      <p className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
        <Lock aria-hidden className="size-3.5 shrink-0" strokeWidth={1.75} />
        <span title="Change it in the environment and restart Headboard">
          Set by <code className="font-mono text-foreground">{s.env}</code>
        </span>
      </p>
    )
  }

  if (s.source === 'saved') {
    return (
      <p className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <span title={s.updatedAt ? `Saved ${new Date(s.updatedAt).toLocaleString()}` : undefined}>Saved · default {s.default || 'off'}</span>
        <button
          type="button"
          disabled={busy}
          onClick={onReset}
          className="inline-flex min-h-11 items-center gap-1 font-medium text-accent-700 underline-offset-4 hover:underline disabled:opacity-50 md:min-h-6 dark:text-accent-400"
        >
          <RotateCcw aria-hidden className="size-3.5" strokeWidth={1.75} />
          Use default
        </button>
      </p>
    )
  }

  return <p className="text-xs text-muted-foreground">Default</p>
}

function Note({ tone, children }: { tone: 'warn'; children: React.ReactNode }) {
  return (
    <p className={cn('flex items-start gap-1.5 text-xs', tone === 'warn' && 'text-warn')}>
      <TriangleAlert aria-hidden className="mt-px size-3.5 shrink-0" strokeWidth={1.75} />
      <span className="min-w-0">{children}</span>
    </p>
  )
}

/** A value the environment sets: shown as a reading, not as a disabled form. */
function LockedValue({ setting: s, meta, id }: { setting: Setting; meta: SettingMeta; id: string }) {
  const words = s.kind === 'bool' ? (s.value === 'on' ? 'On' : 'Off') : s.kind === 'choice' ? meta.choices?.[s.value]?.split(':')[0] ?? s.value : s.value || meta.emptyLabel || 'Off'

  return (
    <output id={id} className={cn('block text-sm text-foreground', (s.kind === 'duration' || (s.kind === 'url' && s.value)) && 'font-mono')}>
      {words}
    </output>
  )
}

function SwitchControl({
  id,
  setting: s,
  meta,
  busy,
  describedBy,
  onChange,
}: {
  id: string
  setting: Setting
  meta: SettingMeta
  busy: boolean
  describedBy: string
  onChange: (value: string) => void
}) {
  const on = s.value === 'on'

  return (
    <label htmlFor={id} className="flex min-h-11 cursor-pointer items-start gap-3 md:min-h-0">
      <input
        id={id}
        type="checkbox"
        role="switch"
        checked={on}
        disabled={busy}
        aria-describedby={describedBy}
        onChange={(e) => onChange(e.target.checked ? 'on' : 'off')}
        className="peer sr-only"
      />
      <span
        aria-hidden
        className={cn(
          'relative mt-0.5 inline-flex h-5 w-9 shrink-0 rounded-full border transition-colors duration-150',
          'peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-accent-500 peer-disabled:opacity-50',
          on ? 'border-accent-500 bg-accent-500' : 'border-border bg-surface-2',
        )}
      >
        <span className={cn('absolute top-0.5 size-3.5 rounded-full bg-white transition-transform duration-150 ease-out', on ? 'translate-x-[1.125rem]' : 'translate-x-0.5')} />
      </span>
      <span className="text-sm font-medium" title={on ? meta.on : meta.off}>
        {on ? 'On' : 'Off'}
      </span>
    </label>
  )
}

function ChoiceControl({
  id,
  setting: s,
  meta,
  busy,
  onChange,
}: {
  id: string
  setting: Setting
  meta: SettingMeta
  busy: boolean
  onChange: (value: string) => void
}) {
  return (
    <fieldset id={id} className="flex flex-wrap gap-x-4" disabled={busy}>
      <legend className="sr-only">{meta.label}</legend>
      {(s.choices ?? []).map((c) => {
        const [name] = (meta.choices?.[c] ?? c).split(': ')

        return (
          <div key={c} className="flex items-center gap-1.5">
            <label className="flex min-h-11 cursor-pointer items-center gap-2.5 rounded-lg px-2 py-1 hover:bg-surface-2 md:min-h-8">
              <input type="radio" name={id} value={c} checked={s.value === c} onChange={() => onChange(c)} className="accent-accent-500" />
              <span className="text-sm font-medium">{name}</span>
            </label>
          </div>
        )
      })}
    </fieldset>
  )
}

function TextControl({
  id,
  setting: s,
  meta,
  busy,
  describedBy,
  error,
  onSave,
}: {
  id: string
  setting: Setting
  meta: SettingMeta
  busy: boolean
  describedBy: string
  error: unknown
  onSave: (value: string) => void
}) {
  const [draft, setDraft] = useState(s.value)
  // A save (or a reset) elsewhere moves the value; the field follows it.
  useEffect(() => setDraft(s.value), [s.value])

  const dirty = draft.trim() !== s.value
  const hintId = `${id}-hint`
  const hint = s.kind === 'duration' ? `${s.min} to ${s.max}` : 'Empty turns it off'

  return (
    <form
      className="space-y-1.5"
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty && !busy) onSave(draft)
      }}
    >
      <div className="flex gap-2">
        <Input
          id={id}
          value={draft}
          onChange={setDraft}
          placeholder={s.kind === 'url' ? 'http://headscale:9090' : s.default}
          aria-describedby={`${describedBy} ${hintId}`}
          invalid={Boolean(error)}
          className="min-w-0 flex-1 font-mono max-md:h-11 max-md:text-base"
        />
        <Button type="submit" variant="primary" disabled={!dirty || busy} className="max-md:h-11">
          {busy ? 'Saving…' : 'Save'}
        </Button>
      </div>
      <p id={hintId} className="text-xs text-muted-foreground">
        {s.kind === 'url' && !s.value ? meta.emptyLabel : hint}
      </p>
      {error ? <ErrorNote error={error} /> : null}
    </form>
  )
}
