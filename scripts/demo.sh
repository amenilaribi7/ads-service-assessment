#!/usr/bin/env bash
# A guided tour of the ads service against a running stack (make up first).
#
#   make demo
#   BASE_URL=http://localhost:<port> ./scripts/demo.sh   # when the API is not on port 8080
#
# It creates a few ads and removes them at the end. It needs curl and nothing else.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8080}"
ALICE=00000000-0000-0000-0000-000000000001
BOB=00000000-0000-0000-0000-000000000002
JUDY=00000000-0000-0000-0000-000000000010 # a user who publishes five ads in a row, for the quota
NOBODY=00000000-0000-0000-0000-000000000077 # a valid UUID the users service does not know

headers=$(mktemp)
body=$(mktemp)

# Every ad the demo creates is remembered as "owner id" and deleted when the script ends, even when it stops on an error, so that a run never leaves anything behind for the next one.
to_remove=()
track() { to_remove+=("$1 $2"); }

cleanup() {
  rm -f "$headers" "$body"
  local i owner id
  for ((i = 0; i < ${#to_remove[@]}; i++)); do
    read -r owner id <<<"${to_remove[$i]}"
    curl -s -o /dev/null -X DELETE "$BASE_URL/ads/$id" -H "Authorization: $owner" || true
  done
}
trap cleanup EXIT

step() { printf '\n\033[1m== %s\033[0m\n' "$1"; }

# call METHOD PATH [curl options...]: prints the request, the status, the header worth seeing and the body.
call() {
  local method=$1 path=$2
  shift 2
  local status
  status=$(curl -s -o "$body" -D "$headers" -w '%{http_code}' -X "$method" "$BASE_URL$path" "$@")
  printf '  %s %s -> %s\n' "$method" "$path" "$status"
  grep -iE '^(location|idempotent-replayed|cache-control|retry-after|ratelimit-[a-z]+):' "$headers" | tr -d '\r' | sed 's/^/      /' || true
  if [ -s "$body" ]; then printf '      %s\n' "$(head -c 400 "$body")"; fi
  LAST_STATUS=$status
}

field() { sed -n "s/.*\"$1\":\([0-9]*\).*/\1/p" "$body" | head -1; }
detail() { sed -n 's/.*"detail":"\([^"]*\)".*/\1/p' "$body"; }
header() { grep -i "^$1:" "$headers" | cut -d: -f2- | tr -d ' \r'; }

# publish_by_hand TITLE: Judy publishes one ad and the outcome is told in one line. Sets LAST_STATUS and LAST_ID.
publish_by_hand() {
  LAST_STATUS=$(curl -s -o "$body" -D "$headers" -w '%{http_code}' -X POST "$BASE_URL/ads" -H "Authorization: $JUDY" \
    -d "{\"title\":\"$1\",\"price_cents\":100,\"photo_url\":\"https://example.com/q.jpg\"}")

  case $LAST_STATUS in
    201)
      LAST_ID=$(field id)
      track "$JUDY" "$LAST_ID"
      printf '  %-18s 201 published (id %s), %s of %s places left\n' "$1" "$LAST_ID" "$(header RateLimit-Remaining)" "$(header RateLimit-Limit)"
      ;;
    429)
      printf '  %-18s 429 REFUSED: %s (Retry-After: %s s)\n' "$1" "$(detail)" "$(header Retry-After)"
      ;;
    *)
      printf '  %-18s unexpected status %s: %s\n' "$1" "$LAST_STATUS" "$(head -c 300 "$body")"
      exit 1
      ;;
  esac
}

if ! curl -s -m 5 -o /dev/null "$BASE_URL/ready"; then
  printf 'Cannot reach the API at %s.\nStart it with `make up`, or set BASE_URL to the address it listens on.\n' "$BASE_URL" >&2
  exit 1
fi

step "The service is up and ready (it checks the database)"
call GET /ready

step "Reads: a page of ads, newest first, each with its owner"
call GET '/ads?limit=2'
cursor=$(sed -n 's/.*"next_cursor":"\([^"]*\)".*/\1/p' "$body")
step "The next page, with the cursor of the first one"
call GET "/ads?limit=2&cursor=$cursor"

step "One ad, same shape as in the list"
call GET /ads/2

