# Headboard

A web control plane for [Headscale](https://headscale.net) — a modern UI with a real ACL
editor, logins for *every* user rather than one shared admin, and a self-service portal where
people can see their own devices and the rules that actually apply to them.

Runs as a single container against your existing Headscale. No database server, and no identity
provider unless you want one.


## The idea

Headscale's policy engine is an importable Go package. Headboard reads policy, users and nodes
over the Headscale REST API, feeds them to Headscale's own `PolicyManager`, and reads the answers
back:

| Question | Answered by |
| --- | --- |
| Who can reach this device? | `FilterForNode(node)` |
| What can this device reach? | `FilterForNode` over `BuildPeerMap` peers |
| Which peers does it see? | `BuildPeerMap(nodes)` |
| Can A reach B on port N? | the destination's own filter, ports checked against `DstPorts` |
| Does the policy still hold? | its own `tests` / `sshTests` blocks |

Nothing about ACL semantics is re-implemented, so alias expansion, `autogroup:self`, tag
resolution and rule reduction stay correct on the day Headscale changes them.

**The trade:** Headboard is compiled against one Headscale version (`v0.29.8`). Upgrade the server
and the `go.mod` pin together.

## Screenshots

### Tailnet dashboard

![Headboard dashboard showing the tailnet device inventory](docs/images/headboard-dashboard.png)

### Access-control workbench

![Headboard access-control workbench showing editable policy rules](docs/images/headboard-acl.png)

## Requirements

- Headscale **v0.29.x** with `policy.mode = database` (ACL writes over the API need it)
- An admin API key: `headscale apikeys create --expiration 90d`
- Docker, or Go 1.26 + Node 22 + pnpm to build from source

Nothing else. Headboard's own store is a SQLite file, and it creates its first administrator
itself — an identity provider is optional and can be added later.

## Deploy

Headboard needs an existing, reachable Headscale REST API and one of its admin API keys. It does
not start, configure, or replace Headscale. `HEADSCALE_URL` is the **Headscale server base URL**:
Headboard calls `<HEADSCALE_URL>/version` and `<HEADSCALE_URL>/api/v1/node`. Do not put the
Headboard URL, or another web UI in this variable — an HTML response or a 404 means the
URL or reverse-proxy route is wrong.

### 1. Create the environment file

```sh
cp .env.example .env
```

For a normal HTTPS deployment, set these values in `.env`:

```env
HEADSCALE_URL=https://headscale.example.com
HEADSCALE_API_KEY=hskey-api-...
HEADBOARD_PUBLIC_URL=https://headboard.example.com
```

`HEADBOARD_PUBLIC_URL` is the address a browser uses. It must be the externally reachable
`https://` address in a normal deployment; the service refuses plain HTTP outside
`HEADBOARD_DEV=true`, keeping session cookies secure. If a reverse proxy serves Headboard at a
path, include it here — for example, `https://vpn.example.com/manage`.

Behind a reverse proxy, also set `HEADBOARD_TRUSTED_PROXIES` to the proxy's address (for example the
Docker network, `172.16.0.0/12`). Without it Headboard ignores forwarding headers — anyone could
send them — so the sign-in limit and *Activity* see the proxy's address instead of the client's.

Headscale itself may use `http://` only for an isolated local/private setup. Do not use HTTP to a
remote production server: the Headscale admin API key would travel unencrypted.

### Option A: build from this checkout

Use this when you have the source checkout and want Docker Compose to build the image locally:

```sh
docker compose -p headboard up -d --build
docker compose -p headboard logs -f headboard
```

This uses [`compose.yaml`](compose.yaml), creates the `headboard-data` volume, and publishes the
port configured in that file. To stop it later without deleting accounts, sessions, audit history,
or policy history:

```sh
docker compose -p headboard down
```

### Option B: pull a published release image

Use [`compose.release.yaml`](compose.release.yaml) when deploying a tagged release. It pulls
`ghcr.io/jemang/headboard`; choose a fixed tag rather than `latest`:

```env
# Add to .env
HEADBOARD_VERSION=0.2.0
```

Then pull and start it:

```sh
docker compose -p headboard -f compose.release.yaml pull
docker compose -p headboard -f compose.release.yaml up -d
docker compose -p headboard -f compose.release.yaml logs -f headboard
```

For a private registry package, authenticate on the deployment host before the pull:

```sh
docker login ghcr.io
```

To upgrade, change `HEADBOARD_VERSION` in `.env`, then repeat `pull` and `up -d`. Docker Compose
preserves the `headboard-data` volume, so the Headboard database survives an image upgrade.

### Option C: build a local tagged image, then run the release Compose file

This is useful for testing the release container before publishing it. Build an image with the
same name that [`compose.release.yaml`](compose.release.yaml) expects:

