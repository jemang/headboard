# Product

<!-- impeccable:product-schema 1 -->

## Platform

web — a single-page React app embedded in the Go binary, installable as a PWA on phones and desktops.

## Users

- **Owners and admins** (primary): run the tailnet. They approve accounts, write policy (grants, hosts, tags, SSH rules, tests), manage keys, and decide who may SSH into which server as which unix user.
- **Network admins** (primary): manage devices, routes, registrations and policy, but not people, keys or SSH access.
- Members and auditors exist as roles but are not the design target: members see only their own devices and what those can reach; auditors read everything and change nothing.

Operators use it at a desk for policy work and from a phone for checks and quick actions: see whether Headscale is up, find a device and copy its IP, approve an account or a route, expire or rename a device, assign SSH access.

## Purpose

Headboard is a control plane for an existing Headscale server. Its difference: effective rules, peer visibility and the reachability simulator are computed by Headscale's own policy engine compiled into Headboard, so what the console shows is what the server enforces. Policy is edited as a form but stored as the operator's own HuJSON, leaving comments and layout outside the changed fields untouched.

## Product truths to preserve

- The Headscale API key never reaches the browser; every action is authorised server-side.
- A policy whose `tests` fail cannot be saved; drafts are staged, previewed, tested, then saved.
- The API key Headboard itself uses cannot be revoked from the UI.
- Pending registrations cannot be listed — Headscale only accepts a pasted `hskey-authreq-…` ID.
- Status is a dot plus a label; colour never carries meaning alone. Technical values render monospace.
- Errors that change who can reach what do not auto-dismiss.

## Voice

Plain, exact, operator-to-operator. Says what will happen before it happens. No marketing tone inside the app.
