package vt

import (
	"fmt"
	"strings"
	"testing"
)

// Real-workload shapes from pty captures: colored grep and a 120x40 TUI redraw.

func benchPayloadColoredGrep() []byte {
	var b strings.Builder
	for b.Len() < benchPayloadBytes {
		fmt.Fprintf(&b, "modules/vt/parser/advance_states.go:%d:func (pr *Parser) ", 100+b.Len()%900)
		b.WriteString("\x1b[01;31m\x1b[KadvanceCsi\x1b[m\x1b[K(ctx context.Context) \x1b[01;31m\x1b[Kerror\x1b[m\x1b[K { // tail text here\r\n")
	}
	return []byte(b.String())
}

func benchPayloadTUIRedraw() []byte {
	const cols, rows, spans = 120, 40, 10
	tokens := [spans]string{
		"func main() {", "    go run()", "type Grid struct", "if err != nil {",
		"return nil, err", "// line comment", "const max = 42", "var buf []byte",
		"switch mode {", "    default:",
	}
	var b strings.Builder
	for frame := 0; b.Len() < benchPayloadBytes; frame++ {
		for y := range rows {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K", y+1)
			for x := range spans {
				fmt.Fprintf(&b, "\x1b[38;5;%dm%-12s", (frame*29+x*37+y*11)%256, tokens[x])
			}
			b.WriteString("\x1b[m")
		}
	}
	return []byte(b.String())
}

func BenchmarkIngestColoredGrep(b *testing.B) {
	p := benchPayloadColoredGrep()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkParserOnlyColoredGrep(b *testing.B) {
	p := benchPayloadColoredGrep()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkIngestTUIRedraw(b *testing.B) {
	p := benchPayloadTUIRedraw()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkParserOnlyTUIRedraw(b *testing.B) {
	p := benchPayloadTUIRedraw()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}