```sh
docker buildx build --load \
  --platform linux/arm64 \
  --build-arg VERSION=0.2.0-local \
  -t ghcr.io/jemang/headboard:0.2.0-local \
  .
```

Use `linux/amd64` on an Intel/Linux host. Add this to `.env`:

```env
HEADBOARD_VERSION=0.2.0-local
```

Start without pulling from GHCR, because the image already exists locally:

```sh
docker compose -p headboard-local -f compose.release.yaml up -d --pull never
```

### Local HTTP test only

When running Headboard locally without TLS, use the embedded UI in the release image and make the
port and public URL agree. For a `3001:3000` mapping, for example:

```env
HEADBOARD_PUBLIC_URL=http://127.0.0.1:3001
HEADBOARD_DEV=true
HEADBOARD_DEV_UI_PROXY=
```

`HEADBOARD_DEV=true` does not prevent Headboard from contacting a Headscale server. It only enables
local-development behavior, including non-secure session cookies. `HEADBOARD_DEV_UI_PROXY=` is
important in a container: without that explicit empty value, development mode tries to proxy the UI
to Vite at `127.0.0.1:5173`, which does not run inside the release image. Do not use either setting
for a public deployment.

If you change the host side of the Compose port mapping, change `HEADBOARD_PUBLIC_URL` to the same
host port. The container always listens on port `3000`; for example, `3001:3000` is reached at
`http://127.0.0.1:3001`.

### First sign-in

On the first start Headboard creates an owner account and prints its password **once**:

```
$ docker compose logs headboard
────────────────────────────────────────────────────
First run. Owner account created:
  email:    admin@headboard.local
  password: 3qow-i3wv-ufqx-hmdz-vx7v
Shown once — change it after signing in.
────────────────────────────────────────────────────
```

Open `HEADBOARD_PUBLIC_URL`, sign in with that password, and change it under *Account*.

Lost it? Run the reset inside the container; the new password is printed once and every session
the account had is signed out:

```sh
docker exec <container> headboard reset-password --email admin@headboard.local
```

Starting once with `HEADBOARD_ADMIN_RESET=1` still works for the local owner too. Unset it afterwards.

> The database lives in the `headboard-data` volume. Delete it and the next start is a first run
> again: new password, empty audit log. Your tailnet is untouched — Headscale remains the source of
> truth for devices, users and the policy.

### Configuration

Everything is environment variables. The ones without a default must be set.

Seven of them can also be changed by an owner on the **Settings** page, without a restart: session
lifetime, passkeys, auto-merge of duplicate users, the server-offline severity, the API key check
interval and "all keys", and the Headscale debug server URL. For those, a variable that is set wins
and the page shows it read-only ("Set by `HEADBOARD_…`"); leave it unset (or empty, as the Compose
files do) to manage it on the page. Saving there needs the sudo PIN and is recorded in Activity.
Everything that could lock people out of that page (Headscale address and key, public URL, identity
provider, trusted proxies, SMTP) stays environment-only.

| Variable | Default | What it does |
| --- | --- | --- |
| `HEADSCALE_URL` | — | Base URL of your Headscale, no trailing slash |
| `HEADSCALE_API_KEY` | — | Admin key. Stays in the server process; the browser never sees it |
| `HEADSCALE_PUBLIC_URL` | `HEADSCALE_URL` | The address *devices* reach Headscale at, when it differs from the one Headboard uses. Goes into the generated `tailscale up` command |
| `DATABASE_URL` | `headboard.db` | SQLite file for Headboard's own store. The image points it at `/data/headboard.db` |
| `HEADBOARD_ADMIN_EMAIL` | `admin@headboard.local` | The owner created on first run |
| `HEADBOARD_ADMIN_RESET` | `false` | Mint and print a new owner password at startup |
| `HEADBOARD_PUBLIC_URL` | `http://127.0.0.1:3000` | Where browsers reach Headboard. Required to use `https://` outside development; the OIDC redirect is derived from it |
| `HEADBOARD_DEV` | `false` | Enables local development conveniences, including HTTP session cookies. Do not set in production |
| `HEADBOARD_DEV_UI_PROXY` | `http://127.0.0.1:5173` in development | Set to an empty value with `HEADBOARD_DEV=true` in a container to serve the embedded UI instead of proxying to Vite |
| `OIDC_ISSUER` | — | Optional. Same issuer as Headscale — see below |
| `OIDC_CLIENT_ID` / `OIDC_CLIENT_SECRET` | — | Client registered with that issuer |
| `HEADBOARD_POLL_INTERVAL` | `5s` | Headscale has no event stream; this is the staleness bound |
| `HEADBOARD_SESSION_LIFETIME` | `12h` | How long a login lasts (15m–720h). Also on the Settings page |
| `HEADSCALE_DEBUG_URL` | off | Headscale's debug server (its `metrics_listen_addr`, e.g. `http://headscale:9090`), read for each device's Tailscale version. Headscale must listen on `0.0.0.0:9090`; never publish that port. Also on the Settings page |
| `HEADSCALE_DEBUG_KEY` | — | Sent as `?debugkey=`; must equal the file at Headscale's `TS_DEBUG_KEY_PATH`. Each `/debug` page refuses a container address without it. Environment only |
| `HEADBOARD_TRUSTED_PROXIES` | none | Comma-separated CIDRs or addresses of your reverse proxies. Only requests from these may set the client address with `X-Forwarded-For` / `X-Real-IP` |
| `HEADBOARD_ADDR` | `:3000` | Listen address |
| `HEADBOARD_SMTP_HOST` | — | Turns on API key expiry e-mails — see below |
| `HEADBOARD_PASSKEYS` | on for `https://` or `http://localhost` | `on` or `off`. Passkey sign-in — see below. Also on the Settings page |
| `HEADBOARD_AUTO_MERGE_USERS` | `on` | `on` or `off`. Merge a hand-made Headscale user into the same person's identity-provider user — see [Duplicate user names](#duplicate-user-names). A bad value logs a warning and uses `on`. Also on the Settings page |

