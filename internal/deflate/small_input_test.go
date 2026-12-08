package deflate

import (
	"bytes"
	"fmt"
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
		12000, 16383, 16384, 16385, 20000, 40000}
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
				data := jsonLike(uint64(s), r.IntN(40000))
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
// Compress and in CompressChunk.
func TestSmallInputTuningAsmEquiv(t *testing.T) {
	sizes := []int{300, 1024, 1025, 1500, 2048, 2049, 3000, 4096, 4097, 6000, 8192, 8193, 12000, 16384}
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
