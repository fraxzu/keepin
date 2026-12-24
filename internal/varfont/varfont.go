// Package varfont draws one weight of a variable font out of its file, for
// systems that show such a font at its default weight only, as Android does
// with a font read from a file. What it returns is made in memory for
// drawing: the font's file stays as its authors published it.
package varfont

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

var be = binary.BigEndian

// At returns the TrueType font data holds as it is at a weight of its
// "wght" axis, without the axis. Kerning stays that of the default weight.
func At(data []byte, weight int) (out []byte, err error) {
	defer func() {
		// Every offset of the file is trusted; one that leads out of it
		// ends here.
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("varfont: malformed font: %v", r)
		}
	}()
	data = slices.Clip(data)
	f := &font{tables: tables(data)}
	for _, t := range []string{"fvar", "gvar", "glyf", "loca", "head", "hhea", "hmtx", "maxp", "OS/2"} {
		if f.tables[t] == nil {
			return nil, errors.New("varfont: no table " + t)
		}
	}
	if err := f.place(float64(weight)); err != nil {
		return nil, err
	}
	f.readMetrics()
	f.vary()
	return f.write(weight), nil
}

func tables(data []byte) map[string][]byte {
	t := map[string][]byte{}
	for i := range int(be.Uint16(data[4:])) {
		rec := data[12+16*i:]
		off, n := be.Uint32(rec[8:]), be.Uint32(rec[12:])
		t[string(rec[:4])] = data[off : off+n]
	}
	return t
}

type point struct{ x, y float64 }

// glyph is an outline: contours of points, or glyphs put together, where
// each has one point, its place.
type glyph struct {
	points []point
	flags  []byte // simple: on the curve, overlapping
	ends   []int  // simple: the last point of each contour
	code   []byte // simple: its instructions
	parts  []part // composite
	tail   []byte // composite: its instructions
	// box holds its corners once varied, empty where it has none.
	box  [4]int
	done bool
}

type part struct {
	flags uint16
	index int
	scale []byte     // as in the file
	m     [4]float64 // what it says
	args  []byte     // the points to join, where it has no place of its own
}

const (
	argsAreWords  = 1 << 0
	argsArePlaces = 1 << 1
	hasScale      = 1 << 3
	moreParts     = 1 << 5
	hasTwoScales  = 1 << 6
	hasMatrix     = 1 << 7
	hasCode       = 1 << 8
)

type font struct {
	tables map[string][]byte
	coords []float64 // the place on each axis, from -1 to 1
	// delta, given, xs and ys are room for the variation being read.
	delta  []point
	given  []bool
	xs, ys []float64
	glyphs []glyph
	// advance and bearing are those of each glyph.
	advance, bearing []int
}

func f2dot14(b []byte) float64 { return float64(int16(be.Uint16(b))) / 16384 }

// place finds the weight on the axes: the other axes stay at their default.
func (f *font) place(weight float64) error {
	fvar := f.tables["fvar"]
	fixed := func(b []byte) float64 { return float64(int32(be.Uint32(b))) / 65536 }
	at, n, size := int(be.Uint16(fvar[4:])), int(be.Uint16(fvar[8:])), int(be.Uint16(fvar[10:]))
	f.coords = make([]float64, n)
	found := false
	for i := range n {
		a := fvar[at+i*size:]
		if string(a[:4]) != "wght" {
			continue
		}
		found = true
		lo, def, hi := fixed(a[4:]), fixed(a[8:]), fixed(a[12:])
		switch w := min(max(weight, lo), hi); {
		case w < def:
			f.coords[i] = (w - def) / (def - lo)
		case w > def:
			f.coords[i] = (w - def) / (hi - def)
		}
	}
	if !found {
		return errors.New("varfont: no weights")
	}
	// avar bends each axis between places it maps.
	avar := f.tables["avar"]
	if avar == nil {
		return nil
	}
	p := 8
	for i := range f.coords {
		n := int(be.Uint16(avar[p:]))
		p += 2
		v := f.coords[i]
		for j := 1; j < n; j++ {
			a, b := avar[p+4*(j-1):], avar[p+4*j:]
			from, to := f2dot14(a), f2dot14(b)
			if v >= from && v <= to && to > from {
				f.coords[i] = f2dot14(a[2:]) + (v-from)/(to-from)*(f2dot14(b[2:])-f2dot14(a[2:]))
				break
			}
		}
		p += 4 * n
	}
	return nil
}

