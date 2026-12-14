#!/usr/bin/env bash
# Smokey test: validates portable specialist continuity archives without production data.

set -euo pipefail

REPO_ROOT=$(cd "$SMOKEY_TEST_ROOT/.." && pwd)
JEFF_BIN="$REPO_ROOT/dist/jeff"
CONFIG_DIR="$SMOKEY_STATE_DIR/archive-config"
DATA_DIR="$SMOKEY_STATE_DIR/archive-data"
CODEX_DIR="$SMOKEY_STATE_DIR/archive-codex-home"
BIN_DIR="$SMOKEY_STATE_DIR/archive-bin"
BRIEF_LOG="$SMOKEY_STATE_DIR/archive-briefs.log"
REMOTE_DIR="$SMOKEY_STATE_DIR/remote.git"
CLEAN_REPO="$SMOKEY_STATE_DIR/clean-repo"
DIRTY_REPO="$SMOKEY_STATE_DIR/dirty-repo"

# Test-local tools emulate lactl and Vaultline without touching personal services.
mkdir -p "$BIN_DIR" "$CODEX_DIR/sessions/2026/01/01" "$CONFIG_DIR" "$DATA_DIR/jeff/memcastle/codex/tools"
cp "$SMOKEY_TEST_DIR/fixtures/lactl" "$BIN_DIR/lactl"
cp "$SMOKEY_TEST_DIR/fixtures/vaultline" "$BIN_DIR/vaultline"
chmod +x "$BIN_DIR/lactl" "$BIN_DIR/vaultline"
export PATH="$BIN_DIR:$PATH"
export XDG_CONFIG_HOME="$SMOKEY_STATE_DIR/xdg-config"
export XDG_DATA_HOME="$DATA_DIR"
export XDG_CACHE_HOME="$SMOKEY_STATE_DIR/archive-cache"
export CODEX_HOME="$CODEX_DIR"
export ARCHIVE_CLEAN_REPO="$CLEAN_REPO"
export ARCHIVE_DIRTY_REPO="$DIRTY_REPO"
export ARCHIVE_BRIEF_LOG="$BRIEF_LOG"
export ARCHIVE_CONFIG_LOG="$SMOKEY_STATE_DIR/archive-config-calls.log"
unset CODEX_CTL_CONFIG

# A clean pushed repository should be referenced; a dirty repository needs one flat snapshot.
git init --bare "$REMOTE_DIR" >/dev/null
git clone "$REMOTE_DIR" "$CLEAN_REPO" >/dev/null 2>&1
git -C "$CLEAN_REPO" config user.name Smokey
git -C "$CLEAN_REPO" config user.email smokey@example.invalid
cp "$SMOKEY_TEST_DIR/fixtures/clean.txt" "$CLEAN_REPO/clean.txt"
git -C "$CLEAN_REPO" add clean.txt
git -C "$CLEAN_REPO" commit -m 'test: clean fixture' >/dev/null
git -C "$CLEAN_REPO" push -u origin HEAD >/dev/null 2>&1
git clone "$CLEAN_REPO" "$DIRTY_REPO" >/dev/null 2>&1
cp "$SMOKEY_TEST_DIR/fixtures/dirty.txt" "$DIRTY_REPO/dirty.txt"

# Two aliases share one session while a third session proves independent transcript handling.
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" \
  "$CODEX_DIR/sessions/2026/01/01/rollout-test-11111111-1111-1111-1111-111111111111.jsonl"
cp "$SMOKEY_TEST_DIR/fixtures/session-dirty.jsonl.zst" \
  "$CODEX_DIR/sessions/2026/01/01/rollout-test-22222222-2222-2222-2222-222222222222.jsonl.zst"

# Refresh must deduplicate sessions and repositories while preserving dirty state privately.
refresh_out=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR")
[[ "$refresh_out" == *"Archived 4 specialist(s), 2 session(s), 2 repository state(s)."* ]]
ARCHIVE_ROOT="$DATA_DIR/jeff/memcastle/codex/specialist-archive"
jq -e '.specialists | length == 4' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e 'length == 2' "$ARCHIVE_ROOT/repositories.json" >/dev/null
[[ $(find "$ARCHIVE_ROOT/private/sessions" -name '*.jsonl.gz' | wc -l) -eq 2 ]]
[[ $(find "$ARCHIVE_ROOT/private/repositories" -name '*.tar.gz' | wc -l) -eq 1 ]]
grep -q '^\*$' "$ARCHIVE_ROOT/private/.gitignore"
echo "ok: refresh deduplicates specialist continuity data"

