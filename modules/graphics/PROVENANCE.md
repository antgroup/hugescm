# Provenance

`modules/graphics` holds the terminal graphics value types. It is a 1:1 Go
port of [rio-graphics](https://github.com/raphamorim/rio), the graphics crate
extracted by rio, carried through basco, the author's own MIT-licensed
terminal project.

- Upstream: rio / rio-graphics, MIT, Copyright (c) 2022-present
  Raphael Amorim.
- This copy is distributed under the MIT license in [LICENSE](LICENSE).
- basco and this port are the same author's projects under the same MIT
  license, so redistributing this tree as part of HugeSCM needs no separate
  authorization.
- `colrv1/` is a separate, vendored table reader; see
  [colrv1/LICENSE](colrv1/LICENSE) and the provenance header in
  `colrv1/provenanceTables.go` (Unlicense OR BSD-3-Clause, Copyright 2021 The
  go-text authors).