### Tailscale client versions

The Devices page can show which Tailscale version each device runs, and flag the ones Headscale
cannot serve. Headscale's API does not return it, so Headboard reads Headscale's debug server
instead. Until that is set up the column stays hidden. Three changes, on the Headscale side and
Headboard's:

1. In Headscale's `config.yaml`, listen on the Compose network, not only inside its own container:

   ```yaml
   metrics_listen_addr: 0.0.0.0:9090
   ```

   Never publish port 9090: the debug server exposes every node and the policy.

2. Give Headscale a debug key file, and Headboard the same key:

   ```sh
   openssl rand -hex 32 > config/debug.key && chmod 600 config/debug.key
   echo "HEADSCALE_DEBUG_KEY=$(cat config/debug.key)" >> .env
   ```

   ```yaml
   # headscale service
   environment:
     TS_DEBUG_KEY_PATH: /etc/headscale/debug.key
   ```

3. Point Headboard at it, in `.env` or the Compose file:

   ```sh
   HEADSCALE_DEBUG_URL=http://headscale:9090
   ```

   The Settings page accepts this URL only on `HEADSCALE_URL`'s host, so the debug key cannot be
   sent elsewhere. When `HEADSCALE_URL` is Headscale's public `https://` address, set the
   container address here in the environment instead.

Then `docker compose up -d headscale headboard`; the column appears within about 30 seconds.
`compose.release.yaml` carries a commented `headscale` service with all of this in place.

### Notifications

Headboard raises a notification for every active owner and admin when something needs attention.
They appear under the bell in the header and on the *Notifications* page, where each admin has their
own read state; the *Waiting on you* list stays as it is, for pending work. Each notification has a
severity — **critical**, **important** or **info** — and repeats of the same event are merged into
one notification with a count rather than piling up. Notifications never carry a key, a secret or
policy text.

When the condition behind a notification is over (Headscale answers again, the versions match, the
account is approved), Headboard marks it *resolved*. A resolved notification no longer counts: it
does not light or redden the bell and is left out of the *Unread* filter, so the badge and that
filter always show the same notifications. It stays in the *All* and severity lists, marked
resolved, as a record of what happened.

With an SMTP relay configured, each notification is also e-mailed. On their *Account* page every
admin chooses which severities they get by e-mail (critical and important by default, info off) and
may give an address other than their sign-in address. Below the severity switches every kind in the
table further down has its own e-mail switch: turning one off (for example `node.offline`) mutes that
kind's e-mail without muting the rest of its severity, and turning one on mails it even when its
severity is off. A kind without a choice of its own is marked *default* and follows its severity
switch; *Reset to default* clears a choice. `apikey.expiry` has two severities (14 and 7 days
important, the rest critical): its choice covers all five reminders. The list, and the hints under
the severity switches, come from one table in `internal/alerts/kinds.go`. The choices are read when
an e-mail is sent, are saved with the PIN like the severity switches, and never change what is
shown in-app; an address that cannot receive mail, such as
the default `admin@headboard.local`, is skipped. In-app notifications are always on. A failed
e-mail is retried with backoff (1 min, 5 min, 30 min, 2 h, 6 h) and never holds up a request; after
three failures in a row Headboard raises an in-app-only notification about it, so a broken relay
cannot cause mail about mail. Read info notifications are deleted after 90 days, everything else
after a year.

