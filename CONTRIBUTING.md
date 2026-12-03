# Contributing

Thanks for helping HugeSCM. This guide covers the desktop client and the
shared repository code.

## Before you start

- Read [LEGAL.md](LEGAL.md) for licensing and third-party notices.
- Open an issue for behavior changes or new features so the design can be
  agreed before code is written.
- Security reports go through the process in [SECURITY.md](SECURITY.md).

## Contributor sign-off

HugeSCM uses the Developer Certificate of Origin 1.1, not a CLA. Every commit
must be signed off:

```sh
git commit -s -m "area: what changed"
```

The `Signed-off-by: Name <email>` line certifies that you wrote the change or
otherwise have the right to submit it under the project's license.

## Build and test

```sh
go build ./...
go test ./cmd/crane/ ./internal/...
go test -race -timeout=30m ./cmd/crane/
```

The race build is much slower than the plain one; the longer timeout keeps
the package from tripping Go's default 10-minute limit.

The desktop app runs with:

```sh
go run ./cmd/crane [repository]
```

UI changes need a rendered check, not only unit tests: the desktop test
harness can render frames to PNG (light and dark), and the `docs/desktop`
quality guide describes the expected evidence.

## Code style

- Run `gofmt` on every changed Go file.
- Keep packages focused: mechanism in `internal/`, UI and wiring in
  `cmd/crane`.
- New backend capabilities are verbs on `repoBackend`; implement both the
  zeta and git paths and add parity tests.
- Comments are one line of English where possible; do not add dates, internal
  code names, or links to internal systems.
- User-visible strings stay stable unless the change is about copy.

## Commits and pull requests

- Keep a commit to one concern; use the `area: summary` subject style.
- Describe the user-visible effect and the evidence (tests, PNGs, manual
  checks) in the body.
- Do not commit generated binaries, local paths, or editor state.
- Pull requests must pass the CI checks and the DCO sign-off check.

## Documentation

- Public documentation lives under `docs/`.
- Desktop documentation lives under `docs/desktop/`; update it when behavior
  or a user-visible rule changes.
- Third-party code or assets need a provenance note and a license file in the
  tree where they live, plus an entry in `LEGAL.md`.