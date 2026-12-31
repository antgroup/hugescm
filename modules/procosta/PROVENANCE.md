# Provenance

`modules/procosta` is first-party code ported from basco's `pkg/procosta`,
the same author's / copyright holder's terminal project. The port keeps the
upstream package shape and is relicensed here under the repository's
Apache-2.0 license.

- It is the Unix/Windows PTY and process-session engine behind the desktop
  terminal: process-group and cgroup teardown, exit-status and process-tree
  observation, environment policy, and the bounded pump.
- External dependencies are confined to `golang.org/x/sys` and the sibling
  `modules/conosta`, `modules/strengthen`, `modules/vt`, `modules/shellint`
  and `pkg/version` packages in this repository.
- Local adaptations: `session.go` falls back to `dev` for
  `TERM_PROGRAM_VERSION` when `pkg/version` has no injected version;
  `pump.go` reads `SEROW_PTY_TRACE` with a `CRANE_PTY_TRACE` fallback; and
  `ports_windows.go` calls `iphlpapi!GetExtendedTcpTable` through
  `golang.org/x/sys/windows` instead of basco's generated win32 bindings.

When syncing from upstream, keep this file with the source and re-check the
upstream copyright headers.
