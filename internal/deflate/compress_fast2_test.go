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

// f2Compressor returns a level 2 compressor with the small-input tuning on.
func f2Compressor(t testing.TB) *Compressor {
	c := mustCompressor(t, 2)
	c.SetSmallInputTuning(true)
	return c
}

// Level 2 with the tuning uses compress_fast2.go for the inputs of
// fsInputs: each round-trips, a reused compressor gives a fresh one's
// output, and the base advances by the length of each input searched.
func TestFast2RoundTrip(t *testing.T) {
	c := f2Compressor(t)
	for _, in := range append(fsInputs(), jsonLike(5, 300000), f2Words(6, 200000)) {
		b := c.pg.f2Base
		got := compressAt(t, c, in)
		if err := checkDecode(t, got, in); err != nil {
			t.Fatalf("%d bytes: %v", len(in), err)
		}
		// (Inputs up to maxPassthroughSize are output as literals.)
		if len(in) > max(fsMinInput, int(c.maxPassthroughSize)) && c.pg.f2Base-b != uint32(len(in)) {
			t.Fatalf("%d bytes: base advanced by %d, want %d", len(in), c.pg.f2Base-b, len(in))
		}
		if len(in) > 1000 && len(in)%7 == 0 {
			if fresh := compressAt(t, f2Compressor(t), in); !bytes.Equal(got, fresh) {
				t.Fatalf("%d bytes: reused compressor's output differs from a fresh one's", len(in))
			}
		}
	}
}

// The base wraps as at level 1 (TestFastestSmallBaseReset).
func TestFast2BaseReset(t *testing.T) {
	c := f2Compressor(t)
	in := jsonLike(9, 20000)
	want := compressAt(t, f2Compressor(t), in)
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
	for i := range c.pg.f2Tab {
		c.pg.f2Tab[i] = stale
	}
	c.pg.f2Base = fsBaseMax - uint32(len(in)) + 1
	compressAt(t, c, in)
	if i := slices.Index(c.pg.f2Tab[:], stale); i >= 0 {
		t.Fatalf("entry %d kept across the reset", i)
	}
}

// A too small output buffer gives 0, also between the blocks of an input
// with more matches than the sequence store holds (TestFastestSmallOverflow).
func TestFast2Overflow(t *testing.T) {
	c := f2Compressor(t)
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
	c := mustCompressor(t, 2)
	if c.pg.f2Tab != nil {
		t.Fatal("table allocated without the tuning")
	}
	c.SetSmallInputTuning(true)
	in := jsonLike(3, 50000)
	dst := make([]byte, c.CompressBound(len(in)))
	if a := testing.AllocsPerRun(5, func() { c.Compress(dst, in) }); a != 0 {
		t.Fatalf("%v allocations per call", a)
	}
}
