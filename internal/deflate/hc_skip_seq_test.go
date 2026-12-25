package deflate

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
)

// skipSeqSizes: input lengths around the limits that matter with the
// incompressible-data shortcut on: skipFastMin, the sparse reset, the
// look-ahead grids (8 KiB and 32 KiB), the first grid position plus
// skipFastMin (the shortest input in which SkipFast's look-ahead finds a
// run), hcBiasMax, SkipSafe's segment and the window size.
var skipSeqSizes = []int{0, 1, 5, 300, 1023, 1024, 1025, 2559, 2560, 2561, 4096, 5000, 8191, 8192, 8193, 9215, 9216,
	9217, 9600, 9998, 9999, 10000, 10001, 13191, 13192, 13193, 16383, 16384, 16385, 21000, 32767, 32768, 32769, 37768,
	65535, 65536, 65537, 70000}

// skipSeqText and skipSeqSkewed return a byte of the two compressible kinds
// of skipSeqSeg.
func skipSeqText(r *rand.Rand) byte { return "etaoin shrdlu,.\n"[r.IntN(16)] }

func skipSeqSkewed(r *rand.Rand) byte {
	return byte(60 + min(r.IntN(150), r.IntN(150), r.IntN(150)))
}

// skipSeqPools: bytes of the two compressible kinds that every input takes
// pieces of, so that the inputs of a series have strings in common (the
// hash tables then hold positions of earlier runs with the same hashes).
var skipSeqPools = func() (p [2][700]byte) {
	r := rand.New(rand.NewPCG(5, 6))
	for i := range p[0] {
		p[0][i], p[1][i] = skipSeqText(r), skipSeqSkewed(r)
	}
	return p
}()

// skipSeqSeg appends about l bytes of one kind to b: text (few different
// bytes, so a minimum match length of 4 or more), skewed bytes over many
// values (minimum match length 3), both with repeats and pieces of
// skipSeqPools; random bytes; 64 different bytes without repeats; or an
// earlier part of b again.
func skipSeqSeg(r *rand.Rand, b []byte, kind, l int) []byte {
	end := len(b) + l
	if kind == 4 && len(b) == 0 {
		kind = 2
	}
	switch kind {
	case 0, 1:
		for len(b) < end {
			if r.IntN(6) == 0 && len(b) > 10 {
				d := 1 + r.IntN(min(len(b), 33000))
				for range 3 + r.IntN(8) {
					b = append(b, b[len(b)-d])
				}
			} else if r.IntN(8) == 0 {
				p := r.IntN(len(skipSeqPools[kind]) - 30)
				b = append(b, skipSeqPools[kind][p:p+3+r.IntN(27)]...)
			} else if kind == 0 {
				b = append(b, skipSeqText(r))
			} else {
				b = append(b, skipSeqSkewed(r))
			}
		}
	case 2:
		for len(b) < end {
			b = append(b, byte(r.IntN(256)))
		}
	case 3:
		for len(b) < end {
			b = append(b, byte(48+r.IntN(64)))
		}
	default:
		d := 1 + r.IntN(min(len(b), 70000))
		for len(b) < end {
			b = append(b, b[len(b)-d])
		}
	}
	return b
}

// skipSeqPos0 makes, in one input of eight, the first 4 bytes of data hash
// to 0 with hash4 and copies the first 8 bytes to a few later places:
// libdeflate files position 0 under hash 0, the case hcNoH3 keeps hash3 for.
// It draws from its own generator, seeded by the input, so that the
// sequence of calls stays what it is without it.
func skipSeqPos0(data []byte) {
	if len(data) < 64 {
		return
	}
	r := rand.New(rand.NewPCG(uint64(len(data)), uint64(binary.LittleEndian.Uint32(data[len(data)/2:]))))
	if r.IntN(8) != 0 {
		return
	}
	inv := uint32(1) // of the hash multiplier, modulo 2^32
	for range 5 {
		inv *= 2 - 0x1E35A7BD*inv
	}
	v := uint32(1+r.IntN(1<<(32-hcMatchfinderHash4Order)-1)) * inv
	if lzHash(v, hcMatchfinderHash4Order) != 0 {
		panic("skipSeqPos0: hash4 is not 0")
	}
	binary.LittleEndian.PutUint32(data, v)
	for range 1 + r.IntN(4) {
		copy(data[8+r.IntN(len(data)-16):], data[:8])
	}
}

