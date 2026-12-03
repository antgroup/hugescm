# Provenance

`modules/vt` is a dependency-light, pure-Go terminal core. It is a port of the
`pkg/vt` tree from basco, the author's own MIT-licensed terminal project, which
in turn is a pure-Go port of [rio-vt](https://github.com/raphamorim/rio).

- Public lineage: rio / rio-vt, MIT, Copyright (c) 2022-present Raphael Amorim.
- Behavioral references: [ghostty](https://github.com/ghostty-org/ghostty),
  MIT, Copyright (c) 2024 Mitchell Hashimoto and Ghostty contributors. Its
  parsers and tests are cited in comments as behavior oracles; the code here is
  the Go port, not a verbatim copy of the Zig sources.
- The commentaries compare this port against the behavior of the terminal it
  was originally built for. They are porting notes and do not name a runtime
  dependency.
- This copy is distributed under the MIT license in [LICENSE](LICENSE).
- basco and this port are the same author's projects under the same MIT
  license, so redistributing this tree as part of HugeSCM needs no separate
  authorization.

When syncing this tree from its upstream, keep this file and `LICENSE` with the
source and re-check the upstream copyright headers.