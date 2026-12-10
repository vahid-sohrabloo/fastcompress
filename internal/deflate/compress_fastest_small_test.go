package deflate

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"
)

// fsWords returns n bytes of 4-byte words from a dictionary of 16, each
// followed by a random byte: a match every 5 bytes, so that a 64 KiB input
// has more matches than the sequence store holds (several blocks).
func fsWords(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 7))
	var dict [16][4]byte
	for i := range dict {
		for j := range dict[i] {
			dict[i][j] = byte(r.Uint32())
		}
	}
	b := make([]byte, 0, n+5)
	for len(b) < n {
		b = append(b, dict[r.IntN(16)][:]...)
		b = append(b, byte(r.Uint32()))
	}
	return b[:n]
}

// fsInputs returns inputs of every size up to 400 bytes and of sizes around
// the edges up to past smallInputMax, of several kinds: JSON-like,
// structured, random, zeros, a 2-byte period and fsWords.
func fsInputs() [][]byte {
	kinds := func(seed uint64, n int) [][]byte {
		return [][]byte{jsonLike(seed, n), structuredInput(seed+100, n), randData(seed+200, n), make([]byte, n),
			bytes.Repeat([]byte("ab"), n/2+1)[:n], fsWords(seed+300, n)}
	}
	var ins [][]byte
	for n := range 400 {
		ins = append(ins, kinds(uint64(n), n)...)
	}
	for i, n := range []int{1000, 1500, 2048, 3000, 4096, 7000, 15000, 32767, 32768, 32769, 40000, 65535,
		smallInputMax, smallInputMax + 1, 100000} {
		ins = append(ins, kinds(uint64(1000+i), n)...)
	}
	return ins
}

// fsCompressor returns a level 1 compressor with the small-input tuning on.
func fsCompressor(t testing.TB) *Compressor {
	c := mustCompressor(t, 1)
	c.SetSmallInputTuning(true)
	return c
}

// usedSmall reports whether run (compressing with c) ran the small-input
// search (which advances the base).
func usedSmall(c *Compressor, run func()) bool {
	b := c.pf.fsBase
	run()
	return c.pf.fsBase != b
}

// Level 1 with the small-input tuning: every input decodes (with this
// package's decoder and compress/flate), the inputs it applies to take the
// small-input search, and the output of a compressor reused over all of
// them equals a fresh compressor's (the table entries of earlier calls are
// never used).
func TestFastestSmallRoundTrip(t *testing.T) {
	c := fsCompressor(t)
	for pass := range 2 {
		for i, in := range fsInputs() {
			var got []byte
			used := usedSmall(c, func() { got = compressAt(t, c, in) })
			if want := len(in) > c.maxPassthroughSize && len(in) <= smallInputMax; used != want {
				t.Fatalf("case %d (%d bytes): small-input search used %v, want %v", i, len(in), used, want)
			}
			if err := checkDecode(t, got, in); err != nil {
				t.Fatalf("pass %d case %d (%d bytes): %v", pass, i, len(in), err)
			}
			if pass == 1 {
				if fresh := compressAt(t, fsCompressor(t), in); !bytes.Equal(got, fresh) {
					t.Fatalf("case %d (%d bytes): reused compressor's output differs from a fresh one's", i, len(in))
				}
			}
		}
	}
}

