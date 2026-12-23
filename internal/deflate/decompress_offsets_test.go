package deflate

import (
	"bytes"
	"runtime"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/cpu"
	"github.com/vahid-sohrabloo/fastcompress/internal/deflatetest"
)

// shortOffsetMatch reports whether decoding in (one DEFLATE stream) may run
// a match with offset 2..15, the matches the amd64 fast loop copies with
// pattern stores (decompress_fastloop_amd64.s), whose overrun past the match
// differs from the Go loop's. It is a slow bit-by-bit scan that only needs
// to be conservative: it returns true on a short offset and also whenever
// it cannot follow the stream (anything invalid, the end of the input, a
// symbol no decoder accepts), so false means every match the decoders can
// run has offset 1 or >= 16, and their whole dst buffers must be identical.
func shortOffsetMatch(in []byte) bool {
	pos := 0 // bit position
	bits := func(n int) (uint32, bool) {
		if pos+n > 8*len(in) {
			return 0, false
		}
		var v uint32
		for i := range n {
			v |= uint32(in[(pos+i)>>3]>>((pos+i)&7)&1) << i
		}
		pos += n
		return v, true
	}
	// A canonical code: count of codewords per length and symbols sorted
	// by (length, symbol).
	type code struct {
		count [16]int
		syms  []int
	}
	build := func(lens []uint8) code {
		var c code
		for l := 1; l < 16; l++ {
			for s, n := range lens {
				if int(n) == l {
					c.count[l]++
					c.syms = append(c.syms, s)
				}
			}
		}
		return c
	}
	decode := func(c code) (int, bool) {
		first, index := 0, 0 // first codeword of the length, its index in syms
		v := 0
		for l := 1; l < 16; l++ {
			b, ok := bits(1)
			if !ok {
				return 0, false
			}
			v = v<<1 | int(b)
			if v-first < c.count[l] {
				return c.syms[index+v-first], true
			}
			index += c.count[l]
			first = (first + c.count[l]) << 1
		}
		return 0, false
	}
	lenExtra := [29]int{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0}
	offBase := [30]int{1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073,
		4097, 6145, 8193, 12289, 16385, 24577}
	for {
		hdr, ok := bits(3)
		if !ok {
			return true
		}
		var ll, dl code
		switch hdr >> 1 {
		case 0: // stored
			pos = (pos + 7) &^ 7
			n, ok := bits(16)
			if _, ok2 := bits(16); !ok || !ok2 {
				return true
			}
			if pos += 8 * int(n); pos > 8*len(in) {
				return true
			}
			if hdr&1 != 0 {
				return false
			}
			continue
		case 1: // static
			lens := make([]uint8, 288+32)
			for i := range lens {
				switch {
				case i < 144:
					lens[i] = 8
				case i < 256:
					lens[i] = 9
				case i < 280:
					lens[i] = 7
				case i < 288:
					lens[i] = 8
				default:
					lens[i] = 5
				}
			}
			ll, dl = build(lens[:288]), build(lens[288:])
		case 2: // dynamic
			h, ok := bits(14)
			if !ok {
				return true
			}
			nl, nd, nc := 257+int(h&31), 1+int(h>>5&31), 4+int(h>>10)
			var pl [19]uint8
			for i := range nc {
				v, ok := bits(3)
				if !ok {
					return true
				}
				pl[deflatePrecodeLensPermutation[i]] = uint8(v)
			}
			pc := build(pl[:])
			lens := make([]uint8, 0, nl+nd)
			for len(lens) < nl+nd {
				s, ok := decode(pc)
				if !ok {
					return true
				}
				rep, val := 1, uint8(s)
				switch s {
				case 16:
					if len(lens) == 0 {
						return true
					}
					v, _ := bits(2)
					rep, val = 3+int(v), lens[len(lens)-1]
				case 17:
					v, _ := bits(3)
					rep, val = 3+int(v), 0
				case 18:
					v, _ := bits(7)
					rep, val = 11+int(v), 0
				}
				for range rep {
					lens = append(lens, val)
				}
			}
			if len(lens) != nl+nd {
				return true
			}
			ll, dl = build(lens[:nl]), build(lens[nl:])
		default:
			return true
		}
		for {
			s, ok := decode(ll)
			if !ok || s > 285 {
				return true
			}
			if s < 256 {
				continue
			}
			if s == 256 {
				break
			}
			if _, ok := bits(lenExtra[s-257]); !ok {
				return true
			}
			d, ok := decode(dl)
			if !ok || d > 29 {
				return true
			}
			e := 0
			if d >= 4 {
				e = d/2 - 1
			}
			v, ok := bits(e)
			if !ok {
				return true
			}
			if off := offBase[d] + int(v); off >= 2 && off < 16 {
				return true
			}
		}
		if hdr&1 != 0 {
			return false
		}
	}
}

// TestShortOffsetMatch: the scan finds offsets 2..15 in static, dynamic and
// stored-then-static streams, not offsets 1 and >= 16, and gives up (true)
// on a truncated stream. Then the asm equivalence corpus has streams of
// both kinds, so the whole-dst comparison still runs.
func TestShortOffsetMatch(t *testing.T) {
	body := lits("xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")
	for _, c := range []struct {
		off  int
		want bool
	}{{1, false}, {2, true}, {7, true}, {8, true}, {15, true}, {16, false}, {40, false}} {
		toks := append(append([]tok(nil), body...), match(20, c.off), match(258, 33), lit('x'))
		var s, d bitWriter
		s.static(true, toks)
		d.dynamic(true, chainLens(286, []int{'x', 256, 269, 285}), chainLens(30, []int{0, 1, 5, 7, 10}), toks)
		for _, w := range []*bitWriter{&s, &d} {
			in := w.bytes()
			if got := shortOffsetMatch(in); got != c.want {
				t.Errorf("offset %d: shortOffsetMatch = %v, want %v", c.off, got, c.want)
			}
			if !shortOffsetMatch(in[:len(in)/2]) {
				t.Errorf("offset %d: truncated stream not reported", c.off)
			}
		}
	}
	strict, loose := 0, 0
	for _, c := range asmEquivCorpus(t, 4<<10) {
		if shortOffsetMatch(c.in) {
			loose++
		} else {
			strict++
		}
	}
	if strict == 0 || loose == 0 {
		t.Errorf("corpus: %d streams compared whole, %d by output; want both", strict, loose)
	}
}

// TestFastloopNoSSSE3: without SSSE3 the assembly fast loop is not selected
// (decompress_fastloop_amd64.s needs PSHUFB) and the Go loop decodes
// correctly.
func TestFastloopNoSSSE3(t *testing.T) {
	restore := cpu.DisableSSSE3()
	defer restore()
	withDeflateAsm(true, func() {
		if useFastloopAsm && runtime.GOARCH == "amd64" {
			t.Fatal("fast loop assembly selected without SSSE3")
		}
		for _, l := range []int{1, 6, 12} {
			for _, c := range deflatetest.Cases(true) {
				if len(c.Data) > 64<<10 {
					continue
				}
				z := asmEquivCompress(t, c.Data, l)
				out := make([]byte, len(c.Data))
				res, _, _ := NewDecompressor().decompressImpl(z, out, false, false)
				if res != libdeflateSuccess || !bytes.Equal(out, c.Data) {
					t.Fatalf("%s L%d: result %d, output equal %v", c.Name, l, res, bytes.Equal(out, c.Data))
				}
			}
		}
	})
}