# Every shared identity references one verified transcript; compressed input restores exact plaintext.
jq -e '[.specialists[] | select(.session_id == "11111111-1111-1111-1111-111111111111") | .transcript] | unique | length == 1' "$ARCHIVE_ROOT/registry.json" >/dev/null
shared_payload=$(jq -r '.specialists[] | select(.alias == "gov") | .transcript' "$ARCHIVE_ROOT/registry.json")
dirty_payload=$(jq -r '.specialists[] | select(.alias == "dirty") | .transcript' "$ARCHIVE_ROOT/registry.json")
gzip -dc "$ARCHIVE_ROOT/$shared_payload" >"$SMOKEY_STATE_DIR/shared-restored.jsonl"
gzip -dc "$ARCHIVE_ROOT/$dirty_payload" >"$SMOKEY_STATE_DIR/dirty-restored.jsonl"
cmp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" "$SMOKEY_STATE_DIR/shared-restored.jsonl"
cmp "$SMOKEY_TEST_DIR/fixtures/session-dirty.jsonl" "$SMOKEY_STATE_DIR/dirty-restored.jsonl"
echo "ok: plain and zstd transcripts restore byte-equivalent plaintext"

# Offline search defaults to messages and supports aliases, regex, and bounded output.
search_out=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive search --alias gov 'Needle Phrase')
[[ "$search_out" == gov$'\t'*"Needle Phrase"* ]]
regex_out=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive search --regex 'dirty-[0-9]+')
[[ "$regex_out" == dirty$'\t'*"dirty-42"* ]]
echo "ok: archived transcripts are searchable offline"

# Completion exposes archived aliases and valid scopes while treating queries as free text.
alias_completion=$($JEFF_BIN --config "$CONFIG_DIR" __complete specialists archive search --alias g 2>/dev/null)
[[ "$alias_completion" == *"gov"* ]]
scope_completion=$($JEFF_BIN --config "$CONFIG_DIR" __complete specialists archive search --scope m 2>/dev/null)
[[ "$scope_completion" == *"messages"* ]]
query_completion=$($JEFF_BIN --config "$CONFIG_DIR" __complete specialists archive search needle 2>/dev/null)
[[ "$query_completion" == *":4"* ]]
echo "ok: archive completion covers aliases, scopes, and free-text queries"

# Status and successor interfaces expose recovery metadata without reading private payloads.
status_out=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive status)
[[ "$status_out" == *'"sessions": 2'* ]]
successor_out=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive successor)
[[ "$successor_out" == *"Treat every archived session id as historical identity"* ]]
[[ -L "$CODEX_DIR/skills/specialist-archive" ]]
echo "ok: status, successor prompt, and skill link are available"

# Brief refresh calls one representative per session and links shared output to both aliases.
: >"$BRIEF_LOG"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --briefs --codex-home "$CODEX_DIR" >/dev/null
[[ $(wc -l <"$BRIEF_LOG") -eq 2 ]]
[[ -f "$DATA_DIR/jeff/memcastle/codex/specialists/gov/current-state.md" ]]
[[ -f "$DATA_DIR/jeff/memcastle/codex/specialists/gov-copy/current-state.md" ]]
grep -q 'Collected through alias: `gov-copy`' "$DATA_DIR/jeff/memcastle/codex/specialists/gov/current-state.md"
echo "ok: continuity briefs use one exec-capable representative per session"

# Repeating refresh prunes obsolete payloads after a dirty working tree changes.
printf 'changed again\n' >>"$DIRTY_REPO/dirty.txt"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
[[ $(find "$ARCHIVE_ROOT/private/sessions" -name '*.jsonl.gz' | wc -l) -eq 2 ]]
[[ $(find "$ARCHIVE_ROOT/private/repositories" -name '*.tar.gz' | wc -l) -eq 1 ]]
echo "ok: specialist archive refresh is reentrant"

