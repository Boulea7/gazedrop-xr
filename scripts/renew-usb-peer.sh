#!/usr/bin/env bash
set -eu -o pipefail

headset=http://127.0.0.1:24998/api/v1/self
registry=http://127.0.0.1:9499/api/v1/peers/announce
pinned_id=''

renew() {
  local card id kind
  card=$(curl -fsS --max-time 5 "$headset" | jq -cse '
    select(length == 1) | .[0] |
    select(type == "object" and (.peer_id | type == "string" and length > 0) and (.device_kind | type == "string")) |
    {peer_id, display_name, device_kind, addresses: ["127.0.0.1"], port: 24998}') || return 1
  id=$(jq -ce '.peer_id' <<<"$card") || return 1
  kind=$(jq -er '.device_kind' <<<"$card") || return 1
  if [[ "$kind" != "pico-space-pro" || ( -n "$pinned_id" && "$id" != "$pinned_id" ) ]]; then
    printf '%s\n' 'The forwarded device changed. Check the selected USB device before restarting.' >&2
    exit 2
  fi
  pinned_id=$id
  curl -fsS --max-time 5 -H 'Content-Type: application/json' --data-binary "$card" "$registry" >/dev/null
}

while true; do
  failures=0
  until renew; do
    failures=$((failures + 1))
    if [[ "$failures" -ge 4 ]]; then
      printf '%s\n' 'Four attempts failed. Check the USB connection and restart the renewal.' >&2
      exit 1
    fi
    sleep 5
  done
  sleep 30
done