// skipSeqInput returns n bytes that are compressible, incompressible or
// mixed, by layout (0..7): one kind; compressible data up to a look-ahead
// grid position (1: of SkipFast, 2: of SkipSafe, or a multiple of
// skipFastMin; or a byte or two off it) and random bytes after it; random
// bytes and then compressible data; text and skewed bytes around random
// runs; the last input again, whole or shifted by a few bytes; or segments
// of every kind and length (shorter and longer than a block, a SkipSafe
// segment and the window).
func skipSeqInput(r *rand.Rand, last []byte, n, layout int) []byte {
	b := make([]byte, 0, n+64)
	if layout == 5 && len(last) == 0 {
		layout = 6
	}
	switch layout {
	case 0:
		b = skipSeqSeg(r, b, r.IntN(4), n)
	case 1, 2:
		g := skipFastPiece
		if layout == 2 {
			g = []int{skipGridLen, skipFastMin}[r.IntN(2)]
		}
		if head := g*(1+r.IntN(max(1, n/g))) + r.IntN(5) - 2; head < n {
			b = skipSeqSeg(r, b, r.IntN(2), head)[:head]
		}
		b = skipSeqSeg(r, b, 2, n-len(b))
	case 3:
		if head := skipFastMin*r.IntN(max(1, n/skipFastMin)) + r.IntN(5) - 2; head > 0 && head < n {
			b = skipSeqSeg(r, b, 2, head)
		}
		b = skipSeqSeg(r, b, r.IntN(2), n-len(b))
	case 4:
		// Text, a random run shorter than the window, then skewed bytes
		// with repeats of the text: matches of a block that needs hash3
		// reach over a stored run into blocks that ran without it.
		b = skipSeqSeg(r, b, 0, 1000+r.IntN(12000))
		b = skipSeqSeg(r, b, 2, skipFastPiece*(1+r.IntN(3))+r.IntN(3000))
		for len(b) < n {
			b = skipSeqSeg(r, b, 1, 200+r.IntN(2000))
			if r.IntN(3) == 0 {
				b = skipSeqSeg(r, b, 2, skipFastPiece*(1+r.IntN(2)))
			}
		}
	case 5:
		sh := 0
		if r.IntN(2) == 0 {
			sh = r.IntN(min(len(last), 9))
		}
		for len(b) < n {
			b = append(b, last[sh:]...)
			if r.IntN(2) == 0 {
				b = append(b, byte(r.IntN(256)))
			}
		}
	default:
		for len(b) < n {
			l := 1 + r.IntN(600)
			switch r.IntN(5) {
			case 1:
				l = 1000 + r.IntN(2000)
			case 2:
				l = 4000 + r.IntN(6000)
			case 3:
				l = 15000 + r.IntN(25000)
			case 4:
				l = 33000 + r.IntN(60000)
			}
			b = skipSeqSeg(r, b, r.IntN(5), l)
		}
	}
	return b[:n]
}

// hcSkipSeqStats counts what a series of hcSkipSeq covered: calls, calls
// that left a bias, calls that stored a part of the input, biased runs
// that did (SkipFast's look-ahead in a run of one block), and the
// comparisons with the compressor without the shortcut and with libdeflate.
type hcSkipSeqStats struct{ calls, biased, stored, biasedStored, cmpOff, cmpC, mism int }

