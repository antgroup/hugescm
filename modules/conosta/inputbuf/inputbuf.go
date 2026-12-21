// Package inputbuf is the console InputBuffer: the FIFO of pending input events a GetConsoleInput reader dequeues.
// It backs GetNumberOfConsoleInputEvents (Count), FlushConsoleInputBuffer (Flush), and GetConsoleInput (Read/ReadRecords).
// Pure data; the queue math and n×20-byte reply packing are table-testable on any host.
package inputbuf

import (
	"slices"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// defaultMax is the soft cap on queued events; pushes past it drop the oldest, and 0 disables capping.
const defaultMax = 1024

// Buffer is a FIFO of input events; use New, not the zero value.
type Buffer struct {
	events []vtinput.Event
	limit  int
}

// New returns a bounded input buffer with the default soft cap.
func New() *Buffer { return &Buffer{limit: defaultMax} }

// NewCapped returns a buffer with an explicit soft cap (0 = unbounded).
func NewCapped(limit int) *Buffer { return &Buffer{limit: limit} }

// Push appends events at the tail, dropping the oldest when the soft cap is exceeded.
func (b *Buffer) Push(event ...vtinput.Event) {
	b.events = append(b.events, event...)
	if b.limit > 0 {
		if drop := len(b.events) - b.limit; drop > 0 {
			b.events = slices.Clone(b.events[drop:])
		}
	}
}

// Prepend inserts events at the head, preserving order, dropping the tail when the soft cap is exceeded.
func (b *Buffer) Prepend(event ...vtinput.Event) {
	if len(event) == 0 {
		return
	}
	b.events = append(event, b.events...)
	if b.limit > 0 {
		if drop := len(b.events) - b.limit; drop > 0 {
			b.events = slices.Clone(b.events[:len(b.events)-drop])
		}
	}
}

// Read drains up to n events from the head in arrival order; fewer when the queue runs out.
func (b *Buffer) Read(n int) []vtinput.Event {
	if n <= 0 || len(b.events) == 0 {
		return nil
	}
	if n > len(b.events) {
		n = len(b.events)
	}
	out := slices.Clone(b.events[:n])
	b.events = b.events[n:]
	// Release the backing array once fully drained.
	if len(b.events) == 0 {
		b.events = nil
	}
	return out
}

// ReadRecords drains up to n events and packs them as 20-byte INPUT_RECORDs; an empty result is a 0-record read, not an error.
func (b *Buffer) ReadRecords(n int) []byte {
	events := b.Read(n)
	if len(events) == 0 {
		return nil
	}
	out := make([]byte, 0, len(events)*20)
	for _, event := range events {
		rec := event.InputRecord()
		out = append(out, rec[:]...)
	}
	return out
}

// PeekRecords packs up to n head events as 20-byte INPUT_RECORDs without removing them.
func (b *Buffer) PeekRecords(n int) []byte {
	if n <= 0 || len(b.events) == 0 {
		return nil
	}
	if n > len(b.events) {
		n = len(b.events)
	}
	out := make([]byte, 0, n*20)
	for _, event := range b.events[:n] {
		rec := event.InputRecord()
		out = append(out, rec[:]...)
	}
	return out
}

// Count reports the number of queued events.
func (b *Buffer) Count() int { return len(b.events) }

// CountKeys reports the number of queued key entries (focus/mouse are records a cooked read cannot consume).
func (b *Buffer) CountKeys() int {
	n := 0
	for _, event := range b.events {
		if event.Kind == vtinput.EventKey {
			n++
		}
	}
	return n
}

// Peek returns a copy of up to n head events without removing them (a cooked read drains only the consumed prefix).
func (b *Buffer) Peek(n int) []vtinput.Event {
	if n <= 0 || len(b.events) == 0 {
		return nil
	}
	if n > len(b.events) {
		n = len(b.events)
	}
	return slices.Clone(b.events[:n])
}

// Flush drops every queued event.
func (b *Buffer) Flush() { b.events = b.events[:0] }

// FlushAllButKeys drops focus/mouse records and keeps key events (SetActiveScreenBuffer semantics).
func (b *Buffer) FlushAllButKeys() {
	kept := b.events[:0]
	for _, event := range b.events {
		if event.Kind == vtinput.EventKey {
			kept = append(kept, event)
		}
	}
	b.events = kept
}
