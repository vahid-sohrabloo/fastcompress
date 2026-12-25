package deflate

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
)

// reuseSeqSizes: input lengths around the limits of the hash chains
// compressors (the sparse reset, the block length limits, hcBiasMax).
var reuseSeqSizes = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 15, 16, 17, 18, 19, 20, 33, 64, 255, 256, 257, 258, 259, 260, 263,
	511, 512, 513, 2559, 2560, 2561, 4095, 4096, 4097, 4999, 5000, 5001, 9997, 9998, 9999, 10000, 10001, 10002}

// reuseSeqInput returns n bytes of one of several kinds (the last input
// again, whole or shifted; pieces of a shared pool; few or many different
// bytes, in turn or alone; periodic; random), so that successive inputs of
// a reused compressor share content and take every path of the hash chains
// compressors.
func reuseSeqInput(r *rand.Rand, pool, last []byte, n int) []byte {
	b := make([]byte, 0, n+64)
	switch r.IntN(10) {
	case 0: // the last input again, or shifted by a few bytes
		if len(last) > 0 {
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
			return b[:n]
		}
		fallthrough
	case 1, 2, 3:
		return biasTestInput(r, pool, n)
	case 4:
		return noH3TestInput(r, n)
	case 5: // periodic
		per := 1 + r.IntN(40)
		for i := 0; i < n; i++ {
			if i < per {
				b = append(b, byte(r.IntN(256)))
			} else {
				b = append(b, b[i-per])
			}
		}
		return b
	case 6: // random
		for i := 0; i < n; i++ {
			b = append(b, byte(r.IntN(256)))
		}
		return b
	case 7: // text, small alphabet, with pool pieces
		for len(b) < n {
			if r.IntN(8) == 0 {
				p := r.IntN(len(pool) - 30)
				b = append(b, pool[p:p+3+r.IntN(27)]...)
			} else {
				b = append(b, "etaoin shrdlu,.\n"[r.IntN(16)])
			}
		}
		return b[:n]
	case 8: // skewed bytes over many symbols (min_len 3, compressible), pool pieces
		for len(b) < n {
			if r.IntN(10) == 0 {
				p := r.IntN(len(pool) - 30)
				b = append(b, pool[p:p+3+r.IntN(27)]...)
			} else {
				b = append(b, byte(60+min(r.IntN(150), r.IntN(150), r.IntN(150))))
			}
		}
		return b[:n]
	default: // segments alternating text / skewed, short segments (block splits)
		text := r.IntN(2) == 0
		for len(b) < n {
			end := len(b) + 5000 + r.IntN(9000)
			for len(b) < end {
				if r.IntN(6) == 0 && len(b) > 10 {
					d := 1 + r.IntN(min(len(b), 33000))
					for range 3 + r.IntN(6) {
						b = append(b, b[len(b)-d])
					}
				} else if text {
					b = append(b, "etaoin shrdlu,.\n"[r.IntN(16)])
				} else {
					b = append(b, byte(60+min(r.IntN(150), r.IntN(150), r.IntN(150))))
				}
			}
			text = !text
		}
		return b[:n]
	}
}

