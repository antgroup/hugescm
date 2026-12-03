package crosswords

// ResumeScanner pulls whole OSC 7577 bodies out of a raw PTY byte stream so a host that does not run the terminal model (the wasm/JS lane's Go side) can still judge reports byte-exactly. Extraction only: bytes are observed, never consumed — the caller keeps forwarding the same stream to the shell UI. One scanner per stream; Feed from a single goroutine, in stream order.

// resumeScanState walks ESC ] 7577 ; … (ST | BEL) across arbitrary read boundaries. A header mismatch degrades to skip mode (consume to the terminator, deliver nothing); CAN/SUB abort a sequence unverified; a body past the hold cap keeps consuming for resync but is never delivered — spec: a report longer than the parser can hold is unverifiable and MUST be ignored.
type resumeScanState uint8

const (
	resumeScanGround resumeScanState = iota
	resumeScanSawEsc
	resumeScanOsc        // inside some OSC, still matching the "7577;" header
	resumeScanCollect    // 7577 matched; accumulating the body
	resumeScanSkip       // inside a non-7577 OSC; discarding to the terminator
	resumeScanOscEsc     // inside a non-collecting OSC and just saw ESC
	resumeScanCollectEsc // inside a 7577 body and just saw ESC (ST candidate)
)

// ResumeScanner extracts OSC 7577 reports from a byte stream it does not own.
type ResumeScanner struct {
	state     resumeScanState
	headerAt  int    // header bytes matched so far (resumeScanOsc)
	body      []byte // the collected report body (resumeScanCollect)
	truncated bool   // body blew past the hold cap; never delivered
}

// resumeScannerHeader is the bytes between the OSC opener and the body.
const resumeScannerHeader = "7577;"

// resumeScanFrame is the ESC ] 7577 ; wire prefix ahead of the body.
const resumeScanFrame = 7

// Feed injects stream bytes, delivering each COMPLETE, hold-able 7577 body with its whole wire length (frame prefix + body + terminator — what the enforced limit judges). Delivery is synchronous, in stream order.
func (s *ResumeScanner) Feed(data []byte, deliver func(body []byte, seqLen int)) {
	for _, b := range data {
		switch s.state {
		case resumeScanGround:
			if b == 0x1b {
				s.state = resumeScanSawEsc
			}
		case resumeScanSawEsc:
			switch b {
			case ']':
				s.state = resumeScanOsc
				s.headerAt = 0
			case 0x1b:
				// ESC ESC: still ESC-pending.
			default:
				s.state = resumeScanGround
			}
		case resumeScanOsc:
			switch b {
			case 0x07:
				s.reset()
			case 0x18, 0x1a:
				s.reset() // CAN/SUB abort
			case 0x1b:
				s.state = resumeScanOscEsc
			default:
				if b == resumeScannerHeader[s.headerAt] {
					s.headerAt++
					if s.headerAt == len(resumeScannerHeader) {
						s.state = resumeScanCollect
						s.body = s.body[:0]
						s.truncated = false
					}
				} else {
					s.state = resumeScanSkip
				}
			}
		case resumeScanSkip:
			switch b {
			case 0x1b:
				s.state = resumeScanOscEsc
			case 0x07, 0x18, 0x1a:
				s.reset()
			}
		case resumeScanCollect:
			switch b {
			case 0x1b:
				s.state = resumeScanCollectEsc
			case 0x07:
				s.deliverBody(1, deliver) // BEL
			case 0x18, 0x1a:
				s.reset() // CAN/SUB abort: never verifiable
			default:
				if len(s.body) < maxProgramResumeScan {
					s.body = append(s.body, b)
				} else {
					s.truncated = true
				}
			}
		case resumeScanOscEsc, resumeScanCollectEsc:
			if b == '\\' {
				term := 2 // ST
				if s.state == resumeScanCollectEsc {
					s.deliverBody(term, deliver)
				} else {
					s.reset()
				}
			} else {
				// Aborted OSC: the byte after ESC is the first byte of a new escape sequence — `]` or another ESC open one inline.
				s.reset()
				switch b {
				case ']':
					s.state = resumeScanOsc
					s.headerAt = 0
				case 0x1b:
					s.state = resumeScanSawEsc
				}
			}
		}
	}
}

// deliverBody hands a whole report over and returns to ground.
func (s *ResumeScanner) deliverBody(termLen int, deliver func(body []byte, seqLen int)) {
	body, truncated := s.body, s.truncated
	s.reset()
	if truncated {
		return
	}
	deliver(body, resumeScanFrame+len(body)+termLen)
}

// reset drops all per-sequence state back to ground.
func (s *ResumeScanner) reset() {
	s.state = resumeScanGround
	s.headerAt = 0
	s.truncated = false
	s.body = s.body[:0]
}