// The inputs it does not apply to keep the level 1 path: with a history,
// with SetSkipIncompressible, larger than smallInputMax, with the tuning
// off (whose output is libdeflate's), and at other levels. A first
// CompressChunk without history takes it, final or not, with Compress's
// output when final.
func TestFastestSmallRouting(t *testing.T) {
	in := jsonLike(5, 3000)
	c := fsCompressor(t)
	dst := make([]byte, c.CompressChunkBound(len(in)))
	var n int
	if !usedSmall(c, func() { n = c.CompressChunk(dst, nil, in, true) }) {
		t.Fatal("CompressChunk without history: small-input search not used")
	}
	if !bytes.Equal(dst[:n], compressAt(t, c, in)) {
		t.Fatal("final CompressChunk without history differs from Compress")
	}
	if !usedSmall(c, func() { n = c.CompressChunk(dst, nil, in, false) }) {
		t.Fatal("non-final CompressChunk without history: small-input search not used")
	}
	// Non-final: no block is final. After it an empty final static block
	// (bits 1, 01 and the 7-bit end of block) must be the only final one.
	bs, err := walkBlocks(append(dst[:n:n], 3, 0))
	if err != nil {
		t.Fatal(err)
	}
	if last := bs[len(bs)-1]; len(bs) < 3 || last.btype != 1 || last.ulen != 0 {
		t.Fatalf("non-final CompressChunk: a block is final (blocks %v)", bs)
	}
	for i, b := range bs[:len(bs)-1] {
		if b.final {
			t.Fatalf("non-final CompressChunk: block %d of %d is final", i, len(bs))
		}
	}
	if usedSmall(c, func() { c.CompressChunk(dst, in[:1000], in[1000:], true) }) {
		t.Fatal("CompressChunk with history: small-input search used")
	}
	c.SetSkipIncompressible(true)
	if usedSmall(c, func() { compressAt(t, c, in) }) {
		t.Fatal("SetSkipIncompressible: small-input search used")
	}
	c.SetSkipIncompressible(false)
	if usedSmall(c, func() { compressAt(t, c, jsonLike(6, smallInputMax+1)) }) {
		t.Fatal("input larger than smallInputMax: small-input search used")
	}
	c.SetSmallInputTuning(false)
	if usedSmall(c, func() { compressAt(t, c, in) }) {
		t.Fatal("tuning off: small-input search used")
	}
	if c.pf.fsTab == nil {
		t.Fatal("table released when the tuning was turned off")
	}
	if !bytes.Equal(compressAt(t, c, in), compressAt(t, mustCompressor(t, 1), in)) {
		t.Fatal("tuning off after on: output differs from a compressor that never had it on")
	}
	// Only level 1 allocates the table, and only with the tuning on.
	if mustCompressor(t, 1).pf.fsTab != nil {
		t.Fatal("table allocated without the tuning")
	}
	for _, level := range []int{0, 2, 6, 12} {
		o := mustCompressor(t, level)
		o.SetSmallInputTuning(true)
		if o.pf != nil {
			t.Fatalf("level %d has level 1 state", level)
		}
	}
	h := NewHuffmanOnlyCompressor()
	h.SetSmallInputTuning(true)
	if err := checkDecode(t, compressAt(t, h, in), in); err != nil {
		t.Fatal(err)
	}
}

// The base wraps: past fsBaseMax the table is emptied and the base starts
// again at fsBaseMin. A first call at fsBaseMin left entries for the
// positions of an input; after the reset another input must not see them
// (an entry of the earlier input for a position before the current one
// would be taken as a candidate), so its output is a fresh compressor's.
func TestFastestSmallBaseReset(t *testing.T) {
	c := fsCompressor(t)
	in := jsonLike(9, 20000)
	want := compressAt(t, fsCompressor(t), in)
	compressAt(t, c, jsonLike(8, 2000)) // (positions mostly before those of the same bytes in in)
	c.pf.fsBase = fsBaseMax - 30000
	other := randData(10, 20000)
	compressAt(t, c, other)
	compressAt(t, c, other)
	if c.pf.fsBase <= fsBaseMax {
		t.Fatalf("base %d: the next call does not reset", c.pf.fsBase)
	}
	if got := compressAt(t, c, in); !bytes.Equal(got, want) {
		t.Fatal("after the reset: output differs from a fresh compressor's")
	}
	if c.pf.fsBase != fsBaseMin+uint32(len(in)) {
		t.Fatalf("base %d after the reset, want %d", c.pf.fsBase, fsBaseMin+len(in))
	}
	// White-box: entries in the range of the bases after the reset are
	// gone (one a later input would read as a position of its own).
	stale := uint32(fsBaseMin + 3*len(in))
	for i := range c.pf.fsTab {
		c.pf.fsTab[i] = stale
	}
	c.pf.fsBase = fsBaseMax + 1
	compressAt(t, c, in)
	if i := slices.Index(c.pf.fsTab[:], stale); i >= 0 {
		t.Fatalf("entry %d kept across the reset", i)
	}
}

