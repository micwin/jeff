#!/usr/bin/env bash
# Codex stub for Vaultline/chat startup tests.

set -euo pipefail

if [[ -n "${CODEX_STUB_ARGS_FILE:-}" ]]; then
  printf '%s\n' "$*" >>"$CODEX_STUB_ARGS_FILE"
fi

printf 'OpenAI Codex stub\n'
printf 'user\n'