# Compare all published files so a later capture failure cannot replace an earlier valid capture.
archive_manifest() {
  find "$ARCHIVE_ROOT" -type f -print0 | sort -z | xargs -0 sha256sum
}
expect_unchanged_failure() {
  if $JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >"$SMOKEY_STATE_DIR/archive-failure.log" 2>&1; then
    echo "unexpected successful refresh: $1" >&2
    exit 1
  fi
  grep -q 'archive.*\(abort\|retain\|unchanged\)' "$SMOKEY_STATE_DIR/archive-failure.log"
  archive_manifest >"$SMOKEY_STATE_DIR/archive-after-failure.sha256"
  cmp "$SMOKEY_STATE_DIR/archive-before-failure.sha256" "$SMOKEY_STATE_DIR/archive-after-failure.sha256"
}

# Equivalent duplicate sources can use a deterministic preference without losing history.
SESSION_DIR="$CODEX_DIR/sessions/2026/01/01"
SHARED_SOURCE="$SESSION_DIR/rollout-test-11111111-1111-1111-1111-111111111111.jsonl"
DIRTY_SOURCE="$SESSION_DIR/rollout-test-22222222-2222-2222-2222-222222222222.jsonl.zst"
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl.zst" "$SESSION_DIR/aaa-11111111-1111-1111-1111-111111111111.jsonl.zst"
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" "$SESSION_DIR/zzz-11111111-1111-1111-1111-111111111111.jsonl"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
shared_payload=$(jq -r '.specialists[] | select(.alias == "gov") | .transcript' "$ARCHIVE_ROOT/registry.json")
gzip -dc "$ARCHIVE_ROOT/$shared_payload" >"$SMOKEY_STATE_DIR/duplicate-restored.jsonl"
cmp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" "$SMOKEY_STATE_DIR/duplicate-restored.jsonl"
echo "ok: equivalent plain and zstd duplicates retain exact history"

# A divergent plain or compressed candidate aborts instead of silently archiving stale history.
archive_manifest >"$SMOKEY_STATE_DIR/archive-before-failure.sha256"
cp "$SMOKEY_TEST_DIR/fixtures/session-shared-updated.jsonl" "$SESSION_DIR/zzz-11111111-1111-1111-1111-111111111111.jsonl"
expect_unchanged_failure 'divergent plain duplicate'
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" "$SESSION_DIR/zzz-11111111-1111-1111-1111-111111111111.jsonl"
cp "$SMOKEY_TEST_DIR/fixtures/session-shared-updated.jsonl.zst" "$SESSION_DIR/aaa-11111111-1111-1111-1111-111111111111.jsonl.zst"
expect_unchanged_failure 'divergent compressed duplicate'
echo "ok: divergent duplicate candidates retain the published archive"

# A successful compressed-only refresh is equivalent to the original plain transcript.
rm "$SHARED_SOURCE" "$SESSION_DIR/zzz-11111111-1111-1111-1111-111111111111.jsonl"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
shared_payload=$(jq -r '.specialists[] | select(.alias == "gov") | .transcript' "$ARCHIVE_ROOT/registry.json")
gzip -dc "$ARCHIVE_ROOT/$shared_payload" >"$SMOKEY_STATE_DIR/compressed-restored.jsonl"
cmp "$SMOKEY_TEST_DIR/fixtures/session-shared-updated.jsonl" "$SMOKEY_STATE_DIR/compressed-restored.jsonl"
compressed_search=$($JEFF_BIN --config "$CONFIG_DIR" specialists archive search --alias gov 'Updated Needle Phrase')
[[ "$compressed_search" == gov$'\t'*"Updated Needle Phrase"* ]]
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl.zst" "$SESSION_DIR/aaa-11111111-1111-1111-1111-111111111111.jsonl.zst"
archive_manifest >"$SMOKEY_STATE_DIR/archive-before-failure.sha256"
echo "ok: compressed-only capture supports the same restore and offline search"