step "Create an ad: 201 and the Location of the new ad"
call POST /ads -H "Authorization: $ALICE" -d '{"title":"Demo bike","price_cents":15000,"photo_url":"https://example.com/bike.jpg"}'
created=$(field id)
track "$ALICE" "$created"

step "Errors say what is wrong: a negative price and a bad photo URL, both at once"
call POST /ads -H "Authorization: $ALICE" -d '{"title":"x","price_cents":-5,"photo_url":"javascript:alert(1)"}'
step "A header that is not a user id"
call POST /ads -H "Authorization: alice" -d '{}'
step "A user the users service does not know cannot publish"
call POST /ads -H "Authorization: $NOBODY" -d '{"title":"x","price_cents":1,"photo_url":"https://example.com/x.jpg"}'
step "A body over 1 MiB is refused before it is read into memory"
{
  printf '{"title":"'
  head -c 1100000 /dev/zero | tr '\0' a
  printf '","price_cents":1,"photo_url":"https://example.com/x.jpg"}'
} >"$body.big"
call POST /ads -H "Authorization: $ALICE" --data-binary "@$body.big"
rm -f "$body.big"

step "Delete: only the owner can"
call DELETE "/ads/$created" -H "Authorization: $BOB"
call DELETE "/ads/$created" -H "Authorization: $ALICE"
call DELETE "/ads/$created" -H "Authorization: $ALICE"

step "Import: one transaction, so all the ads or none"
batch='{"ads":[{"title":"Demo desk","price_cents":4000,"photo_url":"https://example.com/d.jpg"},{"title":"Demo lamp","price_cents":900,"photo_url":"https://example.com/l.jpg"}]}'
key="demo-$(date +%s)"
call POST /ads/import -H "Authorization: $ALICE" -H "Idempotency-Key: $key" -d "$batch"
for id in $(sed -n 's/.*"ids":\[\([0-9,]*\)\].*/\1/p' "$body" | tr ',' ' '); do track "$ALICE" "$id"; done

step "The same import sent again (a retry after a lost response) creates nothing and returns the same ids"
call POST /ads/import -H "Authorization: $ALICE" -H "Idempotency-Key: $key" -d "$batch"
step "The same key for other ads is a mistake of the caller"
call POST /ads/import -H "Authorization: $ALICE" -H "Idempotency-Key: $key" -d '{"ads":[{"title":"Other","price_cents":1,"photo_url":"https://example.com/o.jpg"}]}'
step "One invalid ad among two: both are refused, with the position of the bad one"
call POST /ads/import -H "Authorization: $ALICE" -d '{"ads":[{"title":"Atomic ok","price_cents":1,"photo_url":"https://example.com/o.jpg"},{"title":"Atomic bad","price_cents":-1,"photo_url":"https://example.com/o.jpg"}]}'
step "Nothing was stored, not even the valid ad"
call GET "/ads?user_id=$ALICE&title=Atomic"

step "The quota: Judy publishes ads by hand up to the limit of the service (5 in 24 hours by default). The next one is refused"
publish_by_hand "Judy's ad 1"
if [ "$LAST_STATUS" = 429 ]; then
  printf '\n  Judy has already used her quota of ads published by hand, from an earlier run that did not clean up.\n  Wait for the ads to leave the window, or delete them, then run the demo again.\n' >&2
  exit 1
fi
first_ad=$LAST_ID
quota_limit=$(header RateLimit-Limit) # the service says its own limit, so the demo follows its configuration
for ((n = 2; n <= quota_limit + 1; n++)); do publish_by_hand "Judy's ad $n"; done

step "At the limit an import still works: it is a separate process, and its ads do not count"
call POST /ads/import -H "Authorization: $JUDY" -d '{"ads":[{"title":"Demo quota import","price_cents":100,"photo_url":"https://example.com/q.jpg"}]}'
for id in $(sed -n 's/.*"ids":\[\([0-9,]*\)\].*/\1/p' "$body" | tr ',' ' '); do track "$JUDY" "$id"; done

step "Deleting an ad gives its place back: Judy can publish again"
call DELETE "/ads/$first_ad" -H "Authorization: $JUDY"
publish_by_hand "Judy's new ad"

printf '\nDone: the ads of this demo are deleted. The measured performance and every decision are in docs/DECISIONS.md.\n'
