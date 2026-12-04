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
    "berapay-prod": "100.64.0.19", "etempahan-mdbera": "11.0.0.150", "etempahan-mdp": "11.0.0.151",
    "etempahan-mdr": "11.0.0.130", "etempahan-mpkj": "11.0.0.131", "etempahan-mbsa": "11.0.0.132",
    "etempahan-mpsepang": "11.0.0.133", "etempahan-staging": "11.0.0.140", "ebayar-api": "11.0.1.20",
    "ebayar-web": "11.0.1.21", "ebayar-worker": "11.0.1.22", "ebayar-db": "11.0.1.30",
    "grafana": "11.0.1.40", "mais-sppp": "11.0.2.10", "legacy-ftp": "100.64.0.44", "kl-backup": "100.64.0.51",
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