func (f *font) readMetrics() {
	n := int(be.Uint16(f.tables["maxp"][4:]))
	long, hmtx := int(be.Uint16(f.tables["hhea"][34:])), f.tables["hmtx"]
	f.advance, f.bearing = make([]int, n), make([]int, n)
	for i := range n {
		if i < long {
			f.advance[i], f.bearing[i] = int(be.Uint16(hmtx[4*i:])), int(int16(be.Uint16(hmtx[4*i+2:])))
		} else {
			f.advance[i], f.bearing[i] = f.advance[long-1], int(int16(be.Uint16(hmtx[4*long+2*(i-long):])))
		}
	}
}

// vary reads every glyph and moves its points to where the weight has them.
func (f *font) vary() {
	n := len(f.advance)
	offset := func(table []byte, long bool, i int) int {
		if long {
			return int(be.Uint32(table[4*i:]))
		}
		return 2 * int(be.Uint16(table[2*i:]))
	}
	loca, longLoca := f.tables["loca"], be.Uint16(f.tables["head"][50:]) != 0
	glyf, gvar := f.tables["glyf"], f.tables["gvar"]
	axes := int(be.Uint16(gvar[4:]))
	var shared [][]float64
	for i, b := 0, gvar[be.Uint32(gvar[8:]):]; i < int(be.Uint16(gvar[6:])); i++ {
		shared = append(shared, tuple(b[2*axes*i:], axes))
	}
	longVar, all := be.Uint16(gvar[14:])&1 != 0, gvar[be.Uint32(gvar[16:]):]
	f.glyphs = make([]glyph, n)
	xMin := make([]float64, n)
	for i := range n {
		if b := glyf[offset(loca, longLoca, i):offset(loca, longLoca, i+1)]; len(b) > 0 {
			f.glyphs[i] = readGlyph(b)
			xMin[i] = float64(int16(be.Uint16(b[2:])))
		}
		g := &f.glyphs[i]
		// Four points past the outline carry its metrics: where the pen is
		// before it and after it, and the same from top to bottom.
		left := xMin[i] - float64(f.bearing[i])
		pts := append(slices.Clone(g.points), point{left, 0}, point{left + float64(f.advance[i]), 0}, point{}, point{})
		if b := all[offset(gvar[20:], longVar, i):offset(gvar[20:], longVar, i+1)]; len(b) > 0 {
			moved := f.move(b, pts, g.ends, shared)
			for j := range g.points {
				g.points[j] = moved[j]
			}
			pts = moved
		}
		k := len(g.points)
		f.advance[i] = max(round(pts[k+1].x)-round(pts[k].x), 0)
		f.bearing[i] = -round(pts[k].x) // from the left of its box, below
	}
	for i := range n {
		f.corners(i, 0)
		f.bearing[i] += f.glyphs[i].box[0]
	}
}

func round(v float64) int { return int(math.Floor(v + 0.5)) }

func tuple(b []byte, axes int) []float64 {
	t := make([]float64, axes)
	for i := range t {
		t[i] = f2dot14(b[2*i:])
	}
	return t
}

