// Package overlays renders the floating panels: the Command Center, the
// branch and repository pickers, workspace search and Go to Symbol. The
// app owns the data, the scans and the verbs; this package receives one
// frame's rows, state pointers and callbacks through Chrome and the
// per-panel Host structs and never holds the app.
package overlays
