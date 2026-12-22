package deflate

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// jsonLike returns n bytes of compact JSON shaped like an OpenRTB bid
// request: a fixed vocabulary of keys, nested objects and arrays, and
// values drawn from small sets or random (ids, prices).
func jsonLike(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 11))
	keys := []string{"id", "imp", "banner", "w", "h", "format", "bidfloor", "bidfloorcur", "site", "domain",
		"page", "publisher", "device", "ua", "ip", "geo", "country", "city", "user", "buyeruid", "ext",
		"prebid", "bidder", "tagid", "secure", "tmax", "cur", "regs", "gdpr", "consent", "schain", "nodes"}
	strs := []string{"USD", "EUR", "example.com", "https://www.example.com/news/article", "Mozilla/5.0 (X11; Linux x86_64)",
		"DEU", "Berlin", "appnexus", "rubicon", "pubmatic", "openx", "1.0", "true"}
	var b bytes.Buffer
	var val func(depth int)
	val = func(depth int) {
		switch k := r.IntN(10); {
		case k < 3 && depth < 4:
			b.WriteByte('{')
			for i := range 1 + r.IntN(5) {
				if i > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "%q:", keys[r.IntN(len(keys))])
				val(depth + 1)
			}
			b.WriteByte('}')
		case k < 4 && depth < 4:
			b.WriteByte('[')
			for i := range 1 + r.IntN(3) {
				if i > 0 {
					b.WriteByte(',')
				}
				val(depth + 1)
			}
			b.WriteByte(']')
		case k < 6:
			fmt.Fprintf(&b, "%q", strs[r.IntN(len(strs))])
		case k < 8:
			fmt.Fprintf(&b, "%d", r.IntN(2000))
		default:
			fmt.Fprintf(&b, "\"%016x-%08x\"", r.Uint64(), r.Uint32())
		}
	}
	for b.Len() < n {
		val(0)
	}
	return b.Bytes()[:n]
}

// smallInputCases are the inputs of the small-input tests: JSON-like,
// structured and random data of sizes around the order steps and
// smallInputMax.
func smallInputCases() [][]byte {
	sizes := []int{1, 5, 40, 60, 300, 1000, 1024, 1025, 2048, 2049, 3000, 4096, 4097, 6000, 8192, 8193,
		12000, 16383, 16384, 16385, 20000, 32768, 32769, 40000, 65536, 65537}
	var cases [][]byte
	for i, n := range sizes {
		cases = append(cases, jsonLike(uint64(i), n), structuredInput(uint64(i)+900, n), randData(uint64(i)+50, n),
			make([]byte, n))
	}
	return cases
}

// With the small-input tuning on, every level's output decodes to the
// input, in Compress and in CompressChunk (with histories), alone and with
// SetSkipIncompressible.
func TestSmallInputTuningRoundTrip(t *testing.T) {
	cases := smallInputCases()
	for _, level := range []int{HuffmanOnly, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		for _, skip := range []bool{false, true} {
			c := newChunkCompressor(t, level)
			c.SetSmallInputTuning(true)
			c.SetSkipIncompressible(skip)
			if !c.SmallInputTuning() {
				t.Fatal("SmallInputTuning() = false after SetSmallInputTuning(true)")
			}
			for i, in := range cases {
				if err := checkDecode(t, compressAt(t, c, in), in); err != nil {
					t.Fatalf("level %d skip %v case %d (%d bytes): %v", level, skip, i, len(in), err)
				}
			}
			r := rand.New(rand.NewPCG(uint64(level+20), 3))
			for s := range 6 {
				data := jsonLike(uint64(s), r.IntN(70000))
				if err := checkDecode(t, chunkStream(t, c, r, data), data); err != nil {
					t.Fatalf("level %d skip %v chunks seed %d: %v", level, skip, s, err)
				}
			}
		}
	}
}

// With the tuning off, also after it was on, the output is the same as a
// compressor's that never had it on (whose output is libdeflate's, as the
// differential tests check). Compressing with it on in between must leave
// no state that changes a later call with it off.
func TestSmallInputTuningOffUnchanged(t *testing.T) {
	cases := smallInputCases()
	for level := 0; level <= 12; level++ {
		ref := mustCompressor(t, level)
		c := mustCompressor(t, level)
		for i, in := range cases {
			want := compressAt(t, ref, in)
			c.SetSmallInputTuning(true)
			compressAt(t, c, cases[(i+7)%len(cases)])
			c.SetSmallInputTuning(false)
			if got := compressAt(t, c, in); !bytes.Equal(got, want) {
				t.Fatalf("level %d case %d (%d bytes): output with the tuning off after on differs", level, i, len(in))
			}
		}
	}
}

