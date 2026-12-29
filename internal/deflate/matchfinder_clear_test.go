package deflate

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

// sparseClearSizes are input sizes around every threshold the sparse reset
// depends on: the passthrough sizes, the sparse reset limits and the
// window size, plus small sizes typical of the workloads it is for.
var sparseClearSizes = []int{
	0, 4, 5, 8, 9, 30, 56, 60, 64, 100, 300, 1000, 1500, 2048, 3000, 4096, 5000, 8191, 8192, 12000,
	htSparseClearMax - 1, htSparseClearMax, htSparseClearMax + 1,
	hcSparseClearMax - 1, hcSparseClearMax, hcSparseClearMax + 1,
	btSparseClearMax - 1, btSparseClearMax, btSparseClearMax + 1,
	20000, matchfinderWindowSize - 1, matchfinderWindowSize, matchfinderWindowSize + 1, 40000, 70000,
}

// jsonLikeInput builds n bytes of OpenRTB-like JSON (repeated keys,
// varying values), the kind of input the sparse reset speeds up.
func jsonLikeInput(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 0x6a73))
	keys := []string{"id", "imp", "banner", "w", "h", "bidfloor", "site", "domain", "page", "device", "ua", "ip",
		"geo", "country", "user", "ext", "tmax", "cur", "at", "app", "bundle", "publisher"}
	var b bytes.Buffer
	b.WriteByte('{')
	for b.Len() < n {
		fmt.Fprintf(&b, "%q:", keys[r.IntN(len(keys))])
		switch r.IntN(3) {
		case 0:
			fmt.Fprintf(&b, "%d,", r.IntN(100000))
		case 1:
			fmt.Fprintf(&b, "\"%x\",", r.Uint64())
		default:
			fmt.Fprintf(&b, "{\"w\":%d,\"h\":%d},", r.IntN(1000), r.IntN(1000))
		}
	}
	return b.Bytes()[:n]
}

// sparseClearInputs returns a sequence of inputs of the sizes above in a
// shuffled order (so that small inputs follow small and large ones), with
// contents drawn from a few families that share bytes between inputs (so
// that a stale bucket entry would be hit and change the output).
func sparseClearInputs() [][]byte {
	r := rand.New(rand.NewPCG(7, 11))
	var ins [][]byte
	for rep := range 3 {
		sizes := append([]int(nil), sparseClearSizes...)
		r.Shuffle(len(sizes), func(i, j int) { sizes[i], sizes[j] = sizes[j], sizes[i] })
		for i, n := range sizes {
			var in []byte
			switch (i + rep) % 5 {
			case 0, 1:
				in = jsonLikeInput(uint64(i%3), n) // a few seeds: shared prefixes
			case 2:
				in = structuredInput(uint64(i%2), n)
			case 3:
				in = bytes.Repeat([]byte("abcabcabd"), n/9+1)[:n]
			default:
				in = make([]byte, n)
				for k := range in {
					in[k] = byte(r.Uint32())
				}
			}
			ins = append(ins, in)
		}
	}
	return ins
}

// checkSparseClean fails if c's matchfinder state is marked clean but a
// hash table entry is not MATCHFINDER_INITVAL.
func checkSparseClean(t *testing.T, c *Compressor, what string) {
	t.Helper()
	var clean bool
	var tabs [][]mfPos
	switch {
	case c.pf != nil:
		clean, tabs = c.pf.mfClean, [][]mfPos{c.pf.htMf.hashTab[:]}
	case c.pg != nil:
		clean, tabs = c.pg.mfClean, [][]mfPos{c.pg.hcMf.hash3Tab[:], c.pg.hcMf.hash4Tab[:]}
	case c.pnState != nil:
		clean, tabs = c.pnState.mfClean, [][]mfPos{c.pnState.btMf.hash3Tab[:], c.pnState.btMf.hash4Tab[:]}
	}
	if !clean {
		return
	}
	for ti, tab := range tabs {
		for i, v := range tab {
			if v != matchfinderInitval {
				t.Fatalf("%s: marked clean but table %d entry %d = %d", what, ti, i, v)
			}
		}
	}
}