**API key expiry.** When the Headscale API key Headboard uses expires, every poll fails and the
console shows *Headscale reconnecting*. Headboard raises a notification 14 and 7 days before
(important), and 3 and 1 days before and once after it has expired (critical), each at most once per
key: what was raised is kept in Headboard's database, so a restart neither repeats nor skips one,
and a new key starts a fresh schedule. The *Keys* page says how many admins get these by e-mail and
can send a test message, which creates no notification.

**What raises a notification.** Only changes and conditions, never reads. An admin is not e-mailed
about their own action (it arrives already read) unless it is critical; that includes their own
sign-in from a new address. Saving something without changing it raises nothing. Notifications are
for owners and admins only: anyone else gets 403 from the notification routes. *Merge* is how long repeats
land on the same notification; *until resolved* means it stays open, counting repeats, until the
condition clears. Every kind also has an hourly cap: beyond it, further events of that kind collect
on one in-app-only *More of: …* notification.

Each row below has its own e-mail switch on the *Account* page.

| Kind | Severity | Trigger | Merge / repeat e-mail | Cap / h |
| --- | --- | --- | --- | --- |
| `auth.failed_logins` | critical | 5 failed sign-ins within 10 min from one address or for one account; its count is the number of attempts | 1 h, e-mailed again hourly | 10 |
| `auth.sudo_locked` | critical | Sudo locked after repeated wrong PINs | 1 h, e-mailed again hourly | 10 |
| `auth.passkey_clone` | critical | A passkey sign-in refused because its signature counter went backwards (a copied key) | 1 h, e-mailed again hourly | 10 |
| `auth.passkey_changed` | important | An owner or admin added or removed a passkey on their own account, or an admin removed every passkey of an account | 10 min | 20 |
| `auth.new_source` | important | Active owner/admin signs in from an address not seen for them (the first one is learnt silently; last 20 kept) | until resolved | 10 |
| `account.pending` | important | An account signs in and waits for approval; resolved when its access is set | until resolved | 10 |
| `account.changed` | important | Role changed (*New admin* when promoted), access set, or Headscale-user link changed | 10 min | 20 |
| `apikey.changed` | important | Headscale API key created, expired or deleted | 10 min | 20 |
| `preauthkey.changed` | important | Pre-auth key created or expired, or all active ones revoked | 10 min | 20 |
| `policy.saved` | important | Access policy saved (who, never the content) | 10 min | 10 |
| `policy.broken` | critical | The live policy does not compile | until resolved, e-mailed again daily | 5 |
| `policy.tests_failing` | critical | Policy `tests`/`sshTests` fail against the live tailnet (checked once per policy version) | until resolved, e-mailed again daily | 5 |
| `device.changed` | info | Device deleted or reassigned | 10 min | 20 |
| `routes.pending` | important | Device advertises subnet routes or an exit node that are not approved | until resolved | 20 |
| `headscale.down` | critical | Headboard's polls of Headscale fail for 5 min. The title names the cause: Headscale rejected Headboard's API key (401/403; links to *Keys*), unreachable, or failing | until resolved, e-mailed again every 6 h | 5 |
| `headscale.recovered` | info | Headscale reachable again after a `headscale.down` | 10 min | 5 |
| `headscale.version` | important | Headscale's version differs from the one Headboard was built for (startup check) | until resolved | 5 |
| `node.expiring` | important | A device's node key expires within 7 days | until resolved | 20 |
| `node.offline` | important (or info) | A device **marked important** offline for 30 min (configurable); each episode is listed, but one device is e-mailed at most once per 6 h. Nothing is raised for a device nobody marked, tagged or not | until resolved | 20 |
| `preauthkey.expiring` | info | Pre-auth key expires within 3 days, or expired in the last day (used single-use keys skipped; checked hourly) | until resolved | 20 |
| `database.size` | info | Headboard's database and its WAL above 512 MB (checked hourly) | until resolved | 2 |
| `apikey.expiry` | important / critical | Headscale API key expiry schedule, above | until resolved | 20 |
| `mail.failing` | important | Three e-mail failures in a row; in-app only | until resolved | 5 |

Failed-sign-in counts and which conditions were already raised are kept in memory: a restart starts
the counts again and counts a condition that is still true once more on its open notification.
Devices waiting to register are not visible to Headboard, so only pending accounts are reported.

