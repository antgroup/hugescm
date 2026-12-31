//go:build windows

package conosta

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// captureComm records IOCTL_WRITE_OUTPUT payloads so the payload contract can be asserted without Windows.
type captureComm struct {
	writes []capturedWrite
}

type capturedWrite struct {
	offset uint32
	data   []byte
}

func (c *captureComm) readIO(*cdIOComplete, *ioMsg) (readResult, error) { return readRetry, nil }
func (c *captureComm) completeIO(*cdIOComplete) error                   { return nil }
func (c *captureComm) readInput(*cdIOOperation) error                   { return nil }
func (c *captureComm) setServerInfo(*cdIOServerInformation) error       { return nil }

func (c *captureComm) writeOutput(op *cdIOOperation) error {
	if op.Buffer.Size == 0 {
		return nil
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(op.Buffer.Data)), int(op.Buffer.Size))
	c.writes = append(c.writes, capturedWrite{offset: op.Buffer.Offset, data: append([]byte(nil), b...)})
	return nil
}

func newPayloadHarness(t *testing.T, cols, rows uint16) (*apiHarness, *captureComm) {
	t.Helper()
	h := newAPIHarness(t, cols, rows)
	fc := &captureComm{}
	h.d.comm = fc
	h.d.input = newInputQueue(nil, nil)
	return h, fc
}

func TestLargeReadConsoleOutputUsesExternalPayload(t *testing.T) {
	h, fc := newPayloadHarness(t, 100, 60)
	const bodySize = int(unsafe.Sizeof(consoleRegionMsg{}))
	const area = 100 * 60
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 1}
	msg.descriptor.InputSize = uint32(headerSize + bodySize)
	msg.descriptor.OutputSize = uint32(bodySize + area*charInfoBytes)
	req := (*consoleRegionMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.Region = smallRect{Left: 0, Top: 0, Right: 99, Bottom: 59}
	req.Unicode = 1
	if err := h.d.apiReadConsoleOutput(msg); err != nil {
		t.Fatal(err)
	}
	if msg.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", msg.complete.IoStatus.Status)
	}
	if got := int(msg.complete.IoStatus.Information); got != area*charInfoBytes {
		t.Fatalf("Information = %d, want %d", got, area*charInfoBytes)
	}
	if msg.complete.Write.Size != uint32(bodySize) {
		t.Fatalf("Write.Size = %d, want fixed descriptor %d", msg.complete.Write.Size, bodySize)
	}
	if len(fc.writes) != 1 || fc.writes[0].offset != uint32(bodySize) || len(fc.writes[0].data) != area*charInfoBytes {
		t.Fatalf("writes = %+v, want one payload at API-descriptor offset", fc.writes)
	}
}

func TestLargeTitleUsesExternalPayload(t *testing.T) {
	h, fc := newPayloadHarness(t, 20, 5)
	h.d.state.title = make([]uint16, 3000)
	for i := range h.d.state.title {
		h.d.state.title[i] = 'A'
	}
	const bodySize = int(unsafe.Sizeof(consoleGetTitleMsg{}))
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 2}
	msg.descriptor.InputSize = uint32(headerSize + bodySize)
	msg.descriptor.OutputSize = uint32(bodySize + 3000*2)
	req := (*consoleGetTitleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.Unicode = 1
	h.d.apiGetTitle(msg)
	if msg.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", msg.complete.IoStatus.Status)
	}
	if req.TitleLength != 3000 || int(msg.complete.IoStatus.Information) != 6000 {
		t.Fatalf("TitleLength=%d Information=%d, want 3000/6000", req.TitleLength, msg.complete.IoStatus.Information)
	}
	if msg.complete.Write.Size != uint32(bodySize) {
		t.Fatalf("Write.Size = %d, want %d", msg.complete.Write.Size, bodySize)
	}
	if len(fc.writes) != 1 || fc.writes[0].offset != uint32(bodySize) || len(fc.writes[0].data) != 6000 {
		t.Fatalf("title writes = %+v", fc.writes)
	}
}