// A too small output buffer gives 0 at every point of the output, also
// between the blocks of an input with more matches than the sequence store
// holds; the compressor then still gives the full output.
func TestFastestSmallOverflow(t *testing.T) {
	c := fsCompressor(t)
	for _, in := range [][]byte{fsWords(1, smallInputMax), jsonLike(2, 20000)} {
		full := compressAt(t, c, in)
		bs, err := walkBlocks(full)
		if err != nil {
			t.Fatal(err)
		}
		if len(in) == smallInputMax && len(bs) < 2 {
			t.Fatalf("%d blocks: the sequence store did not fill", len(bs))
		}
		for _, n := range []int{0, 1, 10, len(full) / 4, len(full) / 2, len(full) - 1} {
			if got := c.Compress(make([]byte, n), in); got != 0 {
				t.Fatalf("%d bytes, dst %d: Compress returned %d, want 0", len(in), n, got)
			}
		}
		dst := make([]byte, len(full))
		if n := c.Compress(dst, in); n != len(full) || !bytes.Equal(dst, full) {
			t.Fatalf("%d bytes: exact buffer gave %d bytes (or different ones)", len(in), n)
		}
	}
}

// FuzzFastestSmall: level 1 with the small-input tuning round-trips, and a
// compressor reused across the fuzz inputs gives a fresh one's output.
func FuzzFastestSmall(f *testing.F) {
	f.Add([]byte("hello, hello, hello, world"))
	f.Add(jsonLike(1, 3000))
	f.Add(fsWords(2, 20000))
	f.Add(bytes.Repeat([]byte("abcdabcxabcd"), 50))
	f.Add(randData(3, 500))
	c := fsCompressor(f)
	f.Fuzz(func(t *testing.T, in []byte) {
		got := compressAt(t, c, in)
		if err := checkDecode(t, got, in); err != nil {
			t.Fatalf("%d bytes: %v", len(in), err)
		}
		if fresh := compressAt(t, fsCompressor(t), in); !bytes.Equal(got, fresh) {
			t.Fatalf("%d bytes: reused compressor's output differs from a fresh one's", len(in))
		}
	})
}

// The output size on fixed inputs: a guard against unintended changes of
// the search (which still decode, so the other tests would not see them).
// Update the sizes when changing the search on purpose.
func TestFastestSmallGoldenSizes(t *testing.T) {
	c := fsCompressor(t)
	var got []int
	for i, n := range []int{1000, 3000, 10000, 40000, smallInputMax} {
		got = append(got, len(compressAt(t, c, jsonLike(uint64(500+i), n))),
			len(compressAt(t, c, structuredInput(uint64(600+i), n))))
	}
	want := []int{576, 211, 1418, 257, 4384, 2279, 16001, 9204, 26396, 14744}
	if !slices.Equal(got, want) {
		t.Fatalf("sizes %v, want %v", got, want)
	}
}

// An input whose fastSeqStoreLength-th match ends at the end of the input:
// the sequence store is then full exactly at the end, and the input is one
// final block with all of them (not followed by an empty block). Too small
// output buffers around its end give 0.
func TestFastestSmallStoreFullAtEnd(t *testing.T) {
	c := fsCompressor(t)
	words := fsWords(11, smallInputMax)
	tail := make([]byte, 40) // one match (distance 1) to the end
	for m := 40000; m < 42000; m++ {
		in := append(words[:m:m], tail...)
		full := compressAt(t, c, in)
		bs, err := walkBlocks(full)
		if err != nil {
			t.Fatal(err)
		}
		if bs[0].nmatch != fastSeqStoreLength || bs[0].ulen != len(in) {
			continue
		}
		if len(bs) != 1 || !bs[0].final {
			t.Fatalf("%d bytes: blocks %v, want one final block", len(in), bs)
		}
		if err := checkDecode(t, full, in); err != nil {
			t.Fatal(err)
		}
		for n := max(0, len(full)-16); n < len(full); n++ {
			if got := c.Compress(make([]byte, n), in); got != 0 {
				t.Fatalf("%d bytes, dst %d: Compress returned %d, want 0", len(in), n, got)
			}
		}
		return
	}
	t.Fatal("no input found whose sequence store fills at its end")
}