// TestSmallInputTuningSizes prints the compressed size of the corpus in
// $SMALLINPUT_CORPUS (directories of files) at levels 1..4 with the tuning
// off and on, for the order offsets in $SMALLINPUT_BIASES ("ht,hc4;...").
// A measurement, not a check: skipped without the variable.
func TestSmallInputTuningSizes(t *testing.T) {
	dir := os.Getenv("SMALLINPUT_CORPUS")
	if dir == "" {
		t.Skip("SMALLINPUT_CORPUS not set")
	}
	buckets, _ := filepath.Glob(filepath.Join(dir, "*"))
	biases := [][2]int{{smallHTBias, smallHC4Bias}}
	if s := os.Getenv("SMALLINPUT_BIASES"); s != "" {
		biases = nil
		for _, f := range bytes.Split([]byte(s), []byte(";")) {
			var b [2]int
			for i, x := range bytes.Split(f, []byte(",")) {
				b[i], _ = strconv.Atoi(string(x))
			}
			biases = append(biases, b)
		}
	}
	defer func(a, b int) { smallHTBias, smallHC4Bias = a, b }(smallHTBias, smallHC4Bias)
	for _, bd := range buckets {
		files, _ := filepath.Glob(filepath.Join(bd, "*"))
		var ins [][]byte
		raw := 0
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			ins = append(ins, b)
			raw += len(b)
		}
		for level := 1; level <= 4; level++ {
			size := func(on bool) int {
				c := mustCompressor(t, level)
				c.SetSmallInputTuning(on)
				n := 0
				for _, in := range ins {
					n += len(compressAt(t, c, in))
				}
				return n
			}
			off := size(false)
			line := fmt.Sprintf("%-10s L%d off %.3f%%", filepath.Base(bd), level, 100*float64(off)/float64(raw))
			for _, b := range biases {
				smallHTBias, smallHC4Bias = b[0], b[1]
				on := size(true)
				line += fmt.Sprintf(" | %d,%d %.3f%% (%+.2f%%)", b[0], b[1], 100*float64(on)/float64(raw),
					100*(float64(on)/float64(off)-1))
			}
			t.Log(line)
		}
	}
}

// The small-input assembly variants (fastestLoopNAsm, greedyLoopNAsm) give
// the same output as the Go loops, at every order they are used for, in
// Compress and in CompressChunk (above 32 KiB with window slides).
func TestSmallInputTuningAsmEquiv(t *testing.T) {
	sizes := []int{300, 1024, 1025, 1500, 2048, 2049, 3000, 4096, 4097, 6000, 8192, 8193, 12000, 16384,
		16385, 24000, 32768, 32769, 40000, 65536}
	for level := 1; level <= 4; level++ {
		c := mustCompressor(t, level)
		c.SetSmallInputTuning(true)
		for i, n := range sizes {
			for k, in := range [][]byte{jsonLike(uint64(i), n), structuredInput(uint64(i)+300, n), randData(uint64(i), n)} {
				var ref, got []byte
				var start, mf hcMatchfinder
				if c.pg != nil {
					poisonNextTab(&c.pg.hcMf)
					start = c.pg.hcMf
				}
				withDeflateAsm(false, func() { ref = compressAt(t, c, in) })
				if c.pg != nil {
					mf = c.pg.hcMf
					c.pg.hcMf = start
				}
				withDeflateAsm(true, func() { got = compressAt(t, c, in) })
				if !bytes.Equal(ref, got) {
					t.Fatalf("level %d size %d input %d: assembly output differs from the Go loop's", level, n, k)
				}
				// The matchfinder too (both runs start from the same tables,
				// next_tab poisoned, so a missed next_tab store shows).
				if c.pg != nil && c.pg.hcMf != mf {
					t.Fatalf("level %d size %d input %d: assembly matchfinder tables differ from the Go loop's", level, n, k)
				}
				h := min(n/3, 2000)
				if n > 16384 {
					h = n / 3 // above 32 KiB the window slides after the history
				}
				dst := make([]byte, c.CompressChunkBound(n-h))
				var a, b int
				withDeflateAsm(false, func() { a = c.CompressChunk(dst, in[:h], in[h:], true); ref = bytes.Clone(dst[:a]) })
				withDeflateAsm(true, func() { b = c.CompressChunk(dst, in[:h], in[h:], true) })
				if !bytes.Equal(ref, dst[:b]) {
					t.Fatalf("level %d size %d input %d: CompressChunk assembly output differs from the Go loop's", level, n, k)
				}
			}
		}
	}
}