// hcSkipSeq runs a long random series of calls at level on one reused
// compressor with the shortcut mostly in mode (at times off or in the other
// mode, and at times with SetSmallInputTuning), and compares every output
// with that of a second compressor that gets the same calls and settings
// but runs the Go loops, which are never biased and always keep hash3: the
// output of a mode is defined by them. A plain call in which nothing was
// stored is also compared with a compressor that has the shortcut off, and
// with ld set with libdeflate.
func hcSkipSeq(t *testing.T, mode SkipMode, level, ops int, ld bool) hcSkipSeqStats {
	const seed = 3
	r := rand.New(rand.NewPCG(seed, uint64(level)<<8|uint64(mode)))
	c := mustCompressor(t, level)
	ref := mustCompressor(t, level)
	off := mustCompressor(t, level)
	var st hcSkipSeqStats
	var recs []ldBatchRec
	var gots [][]byte
	var recOp []int
	var last []byte
	skip, tune := mode, false
	set := func() {
		for _, x := range []*Compressor{c, ref} {
			x.SetSkipIncompressibleMode(skip)
			x.SetSmallInputTuning(tune)
		}
	}
	set()
	fail := func(i int, what string, n int, a, b []byte) {
		st.mism++
		if st.mism <= 5 {
			t.Errorf("seed %d mode %d level %d op %d (%s, %d bytes, skip %d tune %v): %d vs %d bytes", seed, mode, level,
				i, what, n, skip, tune, len(a), len(b))
		}
	}
	for i := 0; i < ops; i++ {
		if r.IntN(30) == 0 {
			skip = []SkipMode{mode, mode, mode, SkipOff, SkipSafe, SkipFast}[r.IntN(6)]
			tune = r.IntN(6) == 0
			set()
		}
		var n int
		layout := r.IntN(8)
		switch k := r.IntN(20); {
		case k < 8:
			n = skipSeqSizes[r.IntN(len(skipSeqSizes))]
		case k < 12: // SkipFast's look-ahead can find a run in a biased run
			n = skipFastPiece + skipFastMin + r.IntN(hcBiasMax+1-skipFastPiece-skipFastMin)
			if r.IntN(2) == 0 {
				layout = 1
			}
		case k < 15:
			n = r.IntN(hcBiasMax + 600)
		case k < 18:
			n = r.IntN(40000)
		case k < 19:
			n = 32760 + r.IntN(20)
		default:
			n = r.IntN(200000)
		}
		op := r.IntN(12)
		hist := 0
		if op == 0 { // chunk with history
			hist = []int{1, 5, 100, 3000, 32768, 40000}[r.IntN(6)]
			n = min(n, 20000)
		}
		data := skipSeqInput(r, last, hist+n, layout)
		skipSeqPos0(data)
		if layout == 5 && hist == 0 && len(last) >= 16 && n >= 200 && r.IntN(2) == 0 {
			// The input follows the last one in memory and starts with
			// repeats of its end: a position of the last input that passes
			// for one of this input gives a match the Go loops do not have.
			p := 8 + r.IntN(9)
			buf := append(append(make([]byte, 0, len(last)+n), last...), data...)
			data = buf[len(last):]
			for j := 0; j < 160; j++ {
				data[j] = last[len(last)-p+j%p]
			}
		}
		last = data
		st.calls++
		stored := skipStatsOf(c).skipped
		// (as the compressors decide it; a call stored whole runs none)
		biased := op != 3 && skip != SkipOff && !tune && c.hcBiased(len(data))
		var got, want []byte
		switch {
		case op <= 1: // CompressChunk, with or without history
			final := r.IntN(2) == 0
			dst := make([]byte, c.CompressChunkBound(n))
			rd := make([]byte, len(dst))
			got = dst[:c.CompressChunk(dst, data[:hist], data[hist:], final)]
			withDeflateAsm(false, func() { want = rd[:ref.CompressChunk(rd, data[:hist], data[hist:], final)] })
			if !bytes.Equal(got, want) {
				fail(i, fmt.Sprintf("chunk hist %d final %v", hist, final), n, got, want)
			}
		case op == 2: // short output buffer
			capn := r.IntN(max(1, n/2) + 1)
			dst := make([]byte, capn)
			rd := make([]byte, capn)
			got = dst[:c.Compress(dst, data)]
			withDeflateAsm(false, func() { want = rd[:ref.Compress(rd, data)] })
			if !bytes.Equal(got, want) {
				fail(i, "short dst", n, got, want)
			}
		case op == 3: // the reused compressor itself with the Go loops
			dst := make([]byte, c.CompressBound(n))
			rd := make([]byte, len(dst))
			withDeflateAsm(false, func() {
				got = dst[:c.Compress(dst, data)]
				want = rd[:ref.Compress(rd, data)]
			})
			if !bytes.Equal(got, want) {
				fail(i, "go on reused", n, got, want)
			}
		default:
			dst := make([]byte, c.CompressBound(n))
			rd := make([]byte, len(dst))
			if op == 4 {
				got = c.AppendCompress(dst[:0], data)
			} else {
				got = dst[:c.Compress(dst, data)]
			}
			withDeflateAsm(false, func() { want = rd[:ref.Compress(rd, data)] })
			if !bytes.Equal(got, want) {
				fail(i, "compress vs go", n, got, want)
			}
			if r.IntN(4) == 0 {
				f := mustCompressor(t, level)
				f.SetSkipIncompressibleMode(skip)
				f.SetSmallInputTuning(tune)
				fd := make([]byte, len(dst))
				if fgot := fd[:f.Compress(fd, data)]; !bytes.Equal(got, fgot) {
					fail(i, "compress vs fresh asm", n, got, fgot)
				}
			}
			if skipStatsOf(c).skipped == stored && !tune {
				od := make([]byte, len(dst))
				if ogot := od[:off.Compress(od, data)]; !bytes.Equal(got, ogot) {
					fail(i, "nothing stored vs shortcut off", n, got, ogot)
				}
				st.cmpOff++
				if ld {
					recs = append(recs, ldBatchRec{level: level, capBytes: -1, data: data})
					gots = append(gots, bytes.Clone(got))
					recOp = append(recOp, i)
				}
			}
		}
		if biased {
			st.biased++
		}
		if d := skipStatsOf(c).skipped - stored; d > 0 {
			st.stored++
			if biased && d < n {
				st.biasedStored++
			}
		}
	}
	if ld {
		cw := ldCompressBatch(t, recs)
		for j := range recs {
			st.cmpC++
			if !bytes.Equal(gots[j], cw[j]) {
				fail(recOp[j], "nothing stored vs libdeflate", len(recs[j].data), gots[j], cw[j])
			}
		}
	}
	return st
}

