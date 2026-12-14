---
layout: home
title: Jeff – Your Friendly CLI-pal
---

Welcome to the Jeff CLI project! Jeff is your CLI helper with carefully placed boosts—focused on speeding up the shells you already know.

[View on GitHub](https://github.com/micwin/jeff)

## Getting Started

1. Install the CLI via `scripts/build.sh --compile` (or grab the .deb package).
2. Configure your Jeff chat with `jeff codex init --last` or `jeff codex init <session-id>`.
3. Keep `lactl`, Codex and Vaultline in `PATH`. The `lactl` alias `jeff` must
   reference that same existing session and remain on unmanaged native Codex.
4. Start your Jeff chat with `jeff chat`.
4. Launch the tmux overlay with `jeff tmux` (Ctrl-T opens the quick menu).

Happy hacking!

## Some Highlights

- `jeff menu` gives you a simple, nestable menu for frequently used shell shortcuts.
- `jeff tmux` launches the overlay with a configurable status bar and lets you pop open the menu via `Ctrl-T` while pair-programming in your favorite TUI editor.
- `jeff tmpl` lets you list, validate, and render reusable template packages (with shell completion for template names).
- `jeff vl` runs a separately installed [Vaultline](https://micwin.github.io/vaultline/) binary from `PATH`.
- `jeff init` unpacks Jeff's embedded memory castle and persistent personal-agent defaults into the XDG data directory.
- `jeff chat` opens the long-lived Jeff agent session for ongoing conversations.
- `jeff execute` runs Bash-backed user commands stored under Jeff's data directory, with completion for command names.
- `jeff room` coordinates file-backed specialist rooms and routes prefixed turns through configured `lactl` experts.
- `jeff specialists` lists and calls registered specialists through Jeff's generic specialist bridge.
- `jeff specialists archive` preserves specialist identities, searchable local transcripts, roles, and non-reproducible repository state for successor recovery.
- `jeff completion` installs command completions for bash, zsh, and fish.


## Downloads

- [Download overview]({{ "/downloads.html" | relative_url }})
- [Vaultline integration]({{ "/sidecars.html" | relative_url }})
- [Storage layout]({{ "/storage.html" | relative_url }})
- [Specialist backup and recovery]({{ "/specialist-recovery.html" | relative_url }})

<!-- latest-release:start -->
## Latest Release

- [Download Jeff v0.3.32](https://github.com/micwin/jeff/releases/tag/v0.3.32)
- [Release notes]({{ "/releases/v0.3.32.html" | relative_url }})
<!-- latest-release:end -->
