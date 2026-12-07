# Provenance

`modules/strengthen` is first-party HugeSCM code. It packages the
process-inspection helpers the desktop client's terminal chrome needs
(comm/argv/cwd/process-group reads, agent and runtime detection).

Several helpers are Go ports of the author's own terminal project GoRex
(`internal/rex`), which is the same copyright holder as HugeSCM. The
port is relicensed here under HugeSCM's Apache-2.0 license; the per-file
comments keep the upstream function names so a future sync can find
them.

The same author's basco project supplies the tab/terminal visual model
used elsewhere in `internal/crane`; see `modules/vt/PROVENANCE.md` for
the terminal core's lineage.

## Pre-existing files

The tree also carries files that predate the desktop work and are not
first-party:

- `path_unix.go`, `path_windows.go` and `formatsize.go` are derived from
  containerd and keep its Apache-2.0 copyright header in each file.
  Source: https://github.com/containerd/containerd.
- `rid.go` credits `https://github.com/zincium/zinc` (a UUID helper).
  The upstream license should be confirmed before the community sync.
- `net.go` cites the IANA IPv6 special-purpose registry; that is factual
  data, not licensed code.

No other third-party process libraries (gopsutil, procfs, sigar and the
like) are vendored here: the process readers are stdlib, `x/sys` and
`purego` calls written in this tree.