func readGlyph(b []byte) glyph {
	var g glyph
	contours := int(int16(be.Uint16(b)))
	b = b[10:]
	if contours < 0 {
		for {
			p := part{flags: be.Uint16(b), index: int(be.Uint16(b[2:])), m: [4]float64{1, 0, 0, 1}}
			b = b[4:]
			var at point
			n := 2
			if p.flags&argsAreWords != 0 {
				n = 4
				at = point{float64(int16(be.Uint16(b))), float64(int16(be.Uint16(b[2:])))}
			} else {
				at = point{float64(int8(b[0])), float64(int8(b[1]))}
			}
			if p.flags&argsArePlaces == 0 {
				p.args, at = b[:n], point{}
			}
			b = b[n:]
			switch {
			case p.flags&hasScale != 0:
				p.scale = b[:2]
				p.m[0], p.m[3] = f2dot14(b), f2dot14(b)
			case p.flags&hasTwoScales != 0:
				p.scale = b[:4]
				p.m[0], p.m[3] = f2dot14(b), f2dot14(b[2:])
			case p.flags&hasMatrix != 0:
				p.scale = b[:8]
				for i := range p.m {
					p.m[i] = f2dot14(b[2*i:])
				}
			}
			b = b[len(p.scale):]
			g.parts, g.points = append(g.parts, p), append(g.points, at)
			if p.flags&moreParts == 0 {
				if p.flags&hasCode != 0 {
					g.tail = b[2 : 2+int(be.Uint16(b))]
				}
				return g
			}
		}
	}
	for i := range contours {
		g.ends = append(g.ends, int(be.Uint16(b[2*i:])))
	}
	b = b[2*contours:]
	n := int(be.Uint16(b))
	g.code, b = b[2:2+n], b[2+n:]
	n = 0
	if contours > 0 {
		n = g.ends[contours-1] + 1
	}
	g.flags = make([]byte, 0, n)
	for len(g.flags) < n {
		fl := b[0]
		b = b[1:]
		times := 1
		if fl&8 != 0 {
			times += int(b[0])
			b = b[1:]
		}
		for range times {
			g.flags = append(g.flags, fl)
		}
	}
	g.points = make([]point, n)
	// Each coordinate is the way from the point before: a byte with its
	// sign in the flags, a word, or none.
	read := func(short, same byte, set func(*point, float64)) {
		v := 0
		for i, fl := range g.flags {
			switch {
			case fl&short != 0:
				if fl&same != 0 {
					v += int(b[0])
				} else {
					v -= int(b[0])
				}
				b = b[1:]
			case fl&same == 0:
				v += int(int16(be.Uint16(b)))
				b = b[2:]
			}
			set(&g.points[i], float64(v))
		}
	}
	read(2, 16, func(p *point, v float64) { p.x = v })
	read(4, 32, func(p *point, v float64) { p.y = v })
	return g
}

// move adds the variations of a glyph to its points.
func (f *font) move(b []byte, pts []point, ends []int, shared [][]float64) []point {
	const (
		sharedPoints  = 0x8000
		embeddedPeak  = 0x8000
		intermediate  = 0x4000
		privatePoints = 0x2000
	)
	axes := len(f.coords)
	count := be.Uint16(b)
	data := b[be.Uint16(b[2:]):]
	var common []int
	if count&sharedPoints != 0 {
		common, data = pointNumbers(data)
	}
	out := slices.Clone(pts)
	head := b[4:]
	for range count & 0x0fff {
		size, index := int(be.Uint16(head)), be.Uint16(head[2:])
		head = head[4:]
		peak := []float64(nil)
		if index&embeddedPeak != 0 {
			peak, head = tuple(head, axes), head[2*axes:]
		} else {
			peak = shared[index&0x0fff]
		}
		var from, to []float64
		if index&intermediate != 0 {
			from, to = tuple(head, axes), tuple(head[2*axes:], axes)
			head = head[4*axes:]
		}
		own := data[:size]
		data = data[size:]
		scale := f.scale(peak, from, to)
		if scale == 0 {
			continue
		}
		which := common
		if index&privatePoints != 0 {
			which, own = pointNumbers(own)
		}
		n := len(which)
		if which == nil {
			n = len(pts)
		}
		f.xs, own = deltas(f.xs, own, n)
		f.ys, _ = deltas(f.ys, own, n)
		f.delta, f.given = append(f.delta[:0], make([]point, len(pts))...), append(f.given[:0], make([]bool, len(pts))...)
		delta, given := f.delta, f.given
		for i := range n {
			at := i
			if which != nil {
				at = which[i]
			}
			if at < len(pts) {
				delta[at], given[at] = point{f.xs[i], f.ys[i]}, true
			}
		}
		if which != nil {
			between(pts, delta, given, ends)
		}
		for i := range out {
			out[i].x += scale * delta[i].x
			out[i].y += scale * delta[i].y
		}
	}
	return out
}

// scale is how much a variation counts at the font's place.
func (f *font) scale(peak, from, to []float64) float64 {
	s := 1.0
	for i, v := range f.coords {
		p := peak[i]
		switch {
		case p == 0 || v == p:
		case from == nil:
			if v == 0 || v < min(0, p) || v > max(0, p) {
				return 0
			}
			s *= v / p
		case v <= from[i] || v >= to[i]:
			return 0
		case v < p:
			s *= (v - from[i]) / (p - from[i])
		default:
			s *= (to[i] - v) / (to[i] - p)
		}
	}
	return s
}

