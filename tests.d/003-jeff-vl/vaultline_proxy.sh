#!/usr/bin/env bash
# Keep launcher identity lookups synthetic and forward other calls to Vaultline.
set -euo pipefail

# This binding belongs to the test launcher, never to a personal store.
if [[ "$*" == 'secret get test:jeff' ]]; then
  printf '%s\n' "$LACTL_STUB_SESSION"
  exit 0
fi
exec "$SMOKEY_VAULTLINE_BIN" "$@"