// TestHcReuseSequenceMatchLibdeflate: levels 2..9 on one reused compressor
// give, for every call of a long random series, the output of a second
// compressor that runs the Go loops (never biased, always with hash3), and
// for the plain Compress calls libdeflate's. The series mixes Compress,
// AppendCompress, a short output buffer, CompressChunk with and without
// history, calls of the reused compressor itself with the Go loops, changes
// of SetSkipIncompressibleMode and SetSmallInputTuning, and lengths around
// hcBiasMax, the window size and the room a biased run has left: every kind
// of run then follows every other on the same hash tables (a biased run
// after one that is not must empty them first). Some calls are also
// compared with a new compressor's.
func TestHcReuseSequenceMatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	ops := 1500
	if testing.Short() {
		ops = 400
	}
	const seed = 1
	for level := 2; level <= 9; level++ {
		r := rand.New(rand.NewPCG(seed, uint64(level)))
		pool := make([]byte, 700)
		for i := range pool {
			pool[i] = byte(r.IntN(256))
		}
		c := mustCompressor(t, level)
		ref := mustCompressor(t, level)
		var st struct{ calls, cmpGo, cmpFresh, cmpC, biased, mism int }
		var last []byte
		var recs []ldBatchRec
		var gots [][]byte
		var recOp []int
		skip, tune := SkipOff, false
		fail := func(i int, what string, n int, a, b []byte) {
			st.mism++
			if st.mism <= 5 {
				t.Errorf("seed %d level %d op %d (%s, %d bytes, skip %d tune %v): %d vs %d bytes", seed, level, i, what, n, skip, tune,
					len(a), len(b))
			}
		}
		for i := 0; i < ops; i++ {
			// settings changes
			if r.IntN(40) == 0 {
				skip = SkipMode(r.IntN(3))
				if r.IntN(4) != 0 {
					skip = SkipOff
				}
				c.SetSkipIncompressibleMode(skip)
				ref.SetSkipIncompressibleMode(skip)
			}
			if r.IntN(60) == 0 {
				tune = !tune && r.IntN(3) == 0
				c.SetSmallInputTuning(tune)
				ref.SetSmallInputTuning(tune)
			}
			var n int
			switch k := r.IntN(20); {
			case k < 4:
				n = reuseSeqSizes[r.IntN(len(reuseSeqSizes))]
			case k < 6 && c.pg.hcLeft > 0: // around the room left below the window
				n = max(0, c.pg.hcLeft-1+r.IntN(3))
			case k < 8 && c.pg.rowLeft > 0:
				n = max(0, c.pg.rowLeft-1+r.IntN(3))
			case k < 9:
				n = r.IntN(120000)
			case k < 10:
				n = 32760 + r.IntN(20)
			case k < 14:
				n = r.IntN(2700)
			default:
				n = r.IntN(hcBiasMax + 600)
			}
			op := r.IntN(12)
			hist := 0
			if op == 0 { // chunk with history
				hist = []int{1, 5, 100, 3000, 32768, 40000}[r.IntN(6)]
				n = min(n, 20000)
			}
			data := reuseSeqInput(r, pool, last, hist+n)
			last = data
			st.calls++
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
				st.cmpGo++
				if r.IntN(3) == 0 {
					f := mustCompressor(t, level)
					f.SetSkipIncompressibleMode(skip)
					f.SetSmallInputTuning(tune)
					fd := make([]byte, len(dst))
					fgot := fd[:f.CompressChunk(fd, data[:hist], data[hist:], final)]
					if !bytes.Equal(got, fgot) {
						fail(i, "chunk vs fresh asm", n, got, fgot)
					}
					st.cmpFresh++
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
				st.cmpGo++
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
				st.cmpGo++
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
				st.cmpGo++
				if r.IntN(4) == 0 {
					f := mustCompressor(t, level)
					f.SetSkipIncompressibleMode(skip)
					f.SetSmallInputTuning(tune)
					fd := make([]byte, len(dst))
					fgot := fd[:f.Compress(fd, data)]
					if !bytes.Equal(got, fgot) {
						fail(i, "compress vs fresh asm", n, got, fgot)
					}
					st.cmpFresh++
				}
				if skip == SkipOff && !tune {
					recs = append(recs, ldBatchRec{level: level, capBytes: -1, data: data})
					gots = append(gots, bytes.Clone(got))
					recOp = append(recOp, i)
				}
			}
			if c.pg.hcLeft != 0 || c.pg.rowLeft != 0 {
				st.biased++
			}
		}
		cw := ldCompressBatch(t, recs)
		for j := range recs {
			st.cmpC++
			if !bytes.Equal(gots[j], cw[j]) {
				fail(recOp[j], "compress vs libdeflate", len(recs[j].data), gots[j], cw[j])
			}
		}
		t.Logf("level %d: %+v", level, st)
		if hcBiasAsm && st.biased == 0 {
			t.Errorf("level %d: no call left a bias", level)
		}
	}
}
