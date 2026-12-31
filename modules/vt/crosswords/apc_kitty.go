// APC seam for Kitty graphics: the protocol streams `ESC _ G <control>;<base64-payload> ST` and a 'G'-led buffer routes to parseKittyAPC on ApcEnd. ApcPutSlice must be overridden — the Williams parser's APC passthrough is bulk (calls PutSlice) and PerformDefaults.PutSlice would loop the default no-op ApcPut (same gotcha as the DCS sixel PutSlice override).

package crosswords

import "github.com/antgroup/hugescm/modules/graphics"

// apcRawSlack pads the accumulator cap above the exact base64 4/3 expansion ratio (ceil rounds up, plus protocol whitespace) so a legitimate max-size upload never trips the cap.
const apcRawSlack = 4096

// apcRetainCap bounds the APC accumulator kept between sequences; larger bodies release their backing.
const apcRetainCap = 256 << 10

// apcNameView bounds the buffer slice handed to apcName on the reject path — the printable preview only consumes the first few bytes.
const apcNameView = 32

// apcRawLimit is the hard ceiling for the raw APC accumulator: the largest base64 body a legit kitty upload can stream for one decode-limit payload plus apcRawSlack; reads the vars at call time so tests can shrink the ceiling cheaply.
func apcRawLimit() int { return kittyDecodeLimit()*4/3 + apcRawSlack }

// ApcStart resets the APC accumulator; the [:0] reset also re-arms accumulation after an overflow — the length dropping back under apcRawLimit clears the overflow state ApcEnd keys on.
func (t *Crosswords) ApcStart() {
	t.resetAPC()
}

func (t *Crosswords) resetAPC() {
	if cap(t.apcBuf) > apcRetainCap {
		t.apcBuf = nil
		return
	}
	t.apcBuf = t.apcBuf[:0]
}

// ApcPut appends one byte (rare — the bulk path is ApcPutSlice); once capped at apcRawLimit, puts drop and ApcEnd rejects the body before any decode.
func (t *Crosswords) ApcPut(b byte) {
	if len(t.apcBuf) >= apcRawLimit() {
		return
	}
	t.apcBuf = append(t.apcBuf, b)
}

// ApcPutSlice appends a bulk APC passthrough run; overridden so the run actually lands instead of looping the default no-op ApcPut. Capped at apcRawLimit like ApcPut.
func (t *Crosswords) ApcPutSlice(b []byte) {
	room := apcRawLimit() - len(t.apcBuf)
	if room <= 0 {
		return
	}
	if len(b) > room {
		b = b[:room]
	}
	t.apcBuf = append(t.apcBuf, b...)
}

// ApcAbort cancels the in-flight APC command: the CAN/SUB terminator drops the accumulated body silently — no parse, no reply, no unknownSeq — so an emitter's poisoned body is never half-decoded; the [:0] reset also re-arms accumulation after an overflow.
func (t *Crosswords) ApcAbort() {
	t.resetAPC()
}

// ApcEnd finalizes the APC accumulator: a 'G'-led buffer routes to parseKittyAPC (placement / query response / delete-by-id); non-'G' or unroutable APCs are observed and dropped.
func (t *Crosswords) ApcEnd() {
	buf := t.apcBuf
	t.resetAPC()
	if len(buf) >= apcRawLimit() {
		// The accumulator filled to its hard cap: the body is hostile or broken — reject it like other oversized bodies BEFORE any parse or base64 decode (the decode would double the peak footprint). Cap-length is the overflow flag: puts stop at exactly the cap and a legit body tops out strictly below it; only a preview slice reaches apcName.
		t.unknownSeq(KindApc, apcName(buf[:min(len(buf), apcNameView)]))
		return
	}
	if len(buf) == 0 || buf[0] != 'G' {
		if len(buf) > 0 && string(buf[:min(4, len(buf))]) == glyphID {
			// Glyph Protocol APC: a bare `25a1` identifier drops silently (ghostty ends identification there), a broken tail observes like unknown APCs, and `25a1;` + verb routes to the glossary lane.
			if len(buf) <= len(glyphID) {
				if len(buf) == len(glyphID) {
					t.deliverUnclaimedAPC(buf)
				}
				return
			}
			if buf[len(glyphID)] != ';' {
				t.unknownSeq(KindApc, apcName(buf))
				t.deliverUnclaimedAPC(buf)
				return
			}
			t.executeGlyphAPC(buf[len(glyphID)+1:])
			return
		}
		// Non-kitty APC initiators (and empty APCs) — observed, dropped unless an embedder claims them.
		t.unknownSeq(KindApc, apcName(buf))
		t.deliverUnclaimedAPC(buf)
		return
	}
	rsp, ok := t.parseKittyAPC(buf)
	if !ok {
		return // chunked (m=1) — handled by the chunk accumulator; drop.
	}
	if rsp.response != "" {
		t.writePTY([]byte(rsp.response))
	}
	// Removals first (a batch that frees a key and resends it keeps the new pixels); a delete also aborts every incomplete chunked upload, and the d= policy shapes what goes.
	if rsp.delete {
		t.abandonAllKittyChunked()
		t.deleteKittyImagesPolicy(rsp.imageID, rsp.imageNumber, rsp.placementID, rsp.deletePolicy, rsp.deleteFreed)
	}
	// a=T direct (no U=1): inline image at the cursor — the z= picks the draw tier (kitty layer table).
	if rsp.graphicData != nil && rsp.display {
		t.placeInlineImageLayerOffset(t.placementGD(*rsp.graphicData, rsp.columns, rsp.rows), rsp.cursorMove, rsp.zIndex, graphics.ImageLayerFromZ(rsp.zIndex), rsp.cellXOffset, rsp.cellYOffset)
	}
	// a=t (and a=T,U=1's first half): store WITHOUT placing — the GPU upload is deferred to the placement; a=t alone must NOT queue pixels or the upload gate fires before any placement exists.
	if rsp.storeOnly && rsp.graphicData != nil && (rsp.virtualPlace || !rsp.anonymous) {
		t.storeKittyImage(rsp.imageID, rsp.imageNumber, *rsp.graphicData, rsp.anonymous)
	}
	// a=T,U=1's second half: register the virtual placement + queue the stored pixels BEFORE the image's first virtual placement (without it the placeholder cells render as blank space).
	if rsp.storeOnly && rsp.virtualPlace {
		t.ensureKittyUpload(rsp.imageID)
		t.placeVirtualGraphic(rsp.placement)
	}
	// a=p: placeKitty stores fresh pixels when the command carried them; the virtual path runs ensureKittyUpload + placeVirtualGraphic, the direct path falls back to placeInlineImage at the cursor.
	if rsp.put {
		t.placeKitty(rsp)
	}
	t.reapAnonymousKittyImages()
}

// SetUnclaimedAPC installs the hook for APC bodies no built-in protocol claimed
// (off by default: maxBytes 0). Bodies are cut at maxBytes and reported truncated
// when longer; empty bodies are not delivered.
func (t *Crosswords) SetUnclaimedAPC(maxBytes int, hook func(data []byte, truncated bool)) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	t.apcMaxBytes = maxBytes
	t.apcHook = hook
}

// deliverUnclaimedAPC hands an unclaimed body to the embedder hook, cut at its limit.
func (t *Crosswords) deliverUnclaimedAPC(buf []byte) {
	if t.apcMaxBytes <= 0 || t.apcHook == nil || len(buf) == 0 {
		return
	}
	if len(buf) > t.apcMaxBytes {
		t.apcHook(buf[:t.apcMaxBytes], true)
		return
	}
	t.apcHook(buf, false)
}
