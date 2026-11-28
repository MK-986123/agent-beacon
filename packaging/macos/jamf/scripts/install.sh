#!/bin/sh
set -eu

if [ -n "${10:-}" ]; then
  echo "beacon: leave the Splunk token argument empty; use protected settings or inherited fd 3" >&2
  exit 2
fi

BEACON_BIN="${BEACON_BIN:-/opt/beacon/bin/beacon}" \
BEACON_COLLECTOR="${BEACON_COLLECTOR:-/opt/beacon/bin/beacon-otelcol}" \
  /opt/beacon/scripts/install-endpoint.sh "$@"
