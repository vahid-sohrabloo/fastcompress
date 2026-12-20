package deflate

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/deflatetest"
)

// fastCompress compresses src at level with SkipFast (and the small-input
// tuning if tuning) into a CompressBound buffer, checks that the
// exact-size buffer gives the same result and one byte less gives 0, and
// returns the output and the shortcut's counters for the first call.
func fastCompress(t *testing.T, level int, tuning bool, src []byte) ([]byte, skipStats) {
	t.Helper()
	c := mustCompressor(t, level)
	c.SetSkipIncompressibleMode(SkipFast)
	c.SetSmallInputTuning(tuning)
	dst := make([]byte, c.CompressBound(len(src)))
	n := c.Compress(dst, src)
	if n == 0 {
		t.Fatalf("level %d: CompressBound buffer too small", level)
	}
	st := skipStatsOf(c)
	exact := make([]byte, n)
	if m := c.Compress(exact, src); m != n || !bytes.Equal(exact, dst[:n]) {
		t.Fatalf("level %d: exact-size buffer gave %d, want %d", level, m, n)
	}
	if m := c.Compress(dst[:n-1], src); m != 0 {
		t.Fatalf("level %d: a buffer one byte short gave %d, want 0", level, m)
	}
	return exact, st
}

func fastLevels() []int {
	if testing.Short() {
		return []int{1, 2, 6, 10}
	}
	return []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
}

// SkipFast on the shortcut's inputs and on small random inputs: the output
// decodes and fits CompressBound, random data of at least skipFastMin
// bytes is stored whole, and an input shorter than that is left alone.
func TestSkipFastRoundTrip(t *testing.T) {
	d := NewDecompressor()
	var buf []byte
	cs := skipInputs(t)
	for _, n := range []int{skipFastMin - 1, skipFastMin, 4 << 10, skipFastPiece + minBlockLength, skipFastSmallSeg - 1,
		skipFastSegLen + minBlockLength - 1, skipFastSegLen + minBlockLength} {
		cs = append(cs, deflatetest.Case{Name: fmt.Sprintf("random/%d", n), Data: randData(uint64(n), n)})
	}
	for _, c := range cs {
		for _, l := range fastLevels() {
			for _, tuning := range []bool{false, true} {
				name := fmt.Sprintf("%s level %d tuning %v", c.Name, l, tuning)
				on, st := fastCompress(t, l, tuning, c.Data)
				roundTrip(t, d, name, c.Data, on, &buf)
				if c.Name[:7] != "random/" {
					continue
				}
				switch {
				case len(c.Data) < skipFastMin && tuning && l <= 2:
					// (The small-input searches of levels 1 and 2 store it
					// themselves.)
				case len(c.Data) < skipFastMin:
					if st.skipped != 0 {
						t.Fatalf("%s: stored %d bytes of an input below skipFastMin", name, st.skipped)
					}
				case st.skipped != len(c.Data):
					t.Fatalf("%s: stored %d of %d bytes", name, st.skipped, len(c.Data))
				}
			}
		}
	}
}

// skipFastSparse are the corpus cases of random bytes with repeats spread
// thinly over them (short matches at varying distances, or matches at
// distances near the window's), which SkipFast's sparse search sees only
// in part. At levels 1 to 3 (no limit on the step, as klauspost/compress's
// fast levels) it may store them whole, as klauspost/compress's levels 1
// to 3 do (measured: 86-100% of the input); from level 4 on its output is
// at most skipFastSparseLoss percent above the shortcut-off output (within
// a few points of klauspost/compress's levels 4 to 6, measured).
var skipFastSparse = []string{"many-short-matches", "dense-matches", "dense4", "edge-matches", "dist-32768",
	"far-offsets", "rebase-straddle", "lazy-pairs"}

const skipFastSparseLoss = 25

// skipFastShort are the corpus cases of random bytes whose only repeats are
// 3-byte matches, which SkipFast's search (of 4-byte matches, the shortest
// of klauspost/compress's levels 1 to 6) does not see: it may store them
// whole at every level.
var skipFastShort = []string{"dense3"}

// On the generated corpus SkipFast stores nothing of the compressible
// cases, whose output is then the shortcut-off output; what it stores
// costs at most 3% of it (data that is a little compressible) and the
// runs' boundary noise, skipFastSparse and skipFastShort excepted.
func TestSkipFastCompressibleIdentical(t *testing.T) {
	for _, cs := range deflatetest.Cases(testing.Short()) {
		sparse, short := false, false
		for _, p := range skipFastSparse {
			sparse = sparse || strings.HasPrefix(cs.Name, p)
		}
		for _, p := range skipFastShort {
			short = short || strings.HasPrefix(cs.Name, p)
		}
		for _, l := range fastLevels() {
			on, st := fastCompress(t, l, false, cs.Data)
			off, _ := quickCompress(t, l, false, cs.Data)
			if st.skipped == 0 {
				if !bytes.Equal(on, off) {
					t.Fatalf("%s level %d: nothing stored, yet the output differs", cs.Name, l)
				}
				continue
			}
			limit := len(off) + st.skipped*3/100 + st.runs*skipRunNoise + 64
			switch {
			case short || sparse && l <= 3:
				limit = len(cs.Data) + len(cs.Data)/100 + 64 // stored
			case sparse:
				limit = len(off) + len(off)*skipFastSparseLoss/100
			}
			if len(on) > limit {
				t.Errorf("%s level %d: %d bytes with SkipFast (%d stored in %d runs), %d without", cs.Name, l,
					len(on), st.skipped, st.runs, len(off))
			}
		}
	}
}

