# Headboard

A web control plane for [Headscale](https://headscale.net): a modern UI with a real ACL editor, a
login for every user, and a self-service view of each person's own devices.

Runs as one container beside your existing Headscale. No database server needed.

![Headboard dashboard showing the tailnet device inventory](docs/images/headboard-dashboard.png)

![Headboard access-control workbench showing editable policy rules](docs/images/headboard-acl.png)

## Features

- Dashboard for devices, people and keys
- ACL editor with forms, raw HuJSON, diff preview and policy tests
- Effective rules per device and a reachability simulator
- Devices, tags, routes, device approval, API keys, roles and an audit log
- SSH key sync to servers and Proxmox containers
- Sign-in with password, OIDC or passkeys
- Built-in sign-in for Headscale: add a member, they connect their own devices, no separate identity provider

## Requirements

- Headscale **v0.29.8** with `policy.mode: database`
- A Headscale admin API key: `headscale apikeys create --expiration 90d`
- Docker

## Setup

1. Get the files and create the environment file:

   ```sh
   git clone https://github.com/jemang/headboard.git && cd headboard
   cp .env.example .env
   ```

   ```env
   HEADSCALE_URL=https://headscale.example.com
   HEADSCALE_API_KEY=hskey-api-...
   HEADBOARD_PUBLIC_URL=https://headboard.example.com
   HEADBOARD_VERSION=0.5.1
   ```

   `HEADBOARD_PUBLIC_URL` is the address browsers use and must be `https://`. Behind a reverse
   proxy, also set `HEADBOARD_TRUSTED_PROXIES` to the proxy's address.

2. Start it:

   ```sh
   docker compose -p headboard -f compose.release.yaml pull
   docker compose -p headboard -f compose.release.yaml up -d
   ```

3. Sign in as `admin@headboard.local`. The password is printed once in the log on the first start:

   ```sh
   docker compose -p headboard -f compose.release.yaml logs headboard
   ```

More settings are in [`.env.example`](.env.example). The **Help** page in the app covers devices,
routes and the SSH key agent.

## Upgrade

Change `HEADBOARD_VERSION` in `.env` and repeat step 2. Upgrade Headscale and Headboard together.

## Reset a password or PIN

```sh
docker exec <container> headboard reset-password --email admin@headboard.local
docker exec <container> headboard reset-pin --email you@example.com
```

## Develop

```sh
mise install
cd ui && mise exec -- pnpm install && mise exec -- pnpm build && cd ..
mise exec -- go build ./cmd/headboard
mise exec -- go test ./...
```

Use `./dev/up.sh` for a throwaway Headscale, never a real tailnet. See
[`dev/README.md`](dev/README.md).
