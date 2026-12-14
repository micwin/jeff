---
layout: page
title: Vaultline integration
---

Jeff does not embed [Vaultline](https://micwin.github.io/vaultline/). Install
Vaultline separately and ensure the `vaultline` executable is available in
`PATH`. `jeff vl` forwards commands and shell completion to that executable.
There are no backpack or local-version selection flags.

Jeff still uses the normal running Vaultline daemon. It registers its encrypted
store from `memcastle/jeff/vaultline/store/` with that daemon and unseals the
store transiently when needed. The existing store is not moved or recreated
when updating Jeff. Commands unrelated to Vaultline continue to work when the
`vaultline` executable is not installed.

Older Jeff releases bundled a Vaultline binary. Historical release notes and
download-table version labels describe those releases, not the current build.