// Text with random runs (each at least a piece) of SkipFast: the runs are
// stored, all but at most a piece and a block's worth of them on each side,
// and the text is not.
func TestSkipFastMixed(t *testing.T) {
	text := corpusCase(t, "size-text/1048576")
	rnd := randData(46, 1<<20)
	d := NewDecompressor()
	var buf []byte
	for _, r := range []int{skipFastPiece + 1000, 40 << 10, 200 << 10} {
		src := cat(text[:100<<10], rnd[:r], text[100<<10:300<<10], rnd[r:2*r], text[300<<10:350<<10])
		for _, l := range fastLevels() {
			name := fmt.Sprintf("runs of %d level %d", r, l)
			on, st := fastCompress(t, l, false, src)
			roundTrip(t, d, name, src, on, &buf)
			off, _ := quickCompress(t, l, false, src)
			if st.skipped > 2*r || st.skipped < 2*(r-2*skipFastPiece-minBlockLength) {
				t.Fatalf("%s: stored %d bytes of %d random", name, st.skipped, 2*r)
			}
			if len(on) > len(off)+st.runs*skipRunNoise+64 {
				t.Fatalf("%s: %d bytes with SkipFast, %d without", name, len(on), len(off))
			}
		}
	}
}

// SkipFast through CompressChunk: with and without history, final and not;
// the chunks concatenated decode to the whole input.
func TestSkipFastChunks(t *testing.T) {
	text := corpusCase(t, "size-text/1048576")
	rnd := randData(47, 300<<10)
	data := cat(text[:50<<10], rnd[:100<<10], text[:20<<10], rnd[100<<10:], text[300<<10:400<<10])
	d := NewDecompressor()
	var buf []byte
	for _, l := range fastLevels() {
		for _, step := range []int{len(data), 64<<10 + 7, 100 << 10, 3000} {
			c := mustCompressor(t, l)
			c.SetSkipIncompressibleMode(SkipFast)
			var stream []byte
			for p := 0; p < len(data); p += step {
				end := min(p+step, len(data))
				dst := make([]byte, c.CompressChunkBound(end-p))
				n := c.CompressChunk(dst, data[max(0, p-matchfinderWindowSize):p], data[p:end], end == len(data))
				if n == 0 {
					t.Fatalf("level %d step %d: chunk at %d does not fit its bound", l, step, p)
				}
				stream = append(stream, dst[:n]...)
			}
			if skipStatsOf(c).skipped == 0 {
				t.Fatalf("level %d step %d: nothing stored", l, step)
			}
			roundTrip(t, d, fmt.Sprintf("level %d step %d", l, step), data, stream, &buf)
		}
	}
}

// The mode: set and read back, SetSkipIncompressible's SkipSafe, out of
// range as SkipOff; switching modes gives each mode's output; levels
// without a match search are unchanged.
func TestSkipIncompressibleMode(t *testing.T) {
	src := cat(randData(48, 100<<10), corpusCase(t, "size-text/1048576")[:100<<10])
	c := mustCompressor(t, 6)
	want := map[SkipMode][]byte{}
	for _, m := range []SkipMode{SkipOff, SkipSafe, SkipFast} {
		c2 := mustCompressor(t, 6)
		c2.SetSkipIncompressibleMode(m)
		dst := make([]byte, c2.CompressBound(len(src)))
		want[m] = dst[:c2.Compress(dst, src)]
	}
	for _, m := range []SkipMode{SkipFast, SkipSafe, SkipOff, SkipFast, SkipOff, SkipSafe, SkipFast + 1} {
		c.SetSkipIncompressibleMode(m)
		eff := m
		if m > SkipFast {
			eff = SkipOff
		}
		if got := c.SkipIncompressibleMode(); got != eff {
			t.Fatalf("SetSkipIncompressibleMode(%d): mode %d", m, got)
		}
		if c.SkipIncompressible() != (eff != SkipOff) {
			t.Fatalf("mode %d: SkipIncompressible() = %v", eff, c.SkipIncompressible())
		}
		dst := make([]byte, c.CompressBound(len(src)))
		if out := dst[:c.Compress(dst, src)]; !bytes.Equal(out, want[eff]) {
			t.Fatalf("mode %d after switching: output differs from a new compressor's", eff)
		}
	}
	c.SetSkipIncompressible(true)
	if c.SkipIncompressibleMode() != SkipSafe {
		t.Fatalf("SetSkipIncompressible(true): mode %d", c.SkipIncompressibleMode())
	}
	if bytes.Equal(want[SkipOff], want[SkipFast]) {
		t.Fatal("SkipFast gives the SkipOff output on random data")
	}

	rnd := randData(49, 200<<10)
	for _, mk := range []func() *Compressor{
		func() *Compressor { return mustCompressor(t, 0) },
		NewHuffmanOnlyCompressor,
	} {
		var outs [2][]byte
		for i, m := range []SkipMode{SkipOff, SkipFast} {
			c := mk()
			c.SetSkipIncompressibleMode(m)
			dst := make([]byte, c.CompressBound(len(rnd)))
			outs[i] = dst[:c.Compress(dst, rnd)]
			if st := skipStatsOf(c); st.skipped != 0 || st.probes != 0 {
				t.Fatalf("level %d: probed %d times, stored %d bytes", c.Level(), st.probes, st.skipped)
			}
		}
		if !bytes.Equal(outs[0], outs[1]) {
			t.Fatalf("level %d: output differs with SkipFast", mk().Level())
		}
	}
}