func TestFillConsoleOutputReportsWrittenCount(t *testing.T) {
	h, _ := newPayloadHarness(t, 80, 25)
	fill, _ := apiMsg(3, consoleFillOutputMsg{
		WriteCoord:  COORD{X: 1, Y: 1},
		ElementType: consoleRealUnicode,
		Element:     'F',
		Length:      3,
	})
	h.d.apiFillOutput(fill)
	if fill.complete.IoStatus.Status != statusSuccess || int(fill.complete.IoStatus.Information) != 3 {
		t.Fatalf("full fill status=%#x info=%d", fill.complete.IoStatus.Status, fill.complete.IoStatus.Information)
	}

	partial, pr := apiMsg(4, consoleFillOutputMsg{
		WriteCoord:  COORD{X: 79, Y: 24},
		ElementType: consoleRealUnicode,
		Element:     'G',
		Length:      3,
	})
	h.d.apiFillOutput(partial)
	if partial.complete.IoStatus.Status != statusSuccess || pr.Length != 1 || int(partial.complete.IoStatus.Information) != 1 {
		t.Fatalf("partial fill length=%d info=%d status=%#x", pr.Length, partial.complete.IoStatus.Information, partial.complete.IoStatus.Status)
	}

	negative, _ := apiMsg(5, consoleFillOutputMsg{
		WriteCoord:  COORD{X: -1, Y: 0},
		ElementType: consoleRealUnicode,
		Element:     'X',
		Length:      1,
	})
	h.d.apiFillOutput(negative)
	if negative.complete.IoStatus.Status != statusInvalidParameter {
		t.Fatalf("negative fill status = %#x, want INVALID_PARAMETER", negative.complete.IoStatus.Status)
	}
}

func TestGetLangIDAlwaysUnsupported(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	msg, _ := apiMsg(6, consoleLangIDMsg{})
	h.d.apiGetLangID(msg)
	if msg.complete.IoStatus.Status != statusNotSupported {
		t.Fatalf("status = %#x, want NOT_SUPPORTED", msg.complete.IoStatus.Status)
	}
}

func TestProcessListShortBufferReportsCountOnly(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	for i := uint32(1); i <= 5; i++ {
		h.d.state.addProcessEntry(uintptr(0x1000+i), i, i)
	}
	const bodySize = int(unsafe.Sizeof(consoleGetConsoleProcessListMsg{}))
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 7}
	msg.descriptor.InputSize = uint32(headerSize + bodySize)
	msg.descriptor.OutputSize = uint32(bodySize + 2*4)
	req := (*consoleGetConsoleProcessListMsg)(unsafe.Pointer(&msg.body[headerSize]))
	h.d.apiGetConsoleProcessList(msg)
	if msg.complete.IoStatus.Status != statusSuccess || req.Count != 5 || msg.complete.IoStatus.Information != 0 {
		t.Fatalf("status=%#x count=%d info=%d", msg.complete.IoStatus.Status, req.Count, msg.complete.IoStatus.Information)
	}
}

func TestReadConsoleAliasContinuation(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	h.d.state.inputMode = enableLineInput
	line := strings.Repeat("a", 72)
	pending := &parkedRead{unicode: true, textCap: 32}
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 8}
	msg.descriptor.OutputSize = uint32(headerSize + 20 + 512)
	req := (*consoleReadConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	h.d.completeCookedReply(pending, msg, line)
	if msg.complete.IoStatus.Status != statusSuccess || req.NumBytes != 32 || int(msg.complete.IoStatus.Information) != 32 {
		t.Fatalf("first chunk status=%#x bytes=%d info=%d", msg.complete.IoStatus.Status, req.NumBytes, msg.complete.IoStatus.Information)
	}
	if len(h.d.state.pendingInput) != 58 {
		t.Fatalf("pending units = %d, want 58", len(h.d.state.pendingInput))
	}
	next := &ioMsg{}
	next.descriptor.Identifier = luid{LowPart: 9}
	next.descriptor.OutputSize = uint32(headerSize + 20 + 512)
	nextReq := (*consoleReadConsoleMsg)(unsafe.Pointer(&next.body[headerSize]))
	nextReq.Unicode = 1
	if !h.d.consumePendingInput(next, nextReq, 20) {
		t.Fatal("pending continuation was not consumed")
	}
	if nextReq.NumBytes != 116 || len(h.d.state.pendingInput) != 0 {
		t.Fatalf("continuation bytes=%d pending=%d", nextReq.NumBytes, len(h.d.state.pendingInput))
	}
}