// TestHcSkipModeSequenceMatchesGo: with SetSkipIncompressibleMode on,
// levels 2..9 take the biased runs and leave hash3 out as without it, and
// every call of a long random series on a reused compressor (hcSkipSeq)
// still gives the output of the Go loops with the same mode: inputs that
// are compressible, incompressible and mixed, lengths around hcBiasMax, the
// look-ahead grids and the window size, Compress, AppendCompress and
// CompressChunk.
func TestHcSkipModeSequenceMatchesGo(t *testing.T) {
	ops := 1200
	if testing.Short() {
		ops = 300
	}
	for _, mode := range []SkipMode{SkipSafe, SkipFast} {
		for level := 2; level <= 9; level++ {
			st := hcSkipSeq(t, mode, level, ops, false)
			t.Logf("mode %d level %d: %+v", mode, level, st)
			if st.stored == 0 || st.cmpOff == 0 {
				t.Errorf("mode %d level %d: no call stored a part of its input, or none stored nothing: %+v", mode, level, st)
			}
			if !hcBiasAsm {
				continue
			}
			if st.biased == 0 {
				t.Errorf("mode %d level %d: no call with the shortcut on left a bias", mode, level)
			}
			if mode == SkipFast && st.biasedStored == 0 {
				t.Errorf("mode %d level %d: no biased run stored a part of its input", mode, level)
			}
		}
	}
}

// TestHcSkipModeSequenceMatchLibdeflate: the calls of such a series in
// which nothing is stored give libdeflate's output.
func TestHcSkipModeSequenceMatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	ops := 600
	if testing.Short() {
		ops = 150
	}
	for _, mode := range []SkipMode{SkipSafe, SkipFast} {
		for level := 2; level <= 9; level++ {
			if st := hcSkipSeq(t, mode, level, ops, true); st.cmpC == 0 {
				t.Errorf("mode %d level %d: nothing compared with libdeflate", mode, level)
			}
		}
	}
}
