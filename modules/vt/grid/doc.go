// Package grid is the shared screen storage for one terminal session: the cell
// ring, interned styles and extras, history/viewport offset, dirty rows, and the
// cursor/pending-wrap seam. It carries no terminal or console semantics; those
// live in the ingress adapters (modules/vt/crosswords and, later, modules/vt/console)
// that drive the same storage through the exported mutation primitives.
//
// One session owns one live Grid (plus the parked alt Grid). A single writer
// mutates it; a snapshot is copied out under the caller's lock. Storage is
// stdlib-only and part of the modules/vt copy-out set — it must not import
// pkg/conosta or any Windows-facing package.
//
// [RenderCell] is the render-start snapshot contract; consumers resolve style
// and extras ids through [Grid.StyleContent] and [Grid.ExtrasContent].
package grid
