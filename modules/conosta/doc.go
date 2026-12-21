//go:build windows

// Package conosta provides two Windows ConPTY backends over one Session surface.
// sidecar (default) spawns a conhost child via ConDrv \Server/\Reference + a signal pipe;
// inproc (pipeless) runs the conhost engine in-process. Select via Open options.
package conosta