// A Compressor reused over inputs of every size (small ones get the sparse
// reset, large ones the full init) gives each input the output of a fresh
// Compressor, at every level, with and without SetSkipIncompressible, and
// its tables are all MATCHFINDER_INITVAL whenever it marks them clean. The
// assembly loops and the Go ones are both checked.
func TestSparseClearReuseMatchesFresh(t *testing.T) {
	ins := sparseClearInputs()
	for _, asm := range []bool{true, false} {
		for level := 1; level <= 12; level++ {
			for _, skip := range []bool{false, true} {
				name := fmt.Sprintf("asm=%v/level%d/skip=%v", asm, level, skip)
				withDeflateAsm(asm, func() {
					t.Run(name, func(t *testing.T) {
						reused := mustCompressor(t, level)
						reused.SetSkipIncompressible(skip)
						var got, want []byte
						cleanRuns := 0
						for i, in := range ins {
							if level >= 10 && len(in) > 40000 && i%2 == 1 {
								continue // keep the slowest levels' run time down
							}
							got = append(got[:0], make([]byte, reused.CompressBound(len(in)))...)
							want = append(want[:0], make([]byte, len(got))...)
							fresh := mustCompressor(t, level)
							fresh.SetSkipIncompressible(skip)
							n := reused.Compress(got, in)
							m := fresh.Compress(want, in)
							if n != m || !bytes.Equal(got[:n], want[:m]) {
								t.Fatalf("input %d (%d bytes): reused compressor gave %d bytes, fresh %d (or different bytes)",
									i, len(in), n, m)
							}
							what := fmt.Sprintf("input %d (%d bytes)", i, len(in))
							checkSparseClean(t, reused, what)
							if reused.pf != nil && reused.pf.mfClean || reused.pg != nil && reused.pg.mfClean ||
								reused.pnState != nil && reused.pnState.mfClean {
								cleanRuns++
							}
						}
						// (With the assembly loops, levels 2..9 run small
						// inputs biased instead, matchfinder_bias.go.)
						if cleanRuns == 0 && !(hcBiasAsm && asm && reused.pg != nil) {
							t.Fatal("no run used the sparse reset")
						}
					})
				})
			}
		}
	}
}

// The same for CompressChunk with histories (the streaming Writer and
// dictionary paths), final and non-final, the history and src adjacent in
// one buffer or not.
func TestSparseClearChunkReuseMatchesFresh(t *testing.T) {
	ins := sparseClearInputs()
	hists := []int{0, 1, 4, 100, 3000, 12000, matchfinderWindowSize - 10, matchfinderWindowSize}
	for _, asm := range []bool{true, false} {
		for level := 1; level <= 12; level++ {
			name := fmt.Sprintf("asm=%v/level%d", asm, level)
			withDeflateAsm(asm, func() {
				t.Run(name, func(t *testing.T) {
					reused := mustCompressor(t, level)
					var got, want, buf []byte
					for i, src := range ins {
						if len(src) > 20000 && (level >= 10 || i%3 != 0) {
							continue // the large sizes are covered above
						}
						h := hists[i%len(hists)]
						history := ins[(i+1)%len(ins)]
						history = history[:min(h, len(history))]
						final := i%2 == 0
						if i%4 < 2 { // adjacent in one buffer
							buf = append(append(buf[:0], history...), src...)
							history, src = buf[:len(history)], buf[len(history):]
						}
						bound := reused.CompressChunkBound(len(src))
						got = append(got[:0], make([]byte, bound)...)
						want = append(want[:0], make([]byte, bound)...)
						reused.SetSkipIncompressible(i%5 == 0)
						fresh := mustCompressor(t, level)
						fresh.SetSkipIncompressible(i%5 == 0)
						n := reused.CompressChunk(got, history, src, final)
						m := fresh.CompressChunk(want, history, src, final)
						if n != m || !bytes.Equal(got[:n], want[:m]) {
							t.Fatalf("input %d (%d bytes, history %d, final %v): reused compressor gave %d bytes, fresh %d "+
								"(or different bytes)", i, len(src), len(history), final, n, m)
						}
						checkSparseClean(t, reused, fmt.Sprintf("input %d", i))
					}
				})
			})
		}
	}
}

