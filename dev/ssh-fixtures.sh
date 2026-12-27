#!/usr/bin/env bash
#
# Add single-IP hosts to the dev Headscale policy so SSH access has servers to
# list. Dev container only; hosts already in the policy are left alone.
#
#   ./dev/ssh-fixtures.sh

set -euo pipefail

CONTAINER=headboard-headscale-dev-1

if ! docker inspect "$CONTAINER" >/dev/null 2>&1; then
  echo "no $CONTAINER — run ./dev/up.sh first" >&2
  exit 1
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

docker exec "$CONTAINER" headscale policy get >"$tmp/before.hujson"

python3 - "$tmp/before.hujson" "$tmp/after.hujson" <<'PY'
import re, sys

src, dst = sys.argv[1], sys.argv[2]
policy = open(src).read()
hosts = {
    "billing-prod": "100.64.0.19", "booking-1": "198.51.100.150", "booking-2": "198.51.100.151",
    "booking-3": "198.51.100.130", "booking-4": "198.51.100.131", "booking-5": "198.51.100.132",
    "booking-6": "198.51.100.133", "booking-staging": "198.51.100.140", "pay-api": "203.0.113.20",
    "pay-web": "203.0.113.21", "pay-worker": "203.0.113.22", "pay-db": "203.0.113.30",
    "grafana": "203.0.113.40", "portal": "192.0.2.10", "legacy-ftp": "100.64.0.44", "backup-1": "100.64.0.51",
}
m = re.search(r'"hosts"\s*:\s*\{\n', policy)
if not m:
    sys.exit("policy has no hosts block")
add = "".join(f'    "{k}": "{v}/32",\n' for k, v in hosts.items() if f'"{k}"' not in policy)
open(dst, "w").write(policy[: m.end()] + add + policy[m.end():])
print(f"adding {add.count(chr(10))} hosts")
PY

docker cp "$tmp/after.hujson" "$CONTAINER:/tmp/ssh-fixtures.hujson"
docker exec "$CONTAINER" headscale policy set -f /tmp/ssh-fixtures.hujson
