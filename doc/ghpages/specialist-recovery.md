# Specialist Backup And Recovery

This procedure preserves and reconstructs Jeff's specialists. It is not a
backup or restore procedure for an entire workstation or every Jeff user file.
The archive contains private transcripts and may contain private repository
files, so transport it only through suitably protected storage.

## Requirements

- A Linux system with [Jeff](https://micwin.github.io/jeff/) installed. Published
  packages are available on the [Jeff downloads page](https://micwin.github.io/jeff/downloads.html).
  From a Jeff source checkout, `scripts/build.sh --install` builds and installs
  the current package.
- The [OpenAI Codex client](https://developers.openai.com/codex/cli/) logged into
  the account that will run the restored specialists.
- A copy of the Memory Castle that includes the Git-ignored private specialist
  archive payload.

Install `lactl` separately and make it available on the user's `PATH`. Jeff uses
it to read specialist policies and request optional continuity briefs. The
launcher migration preserves the existing unmanaged native Codex sessions and
Vaultline bindings; it does not adopt a managed harness or switch engines.

## Refresh The Archive

Run this before changing Codex accounts or handing the specialists to another
Jeff installation:

```bash
jeff specialists archive refresh --briefs
jeff specialists archive status
```

`refresh` records every configured specialist alias, exact historical session
id, lactl policy, local native Codex transcript, continuity brief, and relevant
repository state. `status` must report no errors and no missing transcripts.

Transcript capture supports `.jsonl` and `.jsonl.zst` files under the selected
Codex home's `sessions/` directory. It verifies the session metadata identity,
complete newline-terminated JSON records, decompression errors/checksums, and
the archived plaintext's byte count and SHA-256. It streams history with a
16 MiB record limit and 64 MiB Zstandard decoder window limit; input beyond
these limits fails safely. Source files are read without modification, and a
source observed changing during capture aborts the refresh.

If multiple source files match one session id, every candidate must decode to
identical plaintext bytes. Divergent or corrupt duplicates abort the refresh.
Among equivalent candidates, plain input takes precedence, then lexical path.
Repeated aliases sharing an identity reference one archived transcript.

Refresh stages the complete archive separately, then atomically exchanges its
directory with the published archive on Linux. Missing or invalid captures,
repository errors, failed briefs, or failed publication leave the previous
archive's registry, status, support files, and private payloads intact.
Transcript/capture failures exit with status 2 and identify the cause on stderr;
other filesystem or publication errors can exit with status 1. No partial new
registry is published or old payload pruned on failure. `status` continues to
describe the last successful refresh, so also check the refresh exit status.

Readable specialist rooms and continuity briefs in `codex/specialists/`, and
the Codex skill link, are outside the atomic archive directory. A failed
refresh can leave updated room/brief files or a newly created skill link; the
previous published archive remains intact.

A refresh lock prevents concurrent refreshes. If the process is killed, its
`codex/specialist-archive.refresh.lock` file may remain. Confirm that no refresh
process is running before removing that stale lock and retrying. Atomic
publication requires a Linux filesystem supporting directory exchange; an
unsupported filesystem fails without replacing the old archive.

The generated data is stored below:

```text
$(jeff memcastle path)/codex/specialist-archive/
$(jeff memcastle path)/codex/specialists/
```

The first directory contains metadata, the successor prompt, compressed
transcripts, and repository snapshots. The second contains the readable role
and current-state room for each specialist.

The `specialist-archive/private/` directory is ignored by the Memory Castle Git
repository. Copying, committing, or cloning only tracked Memory Castle files is
therefore not sufficient. Preserve both directories above, including
`specialist-archive/private/`, together with the rest of the Memory Castle.

## Put The Archive Back

Install and initialize Jeff first. Determine the destination instead of
assuming a particular home directory:

```bash
jeff init
jeff memcastle path
```

Restore the saved Memory Castle into the exact directory printed by
`jeff memcastle path`. After copying, these paths must exist:

```text
$(jeff memcastle path)/castle.md
$(jeff memcastle path)/codex/specialist-archive/registry.json
$(jeff memcastle path)/codex/specialist-archive/private/sessions/
$(jeff memcastle path)/codex/specialists/
```

Do not add another `memcastle/` directory level. For example, if
`jeff memcastle path` prints `~/.local/share/jeff/memcastle`, `castle.md` must be
directly below that directory.

Verify the separately installed launcher with `lactl version`.

The active lactl configuration normally lives at
`${XDG_CONFIG_HOME:-$HOME/.config}/lactl/sessions.toml`; it is not the source of
truth for this recovery. `--session-config PATH` overrides the archive's
configuration choice; otherwise `CODEX_CTL_CONFIG` is honored. If neither
selects a file and the new default path is absent, lactl's existing
`codex-ctl/sessions.toml` compatibility path is used. There is no
`LACTL_CONFIG` override.

The archive parses TOML structurally, including quoted, unquoted, and inline
alias tables, multiline lists, and quoted short alias names. Disabled aliases
are included. `registry.json` stores recognized configuration `defaults` and
each alias's `configured_policy` separately from the launcher's `policy`.
The latter normally comes from `lactl show-policy` and is marked
`policy_source: "lactl"`.

When configuration proves that an alias is disabled or restricted to another
caller role and lactl refuses policy inspection with exit status 2, the archive
records recognized configuration fields with `policy_source: "configuration"`
and a `policy_error` diagnostic. This is a recovery snapshot, not an assurance
that the alias can run. Such fallbacks are excluded from brief requests.
Unexpected launcher failures and malformed TOML/types abort the refresh.

Stored configuration fields include session key references, directories,
sandbox, approval, caller/delegation/exec policy, and provider references.
Unknown configuration fields and MCP/authentication tables are not copied
into the tracked registry. Keep any additional private configuration backups
separate. Session bindings are read with standalone
`vaultline secret get <session-key>`, matching lactl's routing rather than
Jeff's optional configured daemon address; binding values are never included
in error diagnostics.

## Restore Repositories

Read:

```text
$(jeff memcastle path)/codex/specialist-archive/repositories.json
```

- When `remote_reproducible` is true, clone `remote` into `root` and check out
  the exact `head` commit. The commit is authoritative.
- When `snapshot` is present, create the recorded `root` and extract the named
  archive from `specialist-archive/private/` into it. A snapshot contains
  tracked and untracked non-ignored files, but no `.git` history or ignored
  build output.
- Restore separately listed initialized submodules by the same rules.

If the new machine uses another home or project root, adapt `root`, `cd`, and
`add_dirs` paths during reconstruction. Never extract a snapshot over unrelated
files.

## Recover The Specialists

First verify that the archive itself is readable:

```bash
jeff specialists archive status
jeff specialists archive successor
```

Give the printed successor prompt to the new primary Jeff session. It directs
the agent to the archived registry, specialist rooms, repository records, and
offline transcript search. The successor reconstructs
`~/.config/lactl/sessions.toml`, restores the required session bindings,
and checks each specialist without silently replacing historical identities.

When the same Codex account is still in use and the historical session is
available, preserve its archived id and resume it. Test each reconstructed
alias with:

```bash
lactl show-policy <alias>
lactl open <alias>
```

A different Codex account may not be allowed to resume those historical
sessions. The archive cannot bypass that account boundary. In this case, the
successor uses roles, continuity briefs, transcripts, and repository state to
create separately identified replacement specialists. Historical session ids
remain archived as identity records.

## Verify The Result

```bash
jeff specialists archive status
jeff specialists list
jeff specialists archive search --alias <alias> '<known phrase>'
lactl show-policy <alias>
```

Confirm that the archive reports no errors or missing transcripts, expected
aliases are present, a known archived fact can be found, recorded working
directories exist, and a non-destructive call to every critical specialist
succeeds. Run a new `refresh --briefs` after reconstruction works and the
required transcript sources are available without conflicting duplicates.
