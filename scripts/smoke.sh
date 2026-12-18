#!/usr/bin/env bash
# Smoke test against a running API: sign up, read the chart of accounts,
# post a manual journal and read it back through the shape proxy.
set -euo pipefail
API=${API:-http://localhost:8080}
J=$(mktemp)
trap 'rm -f "$J"' EXIT
EMAIL="smoke-$(date +%s)@example.test"
call() { # method path [json]
  curl -sf -c "$J" -b "$J" -X "$1" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' ${3:+-d "$3"} "$API$2"
}
CSRF=$(curl -sf -c "$J" -b "$J" "$API/api/v1/auth/csrf" | python3 -c 'import sys,json;print(json.load(sys.stdin)["csrf_token"])')
BIZ=$(call POST /api/v1/auth/sign-up "{\"email\":\"$EMAIL\",\"password\":\"supersecret123\",\"name\":\"Smoke\",\"business\":{\"name\":\"Toko Smoke\",\"sells\":\"goods\",\"team_size\":\"2-10\",\"revenue_band\":\"<500jt\"}}" | python3 -c 'import sys,json;print(json.load(sys.stdin)["business_id"])')
echo "business $BIZ"
ACCTS=$(call GET /api/v1/businesses/$BIZ/accounts)
CASH=$(echo "$ACCTS" | python3 -c 'import sys,json;print([a["id"] for a in json.load(sys.stdin) if a["code"]=="1-1001"][0])')
CAP=$(echo "$ACCTS" | python3 -c 'import sys,json;print([a["id"] for a in json.load(sys.stdin) if a["code"]=="3-1000"][0])')
echo "accounts: $(echo "$ACCTS" | python3 -c 'import sys,json;print(len(json.load(sys.stdin)))')"
call POST /api/v1/businesses/$BIZ/journals "{\"date\":\"$(date +%F)\",\"memo\":\"Setoran modal\",\"lines\":[{\"account_id\":\"$CASH\",\"debit\":\"25000000\",\"credit\":\"0\"},{\"account_id\":\"$CAP\",\"debit\":\"0\",\"credit\":\"25000000\"}]}" >/dev/null
call GET /api/v1/businesses/$BIZ/accounts | python3 -c 'import sys,json;a=[x for x in json.load(sys.stdin) if x["code"]=="1-1001"][0];print("cash balance", a["balance"]);assert a["balance"] in ("25000000","25000000.00")'
call GET "/api/v1/businesses/$BIZ/shapes/journal_entries?offset=-1" | python3 -c 'import sys,json;rows=json.load(sys.stdin);print("shape rows", len([r for r in rows if "value" in r]))'
for extra in "$@"; do source "$extra"; done
echo "smoke ok"