// pointNumbers reads the points a variation moves; nil is all of them.
func pointNumbers(b []byte) ([]int, []byte) {
	n := int(b[0])
	b = b[1:]
	if n == 0 {
		return nil, b
	}
	if n&0x80 != 0 {
		n = n&0x7f<<8 | int(b[0])
		b = b[1:]
	}
	out, last := make([]int, 0, n), 0
	for len(out) < n {
		run, words := int(b[0]&0x7f)+1, b[0]&0x80 != 0
		b = b[1:]
		for range run {
			if words {
				last += int(be.Uint16(b))
				b = b[2:]
			} else {
				last += int(b[0])
				b = b[1:]
			}
			out = append(out, last)
		}
	}
	return out, b
}

// deltas reads n of them into the room of out.
func deltas(out []float64, b []byte, n int) ([]float64, []byte) {
	out = out[:0]
	for len(out) < n {
		c := b[0]
		b = b[1:]
		for range int(c&0x3f) + 1 {
			v := 0
			switch {
			case c&0x80 != 0: // none
			case c&0x40 != 0:
				v = int(int16(be.Uint16(b)))
				b = b[2:]
			default:
				v = int(int8(b[0]))
				b = b[1:]
			}
			out = append(out, float64(v))
		}
	}
	return out, b
}

// between moves the points a variation says nothing about with those of the
// same contour that it does move.
func between(pts, delta []point, given []bool, ends []int) {
	first := 0
	for _, last := range ends {
		var on []int
		for i := first; i <= last; i++ {
			if given[i] {
				on = append(on, i)
			}
		}
		for k, a := range on {
			b := on[(k+1)%len(on)]
			for i := a; ; {
				if i++; i > last {
					i = first
				}
				if i == b {
					break
				}
				delta[i] = point{
					along(pts[i].x, pts[a].x, pts[b].x, delta[a].x, delta[b].x),
					along(pts[i].y, pts[a].y, pts[b].y, delta[a].y, delta[b].y),
				}
			}
		}
		first = last + 1
	}
}

func along(v, a, b, da, db float64) float64 {
	if a > b {
		a, b, da, db = b, a, db, da
	}
	switch {
	case a == b:
		if da == db {
			return da
		}
		return 0
	case v <= a:
		return da
	case v >= b:
		return db
	}
	return da + (v-a)/(b-a)*(db-da)
}

// corners finds the box of a glyph, through the glyphs it is made of.
func (f *font) corners(i, depth int) {
	g := &f.glyphs[i]
	if g.done {
		return
	}
	g.done = true
	pts := f.outline(i, depth)
	if len(pts) == 0 {
		return
	}
	x := func(a, b point) int { return cmp.Compare(a.x, b.x) }
	y := func(a, b point) int { return cmp.Compare(a.y, b.y) }
	g.box = [4]int{round(slices.MinFunc(pts, x).x), round(slices.MinFunc(pts, y).y), round(slices.MaxFunc(pts, x).x), round(slices.MaxFunc(pts, y).y)}
}

// outline is all the points of a glyph, those of its parts included.
func (f *font) outline(i, depth int) []point {
	g := &f.glyphs[i]
	if len(g.parts) == 0 {
		return g.points
	}
	if depth > 8 {
		panic("glyphs within glyphs")
	}
	var out []point
	for k, p := range g.parts {
		at := g.points[k]
		for _, q := range f.outline(p.index, depth+1) {
			out = append(out, point{float64(round(at.x)) + p.m[0]*q.x + p.m[2]*q.y, float64(round(at.y)) + p.m[1]*q.x + p.m[3]*q.y})
		}
	}
	return out
}