// A Compressor reused with SetSmallInputTuning toggled between inputs (on
// levels 1..4 a small input then hashes with lower orders and empties only
// the buckets it uses, but only with SkipSafe, which every third input of
// CompressChunk gets here: otherwise levels 1..6 have their own searches; on
// levels 7..12 the option has no effect) gives each
// input the output of a fresh Compressor with the same setting, through
// Compress and CompressChunk (with and without history), and its tables
// are all MATCHFINDER_INITVAL across their full size whenever it marks them
// clean. The assembly loops and the Go ones are both checked.
func TestSparseClearSmallInputMix(t *testing.T) {
	r := rand.New(rand.NewPCG(23, 29))
	type step struct {
		in    []byte
		hist  int
		on    bool
		final bool
	}
	var steps []step
	for i := range 160 {
		n := 1 + r.IntN(70000)
		if i%2 == 0 {
			n = 1 + r.IntN(5000) // more inputs the sparse reset applies to
		}
		var in []byte
		switch r.IntN(4) {
		case 0, 1:
			in = jsonLikeInput(uint64(r.IntN(3)), n) // a few seeds: shared prefixes
		case 2:
			in = structuredInput(uint64(r.IntN(2)), n)
		default:
			in = bytes.Repeat([]byte("abcabcabd"), n/9+1)[:n]
		}
		h := 0
		if r.IntN(2) == 0 {
			h = r.IntN(min(n, 32768) + 1)
		}
		steps = append(steps, step{in: in, hist: h, on: r.IntN(2) == 0, final: r.IntN(2) == 0})
	}
	for _, asm := range []bool{true, false} {
		for level := 1; level <= 12; level++ {
			for _, chunk := range []bool{false, true} {
				name := fmt.Sprintf("asm=%v/level%d/chunk=%v", asm, level, chunk)
				withDeflateAsm(asm, func() {
					t.Run(name, func(t *testing.T) {
						reused := mustCompressor(t, level)
						var got, want []byte
						cleanRuns, smallCleanRuns := 0, 0
						for i, st := range steps {
							if level >= 10 && len(st.in) > 12000 && i%2 == 1 {
								continue // keep the slowest levels' run time down
							}
							reused.SetSmallInputTuning(st.on)
							fresh := mustCompressor(t, level)
							fresh.SetSmallInputTuning(st.on)
							safe := chunk && i%3 == 0
							reused.SetSkipIncompressible(safe)
							fresh.SetSkipIncompressible(safe)
							var n, m int
							if chunk {
								history, src := st.in[:st.hist], st.in[st.hist:]
								bound := reused.CompressChunkBound(len(src))
								got = append(got[:0], make([]byte, bound)...)
								want = append(want[:0], make([]byte, bound)...)
								n = reused.CompressChunk(got, history, src, st.final)
								m = fresh.CompressChunk(want, history, src, st.final)
							} else {
								bound := reused.CompressBound(len(st.in))
								got = append(got[:0], make([]byte, bound)...)
								want = append(want[:0], make([]byte, bound)...)
								n = reused.Compress(got, st.in)
								m = fresh.Compress(want, st.in)
							}
							what := fmt.Sprintf("input %d (%d bytes, history %d, tuning %v)", i, len(st.in), st.hist, st.on)
							if n != m || !bytes.Equal(got[:n], want[:m]) {
								t.Fatalf("%s: reused compressor gave %d bytes, fresh %d (or different bytes)", what, n, m)
							}
							checkSparseClean(t, reused, what)
							switch {
							case reused.pf != nil && reused.pf.mfClean:
								cleanRuns++
								if reused.pf.runOrd != htMatchfinderHashOrder {
									smallCleanRuns++
								}
							case reused.pg != nil && reused.pg.mfClean:
								cleanRuns++
								if reused.pg.runB4 != hcMatchfinderHash4Order {
									smallCleanRuns++
								}
							case reused.pnState != nil && reused.pnState.mfClean:
								cleanRuns++
							}
						}
						// (With the assembly loops, levels 2..9 run the small
						// inputs of Compress biased instead,
						// matchfinder_bias.go.)
						if cleanRuns == 0 && !(hcBiasAsm && asm && reused.pg != nil && !chunk) {
							t.Fatal("no run used the sparse reset")
						}
						// (Levels 1 to 4 compress with the tuning on by their
						// own searches, compress_fastest_small.go and
						// compress_fast2.go to compress_fast4.go: only with
						// SkipSafe they use the lower orders.)
						if level <= 4 && chunk && smallCleanRuns == 0 {
							t.Fatal("no run with the lower orders used the sparse reset")
						}
					})
				})
			}
		}
	}
}