| Variable | Default | Notes |
| --- | --- | --- |
| `HEADBOARD_SMTP_HOST` | — | SMTP relay. Unset means notifications are in-app only |
| `HEADBOARD_SMTP_PORT` | `587` (`465` with `implicit`) | |
| `HEADBOARD_SMTP_TLS` | `starttls` | `starttls` (required, not opportunistic) or `implicit` |
| `HEADBOARD_SMTP_USERNAME` / `HEADBOARD_SMTP_PASSWORD` | — | Optional AUTH PLAIN. The password is read from the environment only and never logged |
| `HEADBOARD_SMTP_FROM` | — | Required with a host, e.g. `Headboard <headboard@example.com>` |
| `HEADBOARD_KEY_REMINDER_ALL_KEYS` | `false` | Also watch API keys other than Headboard's own. Also on the Settings page |
| `HEADBOARD_KEY_REMINDER_INTERVAL` | `1h` | How often the keys are checked (1m–24h). Also on the Settings page |
| `HEADBOARD_SERVER_OFFLINE_AFTER` | `30m` | How long a device marked important is offline before *Device is offline* is raised; at least `5m` |
| `HEADBOARD_SERVER_OFFLINE_MAIL_COOLDOWN` | `6h` | A device that goes offline again within this long of its last e-mail is listed in-app only; `0` e-mails every episode. Survives a restart |
| `HEADBOARD_SERVER_OFFLINE_SEVERITY` | `important` | `important` or `info`. Info is not e-mailed unless an admin turned on info e-mail, so a real outage is then in-app only too. Also on the Settings page |

Mark a device important on its page (**More → Mark as important**); only marked devices are watched,
and they carry a star in the device list. A marked laptop that sleeps goes offline many times a day:
raise the threshold, keep the cooldown, or set the severity to info. A bad value in these three logs a warning and uses the default;
it never stops Headboard.

### Adding an identity provider

Password sign-in keeps working after this; the two sit side by side on the login screen.

Register `<HEADBOARD_PUBLIC_URL>/auth/callback` as a redirect URI, then set `OIDC_ISSUER`,
`OIDC_CLIENT_ID` and `OIDC_CLIENT_SECRET`.

**Use the same issuer as Headscale.** Headboard matches an account to its Headscale user on
`(iss, sub)` — the pair Headscale stores as `provider_identifier`. Different issuers on the two
sides means no automatic match, and every account has to be linked by hand under *People*.

With **Authentik** that is easy to get wrong, because its issuer is per-provider by default and
shaped `https://authentik.example.com/application/o/<app-slug>/`. Two applications — one for
Headscale, one for Headboard — are two different issuers. Either point both at one provider (a
provider accepts several redirect URIs), or set both providers to the same *issuer mode* and
*subject mode*. Check those names against your Authentik version; they have moved between releases.

> **Pick `OIDC_ISSUER` once and do not change it.** An account is identified by issuer + subject,
> not by email, so changing the issuer URL signs everyone in as a *new* member account — owner
> included. The old rows remain but can no longer be reached. Recovery is
> `HEADBOARD_ADMIN_RESET=1`, which is exactly why the local owner exists.

> **A CLI-seeded Headscale user and an OIDC login are still different users, even with the same
> name.** Headscale matches a login by `provider_identifier`, not by name, and a name created with
> `headscale users create` never has one. If someone's username collides with an existing CLI-seeded
> user, Headscale's own OIDC handler creates a *second* row with that name rather than matching the
> first — Headscale allows this (its uniqueness is on name **and** `provider_identifier` together).
#### Duplicate user names

Two Headscale users sharing a name makes any policy rule written as `name@` ambiguous, and
Headscale refuses to compile the policy until it's resolved. It usually happens when someone was
added by hand in Headboard (or with the CLI) and later signs in through the identity provider,
which creates a second user with the same name.

*People → Headscale users* marks both rows and says what to do. When one of the two came from the
identity provider and the other did not, the hand-made row has **Merge into *name* (OIDC)**. The
dialog lists what happens first; the merge needs the sudo PIN, is written to the audit log as
`user.merge`, and raises a *Users merged* notification. It:

- keeps the identity-provider user and deletes the hand-made one, last;
- removes the old records of devices that already signed in again as the kept user (same machine
  key), then moves Headboard's SSH keys, SSH assignments and the linked Headboard account across.
  If the kept user already has its own account, the other account is unlinked instead;
- refuses, changing nothing, when a device of the hand-made user has not signed in again yet, when
  one of its pre-auth keys can still enrol a device, or when both or neither user came from the
  identity provider. The message says which device or key and what to do.

Headscale (v0.29.3) cannot move a device to another user: a device changes owner only by signing
in again as that user, which leaves its old record behind under the old user. While two users
share a name, *Reassign* in the device drawer cannot help either: Headscale registers a device by
user name only and refuses a name that is not unique. So the device's owner runs
`tailscale up --force-reauth` and signs in with the identity provider, which puts the device on
the identity-provider user; then the merge removes the old record. Deleting a user also deletes its pre-auth keys,
so used or expired keys don't block the merge; tagged devices belong to no user and are not
touched. After the delete, Headboard saves the policy again unchanged: Headscale v0.29.3 does not
rebuild its peer lists when a user is deleted, so without this, devices of the kept user could
miss each other until they reconnected. With `policy.mode: file` Headscale refuses every policy
write, so the merge dialog says before anything changes that peer lists cannot be refreshed, and
the merge needs that confirmed (an automatic merge goes ahead and its notification says so). Run
`tailscale down` and `tailscale up` on affected devices, or restart their tailscaled. If the save
fails for another reason, the result and the notification say the same; the raw Headscale error is
only in the server log and the audit entry. If Headscale refuses a step, Headboard stops there, rolls back its own changes, and the
message and audit entry say exactly which old records were already removed.

