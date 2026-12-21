# Provenance

`modules/conosta` is first-party code ported from basco's `pkg/conosta`, the
same author's / copyright holder's terminal project. The port keeps the
upstream package shape and is relicensed here under the repository's
Apache-2.0 license.

- It is the Windows console host: ConDrv/sidecar transport, Win32 console API
  semantics, cooked read and line editing, UTF-8/ACP adaptation, and the VT
  byte-stream projection consumed by `modules/vt`.
- External dependencies are `golang.org/x/sys/windows` and
  `golang.org/x/text/encoding`; sibling subpackages (`condrv`, `cookevent`,
  `inputbuf`, `vtedit`, `vtinput`) stay inside this tree.
- Behavioral and ABI references: Microsoft Terminal / OpenConsole and
  corehost (both MIT); comments name the upstream source files they follow.
  See `LEGAL.md` for the notices.
- Local adaptation: `pseudo_window_windows.go` originally used basco's
  generated `modules/windows/win32` bindings. This copy calls `user32.dll`
  directly through `golang.org/x/sys/windows` with the same
  `WNDCLASSEXW`/`MSG` layouts, so no generated binding tree is vendored.

When syncing from upstream, keep this file with the source and re-check the
upstream copyright headers.
