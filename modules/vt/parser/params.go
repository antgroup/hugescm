// params.go — the CSI/DCS parameter list (package doc lives in perform.go).

package parser

import "strconv"

// MaxParams caps the CSI/DSC parameter list; advance stops appending past this (the caller checks IsFull before push/extend).
const MaxParams = 32

// Params is a fixed-size CSI/DSC parameter list with optional subparameters (semicolon-separated params, colon-separated subparams — e.g. CSI 1;2:3:4;5 m parses to three params [1], [2,3,4], [5]). push (start a new top-level param) / extend (append a subparam) are arithmetic-identical to the reference parser, so behavior is faithful by construction; the exact colon-grouping shape is locked by terminal-level differential tests.
type Params struct {
	subparams        [MaxParams]byte
	params           [MaxParams]uint16
	currentSubparams int
	count            int
	hasSubparams     bool
}

// Len returns the total number of parameters + subparameters.
func (p *Params) Len() int { return p.count }

// IsEmpty reports whether no parameters are present.
func (p *Params) IsEmpty() bool { return p.count == 0 }

// IsFull reports whether the list can take no more parameters.
func (p *Params) IsFull() bool { return p.count == MaxParams }

// Clear resets the list (keeps backing arrays for reuse).
func (p *Params) Clear() {
	p.currentSubparams = 0
	p.count = 0
	p.hasSubparams = false
}

// push starts a new top-level parameter (unexported: only the parser's advance calls it).
func (p *Params) push(item uint16) {
	if p.hasSubparams {
		p.subparams[p.count-p.currentSubparams] = byte(p.currentSubparams + 1)
	}
	p.params[p.count] = item
	p.currentSubparams = 0
	p.count++
}

// extend appends a subparameter to the current top-level parameter.
func (p *Params) extend(item uint16) {
	if !p.hasSubparams {
		p.hasSubparams = true
		for i := range p.count {
			p.subparams[i] = 1
		}
	}
	p.subparams[p.count-p.currentSubparams] = byte(p.currentSubparams + 1)
	p.params[p.count] = item
	p.currentSubparams++
	p.count++
}

// ParamsIter walks the parameter list in place: each Next returns a WINDOW into p.params — one top-level parameter plus its ':'-subparameters, no group slices materialized. The windows alias the backing array, which the parser reuses across advances — don't retain.
type ParamsIter struct {
	p *Params
	i int
}

// Iter returns an in-place cursor over the parameter list.
func (p *Params) Iter() ParamsIter { return ParamsIter{p: p} }

// Remaining reports how many parameters are left; the empty-CSI guard reads this instead of materializing the group list.
func (it *ParamsIter) Remaining() int { return it.p.count - it.i }

// Flat returns the raw parameter values when the list has no subparameters and iteration has not started.
func (it *ParamsIter) Flat() ([]uint16, bool) {
	p := it.p
	if it.i != 0 || p.hasSubparams {
		return nil, false
	}
	return p.params[:p.count], true
}

// Next yields the next ';'-group as a capped window; grouped lists stamp every live group with a count >= 1.
func (it *ParamsIter) Next() ([]uint16, bool) {
	p := it.p
	i := it.i
	if i >= p.count {
		return nil, false
	}
	if !p.hasSubparams {
		it.i = i + 1
		return p.params[i : i+1 : i+1], true
	}
	n := int(p.subparams[i])
	end := min(i+n, p.count)
	it.i = i + n
	return p.params[i:end:end], true
}

// Groups returns the parameters as a slice of groups (each the top-level parameter followed by its subparameters). The slices alias the backing array — don't retain. Cold callers only (String(), DCS/sixel paths); the hot CsiDispatch walks an Iter in place with zero allocation.
func (p *Params) Groups() [][]uint16 {
	it := p.Iter()
	out := make([][]uint16, 0, 8)
	for {
		g, ok := it.Next()
		if !ok {
			return out
		}
		out = append(out, g)
	}
}

// appendTo renders the parameter list as CSI parameter bytes.
func (p *Params) appendTo(dst []byte) []byte {
	it := p.Iter()
	firstGroup := true
	for {
		g, ok := it.Next()
		if !ok {
			return dst
		}
		if !firstGroup {
			dst = append(dst, ';')
		}
		firstGroup = false
		for i, v := range g {
			if i != 0 {
				dst = append(dst, ':')
			}
			dst = strconv.AppendUint(dst, uint64(v), 10)
		}
	}
}

// String formats as "[p1;p2:3]" — params separated by ";" and subparams by ":"; used by tests + diagnostics (the differential harness compares screen bytes, not Params shape).
func (p *Params) String() string {
	var b []byte
	b = append(b, '[')
	for gi, g := range p.Groups() {
		if gi != 0 {
			b = append(b, ';')
		}
		for si, v := range g {
			if si != 0 {
				b = append(b, ':')
			}
			b = strconv.AppendUint(b, uint64(v), 10)
		}
	}
	b = append(b, ']')
	return string(b)
}