With `HEADBOARD_AUTO_MERGE_USERS=on` (the default), the background maintenance pass does the same
merge on its own, as actor `system`, but only when the names match (ignoring case), exactly one user
came from the identity provider, **and** both carry the same non-empty e-mail. Every other duplicate
gets an Important *Duplicate user name* notification, once per name, which clears when the names
are unique again. A matching name alone is not enough: the name is the local part of an e-mail, and
two different people can share it — `alice@one.example` and `alice@two.example` are both `alice` —
so merging on the name would hand one person's devices and access to the other.

### Roles

| Role | Can |
| --- | --- |
| `owner` | Everything, including changing roles |
| `admin` | Everything except roles |
| `network-admin` | Devices and the policy, not people or keys |
| `auditor` | Read everything, change nothing |
| `member` | Their own devices |

A member sees only machines they own — probing another device's id returns 404, not 403, so the
tailnet's shape is not leaked by the error.

### Sudo PIN

Owners, admins and network-admins set a six-digit PIN the first time they sign in; Headboard will
not let them do anything else until they have. Dangerous actions — removing devices or users,
changing tags, routes, roles or the policy, keys, SSH access — then ask for the PIN, and stay
unlocked for five minutes. Five wrong PINs lock it for fifteen minutes. Any six digits work except one
digit repeated (000000) and a straight run up or down (123456, 654321). An account that signs in
through an identity provider confirms itself by signing in there again before setting its PIN.

Forgotten PIN: clear it from inside the container, and the person sets a new one at their next
sign-in. If one email has several accounts, the command lists them; pick one with `--id`.

```sh
docker exec <container> headboard reset-pin --email you@example.com
```

Every reset, sign-in, failed sign-in and wrong PIN appears under *Activity*, next to every change
made through Headboard.

### Passkeys

A passkey signs in with a fingerprint, a face or the device PIN instead of the password or the
identity provider. It is a full sign-in method, not a second factor: a passkey with user
verification is already two factors and cannot be phished. Dangerous actions still ask for the sudo
PIN, as after any other sign-in. Every account keeps its password or identity provider, so losing a
passkey never locks anyone out.

People add passkeys on *Account → Security*. Adding or removing one asks for the sudo PIN (roles that
have one), the password (a local member), or a fresh sign-in at the identity provider (other
members); renaming asks nothing. Removing a passkey signs the account out of every other session.
Identity-provider accounts may add passkeys too: if the provider later disables someone, an owner or
admin removes their passkeys with *Remove passkeys* in *People* (it also signs them out everywhere)
and rejects the account. The sign-in screen offers *Sign in with passkey*, and browsers that support
it suggest the passkey in the email field.

**Requirements.** Passkeys belong to the host in `HEADBOARD_PUBLIC_URL`: its host name is the
WebAuthn relying party ID (`headboard.example.com`, also when served under `/manage`) and its
scheme, host and port are the only accepted origin. They need `https://`, or `http://localhost` in
development. Browsers refuse an IP address, so with `http://127.0.0.1:3000` or a LAN address
passkeys are off and the log says why; browse `http://localhost:3000` and set that as the public URL
to try them locally. A setting that cannot carry passkeys only logs a warning and turns them off; it
never stops Headboard. `HEADBOARD_PASSKEYS=off` turns them off anywhere.

**Behind a reverse proxy** nothing more is needed: the browser's origin is compared with
`HEADBOARD_PUBLIC_URL`, not with the request's Host header. `HEADBOARD_TRUSTED_PROXIES` still gives
the real client address for rate limits and *Activity*.

**Changing the public host** makes every existing passkey useless, because a passkey only works for
the host it was made on; passwords and the identity provider keep working, and people add new
passkeys. On a `/manage` deployment that shares its host with Headscale or another app, that app
could also ask the browser for this host's passkeys; give Headboard its own host if that matters.

**Recovery** is the same as for a lost password: sign in with the password or identity provider, or
use `HEADBOARD_ADMIN_RESET`. Passkey sign-ins and failures, additions, renames and removals appear
under *Activity*; a passkey whose signature counter goes backwards is refused as a possible copy.

### Secure admission

