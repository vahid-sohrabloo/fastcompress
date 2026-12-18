package deflate

import (
	"bytes"
	"testing"
)

// appendFormats are the Append methods with the methods whose output they
// append and the bounds.
var appendFormats = []struct {
	name     string
	app      func(c *Compressor, dst, src []byte) []byte
	compress func(c *Compressor, dst, src []byte) int
	bound    func(c *Compressor, n int) int
}{
	{"deflate", (*Compressor).AppendCompress, (*Compressor).Compress, (*Compressor).CompressBound},
	{"gzip", (*Compressor).AppendCompressGzip, (*Compressor).CompressGzip, (*Compressor).GzipCompressBound},
	{"zlib", (*Compressor).AppendCompressZlib, (*Compressor).CompressZlib, (*Compressor).ZlibCompressBound},
}

// appendInputs returns inputs around and above appendGrowMin: well
// compressible, incompressible (whose output grows to the bound), zeros and
// one that is incompressible only at its end.
func appendInputs() [][]byte {
	var ins [][]byte
	for _, n := range []int{0, 100, appendGrowMin - 200, 300000} {
		ins = append(ins, jsonLike(uint64(n), n), randData(uint64(n), n), make([]byte, n),
			append(make([]byte, n/2), randData(1, n/2)...))
	}
	return ins
}

// The Append methods give the bytes of the whole-buffer methods at every
// level, after the unchanged bytes of dst, for spare capacities from none to
// more than the bound; with the bound or more, dst is not reallocated.
func TestAppendCompress(t *testing.T) {
	prefix := []byte("prefix")
	comps := []*Compressor{NewHuffmanOnlyCompressor()}
	for level := 0; level <= 12; level++ {
		comps = append(comps, mustCompressor(t, level))
	}
	comps = append(comps, fsCompressor(t))
	for _, level := range []int{1, 3, 6, 9, 10} { // (writeStoredRange)
		c := mustCompressor(t, level)
		c.SetSkipIncompressible(true)
		comps = append(comps, c)
	}
	ins := appendInputs()
	for ci, c := range comps {
		for fi, f := range appendFormats {
			if fi > 0 && ci%4 != 1 {
				continue // (the formats differ in header and trailer only)
			}
			for i, in := range ins {
				bound := f.bound(c, len(in))
				want := make([]byte, bound)
				want = want[:f.compress(c, want, in)]
				if len(want) == 0 {
					t.Fatal("compress failed")
				}
				if got := f.app(c, nil, in); !bytes.Equal(got, want) {
					t.Fatalf("compressor %d, %s, input %d, nil dst: differs", ci, f.name, i)
				}
				for _, spare := range []int{0, 1, len(in) / appendMinSpareDiv, len(want) - 1, len(want), bound - 1, bound, bound + 100} {
					backing := bytes.Repeat([]byte{0xA5}, len(prefix)+spare)
					copy(backing, prefix)
					dst := backing[:len(prefix)]
					got := f.app(c, dst, in)
					if !bytes.Equal(got[:len(prefix)], prefix) || !bytes.Equal(got[len(prefix):], want) {
						t.Fatalf("compressor %d, %s, input %d, spare %d: differs", ci, f.name, i, spare)
					}
					if !bytes.Equal(dst, prefix) {
						t.Fatalf("compressor %d, %s, input %d, spare %d: dst modified", ci, f.name, i, spare)
					}
					if spare >= bound && &got[0] != &dst[0] {
						t.Fatalf("compressor %d, %s, input %d, spare %d: reallocated", ci, f.name, i, spare)
					}
				}
				// Growing is off again: too small a buffer fails.
				if n := f.compress(c, make([]byte, len(want)-1), in); n != 0 {
					t.Fatalf("compressor %d, %s, input %d: short buffer gave %d", ci, f.name, i, n)
				}
				if c.os.out != nil {
					t.Fatalf("compressor %d: output retained", ci)
				}
			}
		}
	}
}

// A large, well compressible input takes memory for its output, not for its
// own size, and none when the result of an earlier call is reused although
// it is smaller than the bound.
func TestAppendCompressMemory(t *testing.T) {
	in := jsonLike(3, 1<<20)
	for _, f := range appendFormats {
		c := fsCompressor(t)
		got := f.app(c, nil, in)
		if len(got) > len(in)/2 {
			t.Fatalf("%d bytes: the input does not compress well enough for this test", len(got))
		}
		if limit := max(2*len(got), len(in)/appendStartDiv) * 5 / 4; cap(got) > limit {
			t.Errorf("%s: %d bytes in a capacity of %d, want at most %d", f.name, len(got), cap(got), limit)
		}
		// Exactly the space the output needs is enough. (The same dst every
		// call: one grown in the uncounted first run would hide a growth.)
		dst := make([]byte, 0, len(got))
		if n := testing.AllocsPerRun(3, func() { f.app(c, dst, in) }); n != 0 {
			t.Errorf("%s: %v allocations with room for the output", f.name, n)
		}
	}
	// Incompressible: never (much) more than the bound.
	c := fsCompressor(t)
	rnd := randData(4, 1<<20)
	if got := c.AppendCompress(nil, rnd); cap(got) > c.CompressBound(len(rnd))*5/4 {
		t.Errorf("incompressible: capacity %d for %d bytes", cap(got), len(rnd))
	}
}
