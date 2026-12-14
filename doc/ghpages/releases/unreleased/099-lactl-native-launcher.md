- feat: route Jeff chat, Memory Castle sessions, specialist calls, rooms, agent
  contact, and archive inspection through `lactl`, keeping existing native Codex
  sessions, policies, and session bindings.
- fix: reject chat launches when Jeff and the launcher select different session
  identities or when the launcher selects a managed or non-Codex harness.
- fix: archive compressed Codex transcripts and retain the previous archive if
  capture or validation fails.
- fix: parse launcher policy as TOML so quoted, unquoted and inline aliases,
  defaults, arrays and disabled specialists remain recoverable.