New OIDC accounts sign in as **pending** and cannot access Headboard until an owner or admin
approves them in *People*. This includes members: a role grants only the scope of access after the
account itself is admitted. Network admins can manage devices and routes, but cannot approve
people. A pending or rejected account can still sign in, with any method, but sees only an *Access
not approved* screen: every data request is refused until an owner or admin approves it.

Every device must be approved through Headscale's normal registration flow. Start the device
without a pre-auth key, then give its `hskey-authreq-…` request ID to an owner, admin, or
network-admin. They approve or reject that request in *Keys*. Headboard never issues a pre-auth
key.

For an existing deployment, complete this cutover deliberately:

- Set `HEADBOARD_PUBLIC_URL=https://headboard.example.com`; production startup refuses plain HTTP
  so session cookies are always marked Secure.
- Restrict Headscale API keys, CLI access, and database access to break-glass infrastructure
  operators. Direct upstream administration can bypass Headboard's approval workflow.
- In *People*, approve only the identities that should use Headboard.
- In *Keys*, review the high-severity automatic-enrolment warning and use the second confirmation
  to revoke every active legacy pre-auth key. This changes future enrolment only; existing devices
  stay connected.

## What it does

- **Dashboard.** Owners, admins, network admins and auditors land on one page with what is
  waiting on them, device and people counts, important devices that are offline, keys expiring
  within 7 days, and recent activity, plus four charts: devices by state, activity per day for the
  last 14 days, devices per Tailscale version and how long ago each device was seen. Each card
  shows only what the role may see. Members land on their devices.
- **ACL builder.** Rules, groups, tags, hosts, SSH, auto-approvers and tests as forms, plus the raw
  HuJSON. Edits are applied as RFC-6902 patches to the document's syntax tree, so **comments and
  layout outside the field you changed stay byte-identical**. Nothing saves without showing the
  real diff and Headscale's own validation first, and a write is refused if the document changed
  underneath you.
- **Tests.** The policy's `tests` / `sshTests` run on demand, per assertion, against the live
  tailnet or a pending change. Worth knowing: Headscale *refuses to store* a policy whose tests
  fail, so a failing assertion is a blocked save, not a warning.
- **Effective rules.** For any device: who can reach it, what it can reach, and which peers it
  sees — computed by Headscale's engine, not an approximation.
- **Simulator.** "Can A reach B on port N", answered against the destination's own filter (so
  `autogroup:self` rules count), with a link to the policy line responsible.
- **The usual admin.** Devices, routes, manual device-registration approval, Headscale API keys, and
  an audit log of every change. Users open into a drawer to rename, delete (refused while they own
  devices), and link or unlink the Headboard account that signs in as them. Creating a user by hand
  is blocked if the name collides with one that already exists.
- **Device tags.** Assign or remove `tag:` values per device, suggested from the policy's own
  `tagOwners`. One-way: Headscale will not let a tagged device go back to having an owner.

Press <kbd>⌘K</kbd> for pages and devices.

## SSH key sync

Headboard can put people's SSH public keys on your servers, including Proxmox
containers behind one subnet-router node, and take them off again.

1. **Keys**: People → open a person → *SSH keys*. Paste a public key and a label.
   Keys belong to a Headscale user, and only owners and admins manage them.
2. **Servers**: any single-IP entry in Access control → *Hosts* (for example
   `app-1` → `192.0.2.10`).
3. **Agent**: SSH access → *Agents* → *Add agent*. Paste the one-line command it
   shows, as root, on the Proxmox host (it reaches every container through `pct`)
   or on a plain server (it manages only that machine). Headboard must be reached
   over **https**; the installer and agent refuse plain http.
4. **Approve**: once the agent reports a container whose IP matches a host, the
   server card offers *Approve*. Nothing is written before an admin approves it.
5. **Assign**: add a unix user row (`deploy`, `sysadmin`…) and pick people. Every
   key of each person is written to that user's `authorized_keys` within about a
   minute. Removing them clears it the same way.

Only a marked block is managed; keys you added by hand outside it are left
alone:

```
# BEGIN headboard (managed — do not edit)
ssh-ed25519 AAAA… alice laptop
# END headboard
```

Things to know:

- The agent never creates unix accounts; the user must already exist.
- File work inside a target runs as that unix user (`setpriv`, or `su` where
  `setpriv` is missing), never as root.
- If a host's IP changes in the policy, or a container's hostname or address no
  longer matches what was approved, the server is **suspended**: nothing is
  written or cleared until it is approved again.
- To retire an agent, unbind its servers and wait for *Clearing* to finish, then
  revoke it. A forced revoke leaves keys behind and shows the commands to remove
  them by hand.