func (g *glyph) write(b []byte) []byte {
	if len(g.points) == 0 {
		return b
	}
	n := len(g.ends)
	if len(g.parts) > 0 {
		n = -1
	}
	b = be.AppendUint16(b, uint16(n))
	for _, v := range g.box {
		b = be.AppendUint16(b, uint16(v))
	}
	for i, p := range g.parts {
		if p.args == nil {
			b = be.AppendUint16(b, p.flags|argsAreWords)
			b = be.AppendUint16(b, uint16(p.index))
			b = be.AppendUint16(b, uint16(round(g.points[i].x)))
			b = be.AppendUint16(b, uint16(round(g.points[i].y)))
		} else {
			b = be.AppendUint16(b, p.flags)
			b = be.AppendUint16(b, uint16(p.index))
			b = append(b, p.args...)
		}
		b = append(b, p.scale...)
	}
	if n < 0 {
		if g.parts[len(g.parts)-1].flags&hasCode != 0 {
			b = be.AppendUint16(b, uint16(len(g.tail)))
			b = append(b, g.tail...)
		}
		return b
	}
	for _, e := range g.ends {
		b = be.AppendUint16(b, uint16(e))
	}
	b = be.AppendUint16(b, uint16(len(g.code)))
	b = append(b, g.code...)
	k := len(g.points)
	flags, xs, ys := make([]byte, 0, k), make([]byte, 0, 2*k), make([]byte, 0, 2*k)
	coord := func(to []byte, d int, short, same byte) ([]byte, byte) {
		switch {
		case d == 0:
			return to, same
		case d > 0 && d < 256:
			return append(to, byte(d)), short | same
		case d < 0 && d > -256:
			return append(to, byte(-d)), short
		}
		return be.AppendUint16(to, uint16(d)), 0
	}
	x, y := 0, 0
	for i, p := range g.points {
		nx, ny := round(p.x), round(p.y)
		var fx, fy byte
		xs, fx = coord(xs, nx-x, 2, 16)
		ys, fy = coord(ys, ny-y, 4, 32)
		x, y = nx, ny
		flags = append(flags, g.flags[i]&(1|64)|fx|fy)
	}
	return append(append(append(b, flags...), xs...), ys...)
}

func (f *font) write(weight int) []byte {
	n := len(f.glyphs)
	glyf := make([]byte, 0, len(f.tables["glyf"])*5/4)
	loca, hmtx := make([]byte, 0, 4*n+4), make([]byte, 0, 4*n)
	widest := 0
	for i := range f.glyphs {
		loca = be.AppendUint32(loca, uint32(len(glyf)))
		glyf = f.glyphs[i].write(glyf)
		for len(glyf)%4 != 0 {
			glyf = append(glyf, 0)
		}
		hmtx = be.AppendUint16(be.AppendUint16(hmtx, uint16(f.advance[i])), uint16(f.bearing[i]))
		widest = max(widest, f.advance[i])
	}
	loca = be.AppendUint32(loca, uint32(len(glyf)))
	t := f.tables
	t["glyf"], t["loca"], t["hmtx"] = glyf, loca, hmtx
	for _, name := range []string{"head", "hhea", "OS/2"} {
		t[name] = slices.Clone(t[name])
	}
	be.PutUint32(t["head"][8:], 0)
	be.PutUint16(t["head"][50:], 1) // loca in four bytes
	be.PutUint16(t["hhea"][10:], uint16(widest))
	be.PutUint16(t["hhea"][34:], uint16(len(f.glyphs)))
	be.PutUint16(t["OS/2"][4:], uint16(weight))
	for _, name := range []string{"fvar", "gvar", "avar", "cvar", "HVAR", "MVAR", "STAT", "DSIG"} {
		delete(t, name)
	}
	names := make([]string, 0, len(t))
	for name := range t {
		names = append(names, name)
	}
	slices.Sort(names)
	n, sel := len(names), 0
	size := 0
	for _, b := range t {
		size += len(b) + 3
	}
	for 2<<sel <= n {
		sel++
	}
	out := be.AppendUint32(make([]byte, 0, 12+16*n+size), 0x00010000)
	for _, v := range []int{n, 16 << sel, sel, 16*n - 16<<sel} {
		out = be.AppendUint16(out, uint16(v))
	}
	head := 0
	at := 12 + 16*n
	body := make([]byte, 0, size)
	for _, name := range names {
		b := t[name]
		if name == "head" {
			head = at + len(body)
		}
		out = append(out, name...)
		out = be.AppendUint32(out, checksum(b))
		out = be.AppendUint32(out, uint32(at+len(body)))
		out = be.AppendUint32(out, uint32(len(b)))
		body = append(body, b...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out = append(out, body...)
	be.PutUint32(out[head+8:], 0xB1B0AFBA-checksum(out))
	return out
}

func checksum(b []byte) uint32 {
	var sum uint32
	for ; len(b) >= 4; b = b[4:] {
		sum += be.Uint32(b)
	}
	if len(b) > 0 {
		var last [4]byte
		copy(last[:], b)
		sum += be.Uint32(last[:])
	}
	return sum
}
