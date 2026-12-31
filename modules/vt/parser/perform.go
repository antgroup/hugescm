// Package parser is the pure-Go port of Paul Williams' ANSI parser state machine (VT100.net DEC ANSI parser): it produces action callbacks and assigns no meaning — a [Perform] implementer does that.
package parser

import "unicode/utf8"

// Perform is the dispatch surface driven by [Parser.Advance]: the state machine calls exactly these methods and never assigns meaning — that is the implementer's job. Implement only the subset you care about and inherit the rest from [PerformDefaults]; the bulk/single-byte pairs (PrintStr/Print, PrintSlice/Print, PutSlice/Put, SosPutSlice/SosPut, PmPutSlice/PmPut, ApcPutSlice/ApcPut) default to looping the single-byte hook via [PerformDefaults.Self].
type Perform interface {
	// Print draws one character and updates state.
	Print(c rune)

	// PrintStr draws a contiguous run of characters in one batch; specialize to skip per-char dispatch + width lookup for known-printable/narrow runs.
	PrintStr(s string)

	// PrintSlice draws a contiguous run of pre-decoded Unicode codepoints in one batch.
	PrintSlice(cps []rune)

	// Execute runs a C0 or C1 control function.
	Execute(b byte)

	// Hook is invoked when a final character arrives at the start of a DCS; the handler chosen here is subsequently driven by Put. ignore means too many intermediates or parameters arrived and the tail was dropped.
	Hook(params *Params, intermediates []byte, ignore bool, action rune)

	// Put passes one byte as part of a device control string to the handler chosen in Hook; C0 controls pass through too.
	Put(b byte)

	// PutSlice is the bulk form of Put: a DCS passthrough span with no terminator or ignored bytes.
	PutSlice(b []byte)

	// Unhook is called when a device control string terminates.
	Unhook()

	// OscDispatch dispatches an OSC: params are the ';'-separated parameters (each a raw byte slice); bellTerminated reports BEL (true) vs ST (false).
	OscDispatch(params [][]byte, bellTerminated bool)

	// CsiDispatch is called when a final character arrives for a CSI sequence; ignore means too many intermediates arrived or the parameter count exceeded the maximum.
	CsiDispatch(params *Params, intermediates []byte, ignore bool, action rune)

	// EscDispatch is called when the final character of an escape sequence arrives; ignore means too many intermediates arrived.
	EscDispatch(intermediates []byte, ignore bool, b byte)

	// SOS (Start of String) — opaque payload, dispatched as raw bytes.
	SosStart()
	SosPut(b byte)
	SosPutSlice(b []byte)
	SosEnd()

	// PM (Privacy Message) — opaque payload.
	PmStart()
	PmPut(b byte)
	PmPutSlice(b []byte)
	PmEnd()

	// APC (Application Program Command) — kitty graphics streams through here.
	ApcStart()
	ApcPut(b byte)
	ApcPutSlice(b []byte)
	ApcEnd()
	// ApcAbort cancels an in-flight APC command: the CAN/SUB terminator drops the half-written command SILENTLY — no end event, no unknownSequence (the emitter cancelled, not finished). A sink that accumulates APC bytes must override the default to drop that state.
	ApcAbort()
}

// PerformDefaults provides trait-default implementations for every method of [Perform]: embed it and set Self to the embedding value ONCE after construction (don't copy afterwards) so the bulk methods forward to your overridden single-byte methods rather than these no-ops.
type PerformDefaults struct {
	// Self is the embedding Perform value the bulk defaults forward to.
	Self Perform
}

func (d PerformDefaults) Print(rune) {}

func (d PerformDefaults) PrintStr(s string) {
	for _, c := range s {
		d.Self.Print(c)
	}
}

func (d PerformDefaults) PrintSlice(cps []rune) {
	for _, cp := range cps {
		if !utf8.ValidRune(cp) {
			cp = replacementRune
		}
		d.Self.Print(cp)
	}
}

func (d PerformDefaults) Execute(byte) {}

func (d PerformDefaults) Hook(*Params, []byte, bool, rune) {}

func (d PerformDefaults) Put(byte) {}

func (d PerformDefaults) PutSlice(b []byte) {
	for _, x := range b {
		d.Self.Put(x)
	}
}

func (d PerformDefaults) Unhook() {}

func (d PerformDefaults) OscDispatch([][]byte, bool) {}

func (d PerformDefaults) CsiDispatch(*Params, []byte, bool, rune) {}

func (d PerformDefaults) EscDispatch([]byte, bool, byte) {}

func (d PerformDefaults) SosStart()   {}
func (d PerformDefaults) SosPut(byte) {}
func (d PerformDefaults) SosPutSlice(b []byte) {
	for _, x := range b {
		d.Self.SosPut(x)
	}
}
func (d PerformDefaults) SosEnd() {}

func (d PerformDefaults) PmStart()   {}
func (d PerformDefaults) PmPut(byte) {}
func (d PerformDefaults) PmPutSlice(b []byte) {
	for _, x := range b {
		d.Self.PmPut(x)
	}
}
func (d PerformDefaults) PmEnd() {}

func (d PerformDefaults) ApcStart()   {}
func (d PerformDefaults) ApcPut(byte) {}
func (d PerformDefaults) ApcPutSlice(b []byte) {
	for _, x := range b {
		d.Self.ApcPut(x)
	}
}
func (d PerformDefaults) ApcEnd() {}

// ApcAbort's default keeps pure no-op sinks building (see the interface contract); a sink that accumulates APC bytes must override it to drop that state.
func (d PerformDefaults) ApcAbort() {}

// replacementRune is U+FFFD, the Unicode replacement character emitted for each invalid UTF-8 maximal subpart during ground-state decode (W3C "Substitution of Maximal Subparts").
const replacementRune = '�'

// replacementRunes is the shared single-codepoint replacement slice.
var replacementRunes = []rune{replacementRune}

// bulkPrintSlice is the optional bulk seam a [Perform] implementer may expose (defined consumer-side; parser is the dispatcher): PrintSliceASCII takes a run the ground scan already verified printable-ASCII (every byte 0x20..=0x7E), letting the implementer skip the per-byte validation its exported PrintStr must keep for third-party callers. Same copy-at-receive contract as PrintStr. The assertion is resolved once per advanceGround call, not per run — a per-run assertE2I2 was measurable end to end.
type bulkPrintSlice interface {
	PrintSliceASCII(s string)
}

// crlfExec is the optional fused seam for a CR LF pair in one ground chunk: the implementer runs both controls as one unit. Resolved once per advanceGround call.
type crlfExec interface {
	ExecuteCRLF()
}
