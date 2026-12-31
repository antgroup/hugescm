# Provenance

`pkg/vt/internal/xxh3` is a scalar-only copy of the pure-Go files from
[`github.com/zeebo/xxh3`](https://github.com/zeebo/xxh3) at `v1.2.0` (BSD-2-Clause,
see `LICENSE`). The SIMD accumulators and the `golang.org/x/sys/cpu` dependency
were removed; `stubs.go` pins every SIMD flag off so the scalar paths are used on
all platforms. Used by `pkg/vt/transfer` for OSC 5113 rsync block and file hashes.