func TestReadConsoleInitialInput(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	h.d.state.inputMode = enableLineInput
	const bodySize = int(unsafe.Sizeof(consoleReadConsoleMsg{}))
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 10}
	msg.descriptor.InputSize = uint32(headerSize + bodySize + 2)
	msg.descriptor.OutputSize = uint32(bodySize + 40)
	req := (*consoleReadConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.Unicode = 1
	req.InitialNumBytes = 2
	payload := unsafe.Slice(&msg.body[headerSize+bodySize], 2)
	payload[0] = 'Z'
	payload[1] = 0
	pending := &parkedRead{}
	h.d.parkReadConsole(pending, msg)
	if !pending.parked() || pending.editor == nil || string(pending.editor.Line()) != "Z" {
		t.Fatalf("initial input not seeded: parked=%v line=%q", pending.parked(), func() string {
			if pending.editor == nil {
				return ""
			}
			return string(pending.editor.Line())
		}())
	}
}

func TestGetConsoleInputRejectsUnknownFlags(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	msg, req := apiMsg(11, consoleGetConsoleInputMsg{Flags: 0x4, Unicode: 1})
	pending := &parkedRead{}
	h.d.parkGetConsoleInput(pending, msg)
	if msg.complete.IoStatus.Status != statusInvalidParameter || pending.parked() {
		t.Fatalf("flags=0x4 status=%#x parked=%v", msg.complete.IoStatus.Status, pending.parked())
	}
	_ = req
}

func TestLargeGetConsoleInputUsesExternalPayload(t *testing.T) {
	h, fc := newPayloadHarness(t, 20, 5)
	events := make([]vtinput.Event, 300)
	for i := range events {
		events[i] = vtinput.Event{Kind: vtinput.EventKey, KeyEvent: vtinput.KeyEvent{Down: true, Char: 'a'}}
	}
	h.d.input.push(events)
	const bodySize = int(unsafe.Sizeof(consoleGetConsoleInputMsg{}))
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 12}
	msg.descriptor.InputSize = uint32(headerSize + bodySize)
	msg.descriptor.OutputSize = uint32(bodySize + 300*inputRecordSize)
	req := (*consoleGetConsoleInputMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.Unicode = 1
	pending := &parkedRead{}
	h.d.parkGetConsoleInput(pending, msg)
	if msg.complete.IoStatus.Status != statusSuccess || req.NumRecords != 300 {
		t.Fatalf("status=%#x records=%d", msg.complete.IoStatus.Status, req.NumRecords)
	}
	if int(msg.complete.IoStatus.Information) != 300*inputRecordSize || msg.complete.Write.Size != uint32(bodySize) {
		t.Fatalf("info=%d writeSize=%d", msg.complete.IoStatus.Information, msg.complete.Write.Size)
	}
	if len(fc.writes) != 1 || fc.writes[0].offset != uint32(bodySize) || len(fc.writes[0].data) != 300*inputRecordSize {
		t.Fatalf("writes = %+v", fc.writes)
	}
}

func TestLargeReadConsoleReplyUsesExternalPayload(t *testing.T) {
	h, fc := newPayloadHarness(t, 20, 5)
	const bodySize = int(unsafe.Sizeof(consoleReadConsoleMsg{}))
	line := strings.Repeat("a", 3000)
	pending := &parkedRead{unicode: true, textCap: 7000}
	msg := &ioMsg{}
	msg.descriptor.Identifier = luid{LowPart: 13}
	msg.descriptor.OutputSize = uint32(bodySize + 7000)
	req := (*consoleReadConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	h.d.completeCookedReply(pending, msg, line)
	if msg.complete.IoStatus.Status != statusSuccess || req.NumBytes != (3000+2)*2 {
		t.Fatalf("status=%#x bytes=%d", msg.complete.IoStatus.Status, req.NumBytes)
	}
	if msg.complete.Write.Size != uint32(bodySize) || len(fc.writes) != 1 || fc.writes[0].offset != uint32(bodySize) || len(fc.writes[0].data) != (3000+2)*2 {
		t.Fatalf("writeSize=%d writes=%+v", msg.complete.Write.Size, fc.writes)
	}
}
