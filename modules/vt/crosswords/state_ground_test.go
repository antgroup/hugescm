package crosswords

import (
	"encoding/base64"
	"testing"
)

// state_ground_test.go — a chunked kitty transmission is between sequences: parser ground alone is not a checkpoint.

func TestParserAtGroundRejectsChunkedKittyTransmission(t *testing.T) {
	term := newTerm(4, 8, 10)
	px := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=2,v=1,i=9,m=1", b64(px[:4]))); !ok {
		t.Fatal("first chunk ok=false")
	}
	if term.ParserAtGround() {
		t.Fatal("ParserAtGround = true mid chunked kitty transmission, want false")
	}
	if _, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=0", b64(px[4:]))); !ok {
		t.Fatal("final chunk ok=false")
	}
	if !term.ParserAtGround() {
		t.Fatal("ParserAtGround = false after the final chunk, want true")
	}
}
