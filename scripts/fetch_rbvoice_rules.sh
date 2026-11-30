#!/bin/bash
# Downloads web/settings/rbvoice-aircraft-rules.json from the rbvoice project,
# where it is maintained. It is not committed here; main/ems.go, icing.go and
# airquality.go load it, so the Go tests and the shipped package need it.
#
#   scripts/fetch_rbvoice_rules.sh          fetch from rbvoice main
#   RBVOICE_REF=<tag|sha> scripts/...       fetch a fixed revision
set -e
cd "$(dirname "$0")/.."

ref="${RBVOICE_REF:-main}"
url="https://raw.githubusercontent.com/xiaprojects/rbvoice/${ref}/rbvoice-aircraft-rules.json"
dest="web/settings/rbvoice-aircraft-rules.json"

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
curl -fsSL --retry 3 -o "$tmp" "$url"
# Refuse an error page or a truncated download.
python3 -c 'import json,sys; json.load(open(sys.argv[1]))' "$tmp"
mv "$tmp" "$dest"
chmod 644 "$dest"
echo "fetched $dest from rbvoice@${ref}"