# Missing sources, truncated zstd, checksum corruption, and malformed JSONL abort without pruning.
rm "$DIRTY_SOURCE"
expect_unchanged_failure 'missing capture'
for bad_fixture in session-truncated.jsonl.zst session-corrupt.jsonl.zst; do
  cp "$SMOKEY_TEST_DIR/fixtures/$bad_fixture" "$DIRTY_SOURCE"
  expect_unchanged_failure "$bad_fixture"
done
cp "$SMOKEY_TEST_DIR/fixtures/session-dirty.jsonl.zst" "$DIRTY_SOURCE"
cp "$SMOKEY_TEST_DIR/fixtures/session-invalid.jsonl" "${DIRTY_SOURCE%.zst}"
expect_unchanged_failure 'malformed JSON record'
cp "$SMOKEY_TEST_DIR/fixtures/session-no-newline.jsonl" "${DIRTY_SOURCE%.zst}"
expect_unchanged_failure 'unterminated final record'

# A mismatched identity in a preferred plain candidate must fail, even with a valid compressed duplicate.
cp "$SMOKEY_TEST_DIR/fixtures/session-shared.jsonl" "${DIRTY_SOURCE%.zst}"
expect_unchanged_failure 'identity mismatch'
rm "${DIRTY_SOURCE%.zst}"
echo "ok: capture failures preserve the previous verified archive byte for byte"

# Failure after successful capture must also retain published metadata and payloads.
export ARCHIVE_FAIL_BRIEF=1
if $JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --briefs --codex-home "$CODEX_DIR" >"$SMOKEY_STATE_DIR/archive-failure.log" 2>&1; then
  echo 'unexpected successful refresh after brief failure' >&2
  exit 1
fi
unset ARCHIVE_FAIL_BRIEF
archive_manifest >"$SMOKEY_STATE_DIR/archive-after-failure.sha256"
cmp "$SMOKEY_STATE_DIR/archive-before-failure.sha256" "$SMOKEY_STATE_DIR/archive-after-failure.sha256"
echo "ok: later-stage failure retains previous payloads"

# Preserve custom archive support files while refreshing launcher config metadata.
cp "$SMOKEY_TEST_DIR/fixtures/clean.txt" "$ARCHIVE_ROOT/recovery-note.txt"
cp "$SMOKEY_TEST_DIR/fixtures/clean.txt" "$ARCHIVE_ROOT/private/recovery-note.txt"
mkdir -p "$XDG_CONFIG_HOME/lactl" "$XDG_CONFIG_HOME/codex-ctl"
cp "$SMOKEY_TEST_DIR/fixtures/sessions-new.toml" "$XDG_CONFIG_HOME/lactl/sessions.toml"
cp "$SMOKEY_TEST_DIR/fixtures/sessions-legacy.toml" "$XDG_CONFIG_HOME/codex-ctl/sessions.toml"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
jq -e '.short_aliases.new_config == "gov" and (.short_aliases | length == 1)' "$ARCHIVE_ROOT/registry.json" >/dev/null
cmp "$SMOKEY_TEST_DIR/fixtures/clean.txt" "$ARCHIVE_ROOT/recovery-note.txt"
cmp "$SMOKEY_TEST_DIR/fixtures/clean.txt" "$ARCHIVE_ROOT/private/recovery-note.txt"

# Only an absent new config permits lactl's legacy-directory fallback.
rm "$XDG_CONFIG_HOME/lactl/sessions.toml"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
jq -e '.short_aliases.legacy_config == "gov"' "$ARCHIVE_ROOT/registry.json" >/dev/null

# The real environment override and explicit flag apply to policies and brief collection.
cp "$SMOKEY_TEST_DIR/fixtures/sessions-env.toml" "$CONFIG_DIR/override.toml"
cp "$SMOKEY_TEST_DIR/fixtures/sessions-explicit.toml" "$CONFIG_DIR/explicit.toml"
export CODEX_CTL_CONFIG="$CONFIG_DIR/override.toml"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --codex-home "$CODEX_DIR" >/dev/null
jq -e '.short_aliases.env_config == "gov"' "$ARCHIVE_ROOT/registry.json" >/dev/null
: >"$ARCHIVE_CONFIG_LOG"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --briefs --session-config "$CONFIG_DIR/explicit.toml" --codex-home "$CODEX_DIR" >/dev/null
jq -e '.short_aliases.explicit_config == "gov"' "$ARCHIVE_ROOT/registry.json" >/dev/null
[[ $(wc -l <"$ARCHIVE_CONFIG_LOG") -eq 7 ]]
[[ $(sort -u "$ARCHIVE_CONFIG_LOG") == "$CONFIG_DIR/explicit.toml" ]]
unset CODEX_CTL_CONFIG
echo "ok: lactl config precedence and custom public/private support metadata are preserved"

