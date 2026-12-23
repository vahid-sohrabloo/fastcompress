package deflate

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"testing"
)

// f2Words is fsWords with 6-byte words, which the 6-byte hash finds (a match
// every 7 bytes: more than the sequence store holds in 64 KiB).
func f2Words(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 7))
	var dict [16][6]byte
	for i := range dict {
		for j := range dict[i] {
			dict[i][j] = byte(r.Uint32())
		}
	}
	b := make([]byte, 0, n+7)
	for len(b) < n {
		b = append(b, dict[r.IntN(16)][:]...)
		b = append(b, byte(r.Uint32()))
	}
	return b[:n]
}

// fastLevelsOwn are the levels with a search of their own with the
// small-input tuning in compress_fast2.go to compress_fast5.go.
var fastLevelsOwn = []int{2, 3, 4, 5, 6}

// f2Compressor returns a compressor at level (2 or 3) with the small-input
// tuning on.
func f2Compressor(t testing.TB, level int) *Compressor {
	c := mustCompressor(t, level)
	c.SetSmallInputTuning(true)
	return c
}

// f2Fill sets every entry of c's table to v.
func f2Fill(c *Compressor, v uint32) {
	if c.pg.f2Tab != nil {
		for i := range c.pg.f2Tab {
			c.pg.f2Tab[i] = v
		}
	}
	if c.pg.f3Tab != nil {
		for i := range c.pg.f3Tab {
			c.pg.f3Tab[i] = [2]uint32{v, v}
		}
	}
	if c.pg.f5Long != nil {
		for i := range c.pg.f5Long {
			c.pg.f5Short[i] = v
			c.pg.f5Long[i] = [2]uint32{v, v}
		}
	}
}

// f2Has reports whether an entry of c's table is v.
func f2Has(c *Compressor, v uint32) bool {
	if c.pg.f2Tab != nil && slices.Contains(c.pg.f2Tab[:], v) {
		return true
	}
	if c.pg.f3Tab != nil {
		for _, b := range c.pg.f3Tab {
			if b[0] == v || b[1] == v {
				return true
			}
		}
	}
	if c.pg.f5Long != nil {
		if slices.Contains(c.pg.f5Short[:], v) {
			return true
		}
		for _, b := range c.pg.f5Long {
			if b[0] == v || b[1] == v {
				return true
			}
		}
	}
	return false
}

// Levels 2 and 3 with the tuning use compress_fast2.go and compress_fast3.go for the inputs of
// fsInputs: each round-trips, a reused compressor gives a fresh one's
// output, and the base advances by the length of each input searched.
func TestFast2RoundTrip(t *testing.T) {
	for _, level := range fastLevelsOwn {
		testFast2RoundTrip(t, level)
	}
}

func testFast2RoundTrip(t *testing.T, level int) {
	c := f2Compressor(t, level)
	for _, in := range append(fsInputs(), jsonLike(5, 300000), f2Words(6, 200000)) {
		b := c.pg.f2Base
		got := compressAt(t, c, in)
		if err := checkDecode(t, got, in); err != nil {
			t.Fatalf("%d bytes: %v", len(in), err)
		}
		// (Inputs up to maxPassthroughSize are output as literals.)
		if len(in) > max(fsMinInput, int(c.maxPassthroughSize)) && c.pg.f2Base-b != uint32(len(in)) {
			t.Fatalf("level %d, %d bytes: base advanced by %d, want %d", level, len(in), c.pg.f2Base-b, len(in))
		}
		if len(in) > 1000 && len(in)%7 == 0 {
			if fresh := compressAt(t, f2Compressor(t, level), in); !bytes.Equal(got, fresh) {
				t.Fatalf("%d bytes: reused compressor's output differs from a fresh one's", len(in))
			}
		}
	}
}

// The base wraps as at level 1 (TestFastestSmallBaseReset).
func TestFast2BaseReset(t *testing.T) {
	for _, level := range fastLevelsOwn {
		testFast2BaseReset(t, level)
	}
}

func testFast2BaseReset(t *testing.T, level int) {
	c := f2Compressor(t, level)
	in := jsonLike(9, 20000)
	want := compressAt(t, f2Compressor(t, level), in)
	compressAt(t, c, jsonLike(8, 2000))
	c.pg.f2Base = fsBaseMax - 30000
	compressAt(t, c, randData(10, 30000))
	if c.pg.f2Base != fsBaseMax {
		t.Fatalf("base %d after an input that just fits, want %d", c.pg.f2Base, uint32(fsBaseMax))
	}
	if got := compressAt(t, c, in); !bytes.Equal(got, want) {
		t.Fatal("after the reset: output differs from a fresh compressor's")
	}
	stale := uint32(fsBaseMin + 3*len(in))
	f2Fill(c, stale)
	c.pg.f2Base = fsBaseMax - uint32(len(in)) + 1
	compressAt(t, c, in)
	if f2Has(c, stale) {
		t.Fatalf("level %d: an entry kept across the reset", level)
	}
}

// A too small output buffer gives 0, also between the blocks of an input
// with more matches than the sequence store holds (TestFastestSmallOverflow).
func TestFast2Overflow(t *testing.T) {
	for _, level := range fastLevelsOwn {
		testFast2Overflow(t, level)
	}
}

func testFast2Overflow(t *testing.T, level int) {
	c := f2Compressor(t, level)
	for _, in := range [][]byte{f2Words(1, smallInputMax), jsonLike(2, 300000)} {
		full := compressAt(t, c, in)
		bs, err := walkBlocks(full)
		if err != nil {
			t.Fatal(err)
		}
		if len(bs) < 2 {
			t.Fatalf("%d bytes: %d blocks, want several", len(in), len(bs))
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

// Compressing at level 2 with the tuning does not allocate (the table is
// allocated by SetSmallInputTuning).
func TestFast2NoAlloc(t *testing.T) {
	for _, level := range fastLevelsOwn {
		c := mustCompressor(t, level)
		if c.pg.f2Tab != nil || c.pg.f3Tab != nil || c.pg.f5Long != nil {
			t.Fatalf("level %d: table allocated without the tuning", level)
		}
		c.SetSmallInputTuning(true)
		in := jsonLike(3, 50000)
		dst := make([]byte, c.CompressBound(len(in)))
		if a := testing.AllocsPerRun(5, func() { c.Compress(dst, in) }); a != 0 {
			t.Fatalf("level %d: %v allocations per call", level, a)
		}
	}
}

// FuzzFast2: the searches of their own of levels 2 to 6 with the
// small-input tuning round-trip, and compressors reused across the fuzz
// inputs give fresh ones' output.
func FuzzFast2(f *testing.F) {
	f.Add([]byte("hello, hello, hello, world, hello, hello"))
	f.Add(jsonLike(1, 3000))
	f.Add(f2Words(2, 20000))
	f.Add(bytes.Repeat([]byte("abcdabcxabcd"), 50))
	f.Add(randData(3, 500))
	cs := make([]*Compressor, len(fastLevelsOwn))
	for i, level := range fastLevelsOwn {
		cs[i] = f2Compressor(f, level)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		for i, c := range cs {
			got := compressAt(t, c, in)
			if err := checkDecode(t, got, in); err != nil {
				t.Fatalf("level %d, %d bytes: %v", fastLevelsOwn[i], len(in), err)
			}
			if fresh := compressAt(t, f2Compressor(t, fastLevelsOwn[i]), in); !bytes.Equal(got, fresh) {
				t.Fatalf("level %d, %d bytes: reused compressor's output differs from a fresh one's", fastLevelsOwn[i], len(in))
			}
		}
	})
}
