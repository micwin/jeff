#!/usr/bin/env bash
# Smokey test: validates Jeff's external Vaultline bridge and completion.

set -euo pipefail

REPO_ROOT=$(cd "$SMOKEY_TEST_ROOT/.." && pwd)

JEFF_BIN="$REPO_ROOT/dist/jeff"
CONFIG_DIR="$SMOKEY_STATE_DIR/jeff-vl-config"
DATA_DIR="$SMOKEY_STATE_DIR/jeff-vl-data"
CACHE_DIR="$SMOKEY_STATE_DIR/jeff-vl-cache"
VAULTLINE_ADDR="127.0.0.1:18428"
VAULTLINE_DIR="$SMOKEY_STATE_DIR/vaultline-daemon"
CODEX_STUB="$SMOKEY_STATE_DIR/jeff-vl-codex-stub"
CODEX_STUB_ARGS_FILE="$SMOKEY_STATE_DIR/jeff-vl-codex-args.log"

export XDG_DATA_HOME="$DATA_DIR"
export XDG_CACHE_HOME="$CACHE_DIR"
export CODEX_STUB_ARGS_FILE

cleanup() {
  if [[ -n "${VAULTLINE_PID:-}" ]]; then
    kill "$VAULTLINE_PID" >/dev/null 2>&1 || true
    wait "$VAULTLINE_PID" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

# Jeff must run the installed Vaultline binary rather than carrying another copy.
installed_version=$(vaultline version)
version_out=$("$JEFF_BIN" vl version)
if [[ "$version_out" != "$installed_version" ]]; then
  printf 'FAIL: Jeff did not use installed Vaultline\n' >&2
  exit 1
fi

echo "ok: jeff vl uses installed Vaultline"

# A missing external binary must fail clearly; removed selection flags must not survive.
if PATH="$SMOKEY_STATE_DIR/no-vaultline" "$JEFF_BIN" vl version >"$SMOKEY_STATE_DIR/missing-vaultline.out" 2>&1; then
  echo "FAIL: Jeff ran Vaultline with no installed binary" >&2
  exit 1
fi
if ! grep -q 'vaultline binary not found in PATH' "$SMOKEY_STATE_DIR/missing-vaultline.out"; then
  echo "FAIL: missing Vaultline error is unclear" >&2
  exit 1
fi
if ! PATH="$SMOKEY_STATE_DIR/no-vaultline" "$JEFF_BIN" --version >/dev/null; then
  echo "FAIL: Jeff itself should start without Vaultline" >&2
  exit 1
fi
if "$JEFF_BIN" vl --use-backpack-version version >"$SMOKEY_STATE_DIR/removed-flag.out" 2>&1; then
  echo "FAIL: removed backpack selection still works" >&2
  exit 1
fi
if ! grep -q 'no longer supported' "$SMOKEY_STATE_DIR/removed-flag.out"; then
  echo "FAIL: removed backpack selection error is unclear" >&2
  exit 1
fi
if "$JEFF_BIN" vl --use-local-version version >"$SMOKEY_STATE_DIR/removed-flag.out" 2>&1; then
  echo "FAIL: removed local selection still works" >&2
  exit 1
fi
if ! grep -q 'no longer supported' "$SMOKEY_STATE_DIR/removed-flag.out"; then
  echo "FAIL: removed local selection error is unclear" >&2
  exit 1
fi

echo "ok: missing Vaultline and removed flags fail clearly"

# Start an isolated normal Vaultline daemon and point Jeff at it.
mkdir -p "$CONFIG_DIR" "$VAULTLINE_DIR/stores"
printf '{ "vaultline": { "addr": "%s" } }\n' "$VAULTLINE_ADDR" >"$CONFIG_DIR/config.json"
vaultline daemon \
  --addr "$VAULTLINE_ADDR" \
  --store-dir "$VAULTLINE_DIR/stores/default" \
  --config-file "$VAULTLINE_DIR/stores.json" &
VAULTLINE_PID=$!
for _ in $(seq 1 50); do
  kill -0 "$VAULTLINE_PID"
  if curl -fsS "http://$VAULTLINE_ADDR/api/v1/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
kill -0 "$VAULTLINE_PID"
curl -fsS "http://$VAULTLINE_ADDR/api/v1/health" >/dev/null

echo "ok: test vaultline daemon is reachable"

# Ask Jeff's completion bridge for top-level Vaultline commands and expect secret support.
top_level=$("$JEFF_BIN" --config "$CONFIG_DIR" __complete vl "" 2>/dev/null)
if ! grep -qx 'secret' <<<"$top_level"; then
  printf 'FAIL: vaultline top-level completion missing secret\n%s\n' "$top_level" >&2
  exit 1
fi

echo "ok: jeff vl forwards top-level completions"

# Ask completion for a nested Vaultline command and expect secret subcommands through the jeff vl prefix.
secret_level=$("$JEFF_BIN" --config "$CONFIG_DIR" __complete vl secret "" 2>/dev/null)
if ! grep -qx 'get' <<<"$secret_level"; then
  printf 'FAIL: vaultline nested completion missing secret get\n%s\n' "$secret_level" >&2
  exit 1
fi

echo "ok: jeff vl forwards nested completions"

# Store and fetch a secret through the external daemon and Jeff's local jeff store.
"$JEFF_BIN" --config "$CONFIG_DIR" vl secret set jeff:smokey-test --value local-value >/dev/null
secret_out=$("$JEFF_BIN" --config "$CONFIG_DIR" vl secret get jeff:smokey-test)
if [[ "$secret_out" != "local-value" ]]; then
  printf 'FAIL: unexpected managed vaultline secret value: %s\n' "$secret_out" >&2
  exit 1
fi

"$JEFF_BIN" --config "$CONFIG_DIR" vl secret set smokey-default-store --value defaulted-value >/dev/null
default_secret_out=$("$JEFF_BIN" --config "$CONFIG_DIR" vl secret get smokey-default-store)
if [[ "$default_secret_out" != "defaulted-value" ]]; then
  printf 'FAIL: unexpected default-store vaultline secret value: %s\n' "$default_secret_out" >&2
  exit 1
fi
"$JEFF_BIN" --config "$CONFIG_DIR" vl secret set --name smokey-name-flag --value named-value >/dev/null
named_secret_out=$("$JEFF_BIN" --config "$CONFIG_DIR" vl secret get --name smokey-name-flag)
if [[ "$named_secret_out" != "named-value" ]]; then
  printf 'FAIL: unexpected --name default-store vaultline secret value: %s\n' "$named_secret_out" >&2
  exit 1
fi

echo "ok: jeff vl stores secrets in the jeff store"

# Jeff keeps the jeff-store passphrase in Jeff config during managed setup.
if ! grep -q '"jeff_store_passphrase"' "$CONFIG_DIR/config.json"; then
  echo "FAIL: Jeff config missing managed Vaultline passphrase" >&2
  exit 1
fi
if grep -q '"passphrase"' "$VAULTLINE_DIR/stores.json"; then
  echo "FAIL: Vaultline store config unexpectedly contains a passphrase before remembered-unseal setup" >&2
  exit 1
fi
test -f "$DATA_DIR/jeff/memcastle/jeff/vaultline/store/secrets/smokey-test.vlx"

echo "ok: jeff vl keeps managed unseal material in Jeff config"

# Chat routes through an isolated lactl fixture while retaining the real test daemon.
export SMOKEY_VAULTLINE_BIN="$(command -v vaultline)"
export LACTL_STUB_SESSION=stub-session
export CODEX_STUB
mkdir -p "$SMOKEY_STATE_DIR/jeff-vl-bin"
cp "$SMOKEY_TEST_ROOT/001-jeff-cli/lactl" "$SMOKEY_STATE_DIR/jeff-vl-bin/lactl"
cp "$SMOKEY_TEST_DIR/vaultline_proxy.sh" "$SMOKEY_STATE_DIR/jeff-vl-bin/vaultline"
chmod +x "$SMOKEY_STATE_DIR/jeff-vl-bin/"*
export PATH="$SMOKEY_STATE_DIR/jeff-vl-bin:$PATH"

# Chat startup must leave Jeff-owned secrets available for the agent session.
cp "$SMOKEY_TEST_DIR/codex_stub.sh" "$CODEX_STUB"
chmod +x "$CODEX_STUB"
"$JEFF_BIN" --config "$CONFIG_DIR" codex init --force stub-session --codex-binary "$CODEX_STUB" >/dev/null
jeff_store_passphrase=$(sed -n 's/.*"jeff_store_passphrase": "\([^"]*\)".*/\1/p' "$CONFIG_DIR/config.json")
"$JEFF_BIN" --config "$CONFIG_DIR" vl store unseal jeff --value "$jeff_store_passphrase" --remember-passphrase >/dev/null
sed -i 's/"jeff_store_passphrase": "[^"]*"/"jeff_store_passphrase": "stale-smokey-passphrase"/' "$CONFIG_DIR/config.json"
curl -fsS -X POST -H 'Content-Type: application/json' -d '{"keep_keys":true}' \
  "http://$VAULTLINE_ADDR/api/v1/stores/jeff/seal" >/dev/null
sealed_state=$(curl -fsS "http://$VAULTLINE_ADDR/api/v1/stores/jeff")
if ! grep -q '"sealed":true' <<<"$sealed_state"; then
  printf 'FAIL: test could not seal the Jeff store\n%s\n' "$sealed_state" >&2
  exit 1
fi
chat_out=$("$JEFF_BIN" --config "$CONFIG_DIR" chat)
if ! grep -q 'jeff sagt tschüß' <<<"$chat_out"; then
  printf 'FAIL: chat did not finish successfully\n%s\n' "$chat_out" >&2
  exit 1
fi
if grep -q 'Enter passphrase' <<<"$chat_out"; then
  printf 'FAIL: chat prompted despite remembered Vaultline unseal material\n%s\n' "$chat_out" >&2
  exit 1
fi
unsealed_state=$(curl -fsS "http://$VAULTLINE_ADDR/api/v1/stores/jeff")
if ! grep -q '"sealed":false' <<<"$unsealed_state"; then
  printf 'FAIL: chat did not unseal the Jeff store\n%s\n' "$unsealed_state" >&2
  exit 1
fi

echo "ok: jeff chat unseals the managed Jeff store before Codex starts"
