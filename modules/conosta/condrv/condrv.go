// Package condrv is the raw ConDrv/ConPTY shard: NT object handles, the HPCON ABI struct, the conhost spawn command line, and the PTY signal packets.
package condrv

// COORD is Win32 COORD {SHORT X; SHORT Y}, the resize and screen-buffer size axis.
type COORD struct {
	X, Y int16
}