// BenchmarkSparseClear compares the full init of each matchfinder's hash
// tables with the sparse reset after inputs of several sizes (to place the
// *SparseClearMax limits).
func BenchmarkSparseClear(b *testing.B) {
	ht, hc, bt := new(htMatchfinder), new(hcMatchfinder), new(btMatchfinder)
	b.Run("ht/init", func(b *testing.B) {
		for b.Loop() {
			ht.init()
		}
	})
	b.Run("hc/init", func(b *testing.B) {
		for b.Loop() {
			hc.init()
		}
	})
	b.Run("bt/init", func(b *testing.B) {
		for b.Loop() {
			bt.init()
		}
	})
	for _, n := range []int{1 << 10, 4 << 10, 8 << 10, 12 << 10, 16 << 10, 24 << 10, 32<<10 - 1} {
		in := jsonLikeInput(1, n)
		b.Run(fmt.Sprintf("ht/sparse/%d", n), func(b *testing.B) {
			for b.Loop() {
				ht.clearBuckets(in, htMatchfinderHashOrder)
			}
		})
		b.Run(fmt.Sprintf("hc/sparse/%d", n), func(b *testing.B) {
			for b.Loop() {
				hc.clearBuckets(in, hcMatchfinderHash3Order, hcMatchfinderHash4Order)
			}
		})
		b.Run(fmt.Sprintf("bt/sparse/%d", n), func(b *testing.B) {
			for b.Loop() {
				bt.clearBuckets(in)
			}
		})
	}
}

// The sparse reset is used exactly up to each matchfinder's limit: a run
// over an input of the limit's size leaves the tables marked clean, one
// over a byte more does not (the limits only trade speed, so the tests
// above would not notice a moved one).
func TestSparseClearLimits(t *testing.T) {
	for _, tc := range []struct {
		level int
		max   int
	}{{1, htSparseClearMax}, {2, hcSparseClearMax}, {6, hcSparseClearMax}, {9, hcSparseClearMax}, {10, btSparseClearMax}} {
		for _, n := range []int{tc.max - 1, tc.max, tc.max + 1} {
			c := mustCompressor(t, tc.level)
			in := jsonLikeInput(1, n)
			// (Levels 2..9 with the Go loops: the assembly loops run
			// such inputs biased instead, matchfinder_bias.go.)
			withDeflateAsm(c.pg == nil, func() { c.Compress(make([]byte, c.CompressBound(n)), in) })
			var clean bool
			switch {
			case c.pf != nil:
				clean = c.pf.mfClean
			case c.pg != nil:
				clean = c.pg.mfClean
			default:
				clean = c.pnState.mfClean
			}
			if clean != (n <= tc.max) {
				t.Errorf("level %d, %d bytes: clean %v, want %v", tc.level, n, clean, n <= tc.max)
			}
			checkSparseClean(t, c, fmt.Sprintf("level %d, %d bytes", tc.level, n))
		}
	}
}