- The agent sleeps while nothing changes. It holds one request open to
  Headboard and is answered the moment a key, person or host of its own
  changes, so a removal reaches the server in about a second. While idle it
  runs nothing on the host: no `pct` calls and no reports. It looks at
  everything again once an hour, and while someone has *SSH access* open, so a
  new container still turns up for approval.
- The service runs with resource limits (`Nice`, `CPUQuota=50%`,
  `MemoryMax=512M`, low-priority I/O), so it cannot compete with the host's own
  work.
- `headboard-agent status` (as root) prints the version, the Headboard it talks
  to, when it last got an answer, when it last checked keys and the last error.
- To limit what Headboard can reach on one host, add
  `allow_users=deploy,sysadmin` to `/etc/headboard-agent/config` and restart the
  service. The agent then writes keys only for those unix users and refuses
  every other, whatever Headboard asks. Keys already written for a user you
  leave out stay until that row is removed in Headboard.
- A row shows how many keys an account holds that Headboard did not write.
  Headboard never removes those.
- An agent that is behind is marked on *SSH access* › *Agents*.
  `headboard-agent update` (as root, on the host) fetches the agent from the
  Headboard it is configured for, refreshes the service unit and restarts the
  service.
- *Update agent* in the agent's menu does the same from Headboard, but only
  where the host allows it: add `remote_update=yes` to
  `/etc/headboard-agent/config` and restart the service. It is off by default
  because the agent is not signed: with it on, whoever controls Headboard can
  run code as root on that host. It stays off while `allow_users` is set.
- `headboard-agent uninstall` first removes every key block it wrote and has
  Headboard delete the agent, then removes the binary, its token and the
  service. If a block cannot be removed (a stopped container, say) it stops and
  changes nothing; `--force` removes the agent anyway and leaves the keys for
  Headboard's revoke cleanup.
- IPv4 servers and LXC containers only for now. VMs, which would need the guest
  agent, are not supported.

## Develop

The UI is embedded into the binary at compile time, so a source build needs the UI built first:

```sh
cd ui && pnpm install && pnpm build && cd ..
go build ./cmd/headboard
go test ./...
```

Toolchain versions are pinned in `.tool-versions`; run through `mise exec --`.

### Testing from a clean machine

Go, Node and pnpm do not need to be on `PATH`: [mise](https://mise.jdx.dev) installs the pinned
versions and `mise exec --` runs a command with them.

```sh
mise install                                   # once: the versions in .tool-versions
mise exec -- go test -race ./... && mise exec -- go vet ./...
mise exec -- gofmt -l internal cmd             # prints nothing when formatted
cd ui && mise exec -- pnpm install
mise exec -- pnpm vitest run && mise exec -- pnpm lint && mise exec -- pnpm build   # build runs tsc -b
cd .. && mise exec -- go build -o /tmp/headboard ./cmd/headboard   # embeds the fresh ui/dist
```

### A Headscale to develop against

Don't point the dev loop at a real tailnet — a Headscale API key is all-access,
with no read-only scope. `compose.dev.yaml` runs a throwaway instance instead:

```sh
./dev/up.sh          # start, seed users/nodes/tags/routes/policy, write dev/.env.dev
./dev/mockoidc.sh    # a dev identity provider, in its own terminal
./dev/fixtures.sh    # GET-only capture of /api/v1 responses into internal/hs/testdata/
./dev/down.sh        # destroy it, volume and all
```

`dev/up.sh` seeds three users, five nodes (one tagged, one gateway with an approved subnet route
and exit node) and a deliberately comment-heavy policy with a `tests` block, then prints an API key
into `dev/.env.dev`. That file is gitignored and worthless outside the container. Headboard's own
store is `dev/headboard.db` — delete the file to start over.
`dev/fixtures.sh` refuses to run against anything but loopback, so it cannot be aimed at production
by accident.

[`dev/README.md`](dev/README.md) is the runbook for both loops — verification commands, the
sign-in queue, teardown, and the bootstrap order a *fresh* Headscale volume needs (`up.sh` alone
cannot seed one: it writes the policy before the nodes its `tests` block asserts on).

### Hot reload

Run the two halves separately — `HEADBOARD_DEV=true` makes the Go server proxy unmatched routes to
Vite, keeping one origin in the browser:

```sh
cd ui && pnpm dev                                          # terminal 1, :5173
env $(grep -v '^#' dev/.env.dev | xargs) go run ./cmd/headboard   # terminal 2, :3000
```

API docs are served from the running binary at `/api/docs`.

## Status

All planned milestones are implemented and exercised against a local Headscale v0.29.3, both from
source and from the release container. Not yet run against a production tailnet. See [`.doc/`](.doc/) for the plan and
[`.claude/skills/project-conventions/`](.claude/skills/project-conventions/SKILL.md) for the
gotchas worth reading before changing `internal/`.