// TestSmallInputChunkSlideAsm: CompressChunk with a history and the
// small-input tuning on (levels 2..4) gives the Go loop's output and
// tables with the assembly (checkGreedyAsm: the same starting state,
// next_tab poisoned) when the window slides right after the history is
// primed: after a 32 KiB history (the first search slides), and after one
// 100 bytes short of a window followed by a match of 100..258 bytes, whose
// positions left out by the insert limit cross the slide.
func TestSmallInputChunkSlideAsm(t *testing.T) {
	e := newGreedyAsmEnv(t, 64<<10)
	for i := range 3 {
		e.refC[i].SetSmallInputTuning(true)
		e.asmC[i].SetSmallInputTuning(true)
	}
	for i, n := range []int{32769, 33000, 65536} {
		for _, in := range [][]byte{jsonLike(uint64(i), n), structuredInput(uint64(i)+300, n), randData(uint64(i), n)} {
			for level := 2; level <= 4; level++ {
				checkGreedyAsm(t, e, level, in[:matchfinderWindowSize], in[matchfinderWindowSize:], true)
			}
		}
	}
	const h = matchfinderWindowSize - 100
	b := randData(7, h+2000)
	for l := 100; l <= 258; l++ {
		in := bytes.Clone(b)
		copy(in[h:h+l], in[h-1000:])
		in[h+l] = in[h-1000+l] + 1
		for level := 2; level <= 4; level++ {
			checkGreedyAsm(t, e, level, in[:h], in[h:], true)
		}
	}
}

// TestSmallInputSlideSkip: a match whose positions left out by the insert
// limit (levels 2..4, hash4 order 15: 32 KiB and more) span the first window
// slide, of every length near the limit and longer, starting from a few
// bytes before the slide falls in its inserted positions to just after it
// falls past its end. The assembly gives the Go loop's output and tables
// (from the same tables, next_tab poisoned), the output decodes, and the
// window has slid when the search continues: a repeat of bytes from after
// the slide, later on, is still found (without the slide its positions
// would be stored as out of range, and the repeat cost as much as the same
// bytes at random).
func TestSmallInputSlideSkip(t *testing.T) {
	const n = matchfinderWindowSize + 1500
	r := rand.New(rand.NewPCG(97, 5))
	base := make([]byte, n)
	for i := range base {
		base[i] = byte(r.Uint32())
	}
	lens := []int{3, 33, 34, 35, 40, 65, 66, 100, 258}
	if testing.Short() {
		lens = []int{3, 34, 66, 258}
	}
	cs := []*Compressor{mustCompressor(t, 2), mustCompressor(t, 3), mustCompressor(t, 4)}
	for _, c := range cs {
		c.SetSmallInputTuning(true)
		if b3, b4 := c.hcHashOrders(n); b4 != 15 || c.smallMaxInsert(n, b4) == math.MaxUint32 {
			t.Fatalf("level %d: hash orders %d / %d, insert limit %d: not the case tested", c.Level(), b3, b4,
				c.smallMaxInsert(n, b4))
		}
	}
	// The same through CompressChunk, with the history ending 50 bytes
	// before the match.
	e := newGreedyAsmEnv(t, n)
	for i := range 3 {
		e.refC[i].SetSmallInputTuning(true)
		e.asmC[i].SetSmallInputTuning(true)
	}
	b := make([]byte, n)
	for _, l := range lens {
		for p := matchfinderWindowSize - l - 2; p <= matchfinderWindowSize+2; p++ {
			copy(b, base)
			copy(b[p:p+l], b[p-1000:])
			b[p+l] = b[p-1000+l] + 1
			// The repeat: 300 bytes from 400 back, well after the slide.
			q := matchfinderWindowSize + 900
			noRepeat := bytes.Clone(b)
			copy(b[q:q+300], b[q-400:])
			for _, c := range cs {
				var ref, got []byte
				poisonNextTab(&c.pg.hcMf)
				start := c.pg.hcMf
				withDeflateAsm(false, func() { ref = compressAt(t, c, b) })
				mf := c.pg.hcMf
				c.pg.hcMf = start
				withDeflateAsm(true, func() { got = compressAt(t, c, b) })
				if !bytes.Equal(ref, got) || c.pg.hcMf != mf {
					t.Fatalf("level %d, match of %d at %d: assembly output or tables differ", c.Level(), l, p)
				}
				if err := checkDecode(t, got, b); err != nil {
					t.Fatalf("level %d, match of %d at %d: %v", c.Level(), l, p, err)
				}
				for _, asm := range []bool{false, true} {
					if c.Level() <= 4 {
						break // Compress uses compress_fast2.go to compress_fast4.go; CompressChunk is checked below
					}
					var without []byte
					withDeflateAsm(asm, func() { without = compressAt(t, c, noRepeat) })
					if len(without)-len(got) < 200 {
						t.Fatalf("level %d (asm %v), match of %d at %d: the repeat after the slide saved %d bytes",
							c.Level(), asm, l, p, len(without)-len(got))
					}
				}
			}
			for level := 2; level <= 4; level++ {
				checkGreedyAsm(t, e, level, b[:p-50], b[p-50:], true)
			}
		}
	}
}