# Structured TOML parsing includes inline, quoted, unquoted, disabled, and restricted aliases.
export CODEX_CTL_CALLER_ROLE=human
cp "$SMOKEY_TEST_DIR/fixtures/sessions-mixed.toml" "$CONFIG_DIR/mixed.toml"
$JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --session-config "$CONFIG_DIR/mixed.toml" --codex-home "$CODEX_DIR" >/dev/null
jq -e '.specialists | map(.alias) == ["disabled", "inline", "quoted.name", "restricted", "unquoted"]' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '.short_aliases == {"q.alias": "quoted.name", "short": "unquoted"}' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '.defaults.add_dirs == ["/archive fixture/default one", "/archive fixture/default two"] and .defaults.exec.enabled == true' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '.specialists[] | select(.alias == "quoted.name") | .policy.description == "Runtime policy authority" and .policy_source == "lactl" and .configured_policy.description == "Configured description differs from runtime authority"' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '.specialists[] | select(.alias == "unquoted") | .configured_policy.add_dirs == ["/archive fixture/alias one", "/archive fixture/alias two"] and .configured_policy.exec.enabled == false and .policy.add_dirs == ["/archive fixture/runtime"]' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '[.specialists[] | select(.alias == "inline" or .alias == "disabled") | .enabled == false and .policy_source == "configuration" and (.policy_error | length > 0) and .session_id == "11111111-1111-1111-1111-111111111111"] | all' "$ARCHIVE_ROOT/registry.json" >/dev/null
jq -e '.specialists[] | select(.alias == "restricted") | .enabled == true and .policy_source == "configuration" and .policy.allowed_callers == ["primary"] and .policy.sandbox == "workspace-write" and (.policy_error | length > 0)' "$ARCHIVE_ROOT/registry.json" >/dev/null
! grep -q 'not-for-registry' "$ARCHIVE_ROOT/registry.json"
echo "ok: structured TOML preserves all aliases and recognized raw/runtime policy metadata"

# Parse/type errors and unexpected launcher errors fail without publishing a partial policy.
archive_manifest >"$SMOKEY_STATE_DIR/archive-before-failure.sha256"
for invalid_fixture in sessions-malformed.toml sessions-invalid-policy.toml; do
  cp "$SMOKEY_TEST_DIR/fixtures/$invalid_fixture" "$CONFIG_DIR/invalid.toml"
  if $JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --session-config "$CONFIG_DIR/invalid.toml" --codex-home "$CODEX_DIR" >"$SMOKEY_STATE_DIR/archive-failure.log" 2>&1; then
    echo "unexpected successful refresh: $invalid_fixture" >&2
    exit 1
  fi
  archive_manifest >"$SMOKEY_STATE_DIR/archive-after-failure.sha256"
  cmp "$SMOKEY_STATE_DIR/archive-before-failure.sha256" "$SMOKEY_STATE_DIR/archive-after-failure.sha256"
done
export ARCHIVE_FAIL_POLICY=unquoted
if $JEFF_BIN --config "$CONFIG_DIR" specialists archive refresh --session-config "$CONFIG_DIR/mixed.toml" --codex-home "$CODEX_DIR" >"$SMOKEY_STATE_DIR/archive-failure.log" 2>&1; then
  echo 'unexpected successful refresh after launcher policy failure' >&2
  exit 1
fi
unset ARCHIVE_FAIL_POLICY
archive_manifest >"$SMOKEY_STATE_DIR/archive-after-failure.sha256"
cmp "$SMOKEY_STATE_DIR/archive-before-failure.sha256" "$SMOKEY_STATE_DIR/archive-after-failure.sha256"
echo "ok: malformed TOML and launcher errors preserve the published archive"
