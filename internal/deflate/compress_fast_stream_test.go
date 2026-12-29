package deflate

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

// fastStream compresses in as a stream of chunks of the given sizes (the
// last one takes the rest) as flate.Writer does: the first with
// CompressChunk, the others with CompressNextChunk and the last 32 KiB
// before them as history.
func fastStream(t testing.TB, c *Compressor, in []byte, sizes []int) []byte {
	t.Helper()
	var out []byte
	compress := c.CompressChunk
	for at, i := 0, 0; ; i++ {
		end := len(in)
		if i < len(sizes) {
			end = min(at+sizes[i], len(in))
		}
		dst := make([]byte, c.CompressChunkBound(end-at))
		n := compress(dst, in[max(0, at-matchfinderWindowSize):at], in[at:end], end == len(in))
		if n == 0 {
			t.Fatalf("chunk %d (%d bytes at %d): bound violated", i, end-at, at)
		}
		out = append(out, dst[:n]...)
		if end == len(in) {
			return out
		}
		at, compress = end, c.CompressNextChunk
	}
}

func fastStreamSizes(r *rand.Rand, n int) (sizes []int) {
	for n > 0 {
		k := []int{1 + r.IntN(60), 1 + r.IntN(1500), 4096, 1 + r.IntN(40000), 65536, 1 + r.IntN(150000)}[r.IntN(6)]
		sizes = append(sizes, k)
		n -= k
	}
	return sizes
}

func fastStreamInputs() [][]byte {
	return [][]byte{jsonLike(21, 400000), fsWords(22, 200000), f2Words(23, 200000), structuredInput(24, 300000),
		randData(25, 150000), bytes.Repeat([]byte("a long run of the same forty bytes here."), 5000),
		append(append(jsonLike(26, 70000), randData(27, 70000)...), jsonLike(26, 70000)...)}
}

// With the small-input tuning, streams of chunks of any size decode to
// their input at levels 1 to 6; the assembly searches give the Go loops'
// output and bases, and a reused compressor (after other streams, with and
// without SkipFast) a fresh one's.
func TestFastStream(t *testing.T) {
	for level := 1; level <= 6; level++ {
		t.Run(fmt.Sprint("level", level), func(t *testing.T) {
			r := rand.New(rand.NewPCG(uint64(level), 77))
			reused := f2Compressor(t, level)
			for i, in := range fastStreamInputs() {
				sizes := fastStreamSizes(r, len(in))
				skip := i%3 == 2
				setSkip := func(c *Compressor) {
					c.SetSkipIncompressibleMode(SkipOff)
					if skip {
						c.SetSkipIncompressibleMode(SkipFast)
					}
				}
				goC, asmC := f2Compressor(t, level), f2Compressor(t, level)
				setSkip(goC)
				setSkip(asmC)
				setSkip(reused)
				var want, got []byte
				withDeflateAsm(false, func() { want = fastStream(t, goC, in, sizes) })
				withDeflateAsm(true, func() { got = fastStream(t, asmC, in, sizes) })
				if !bytes.Equal(got, want) {
					t.Fatalf("input %d: assembly output differs", i)
				}
				if err := checkDecode(t, got, in); err != nil {
					t.Fatalf("input %d: %v", i, err)
				}
				if again := fastStream(t, reused, in, sizes); !bytes.Equal(again, got) {
					t.Fatalf("input %d: a reused compressor's output differs", i)
				}
			}
		})
	}
}

// The bases wrapping in the middle of a stream do not change its output.
func TestFastStreamBaseWrap(t *testing.T) {
	in := jsonLike(31, 300000)
	sizes := []int{40000, 4096, 4096, 30, 70000, 4096, 65536}
	for level := 1; level <= 6; level++ {
		want := fastStream(t, f2Compressor(t, level), in, sizes)
		for _, room := range []uint32{41000, 45000, 60000, 90000, 130000, 200000} {
			c := f2Compressor(t, level)
			fastStream(t, c, jsonLike(32, 100000), sizes)
			*fastBasePtr(c) = fsBaseMax - room
			if got := fastStream(t, c, in, sizes); !bytes.Equal(got, want) {
				t.Fatalf("level %d, %d positions before the wrap: output differs", level, room)
			}
			if b := *fastBasePtr(c); b >= fsBaseMax-room {
				t.Fatalf("level %d, %d positions before the wrap: the base did not wrap (%d)", level, room, b)
			}
		}
	}
}

func fastBasePtr(c *Compressor) *uint32 {
	if c.pf != nil {
		return &c.pf.fsBase
	}
	return &c.pg.f2Base
}

// Small chunks find their matches in the chunks before them: a stream of
// 4 KiB chunks is not much larger than with the whole history inserted for
// each chunk, and much smaller than without a history.
func TestFastStreamUsesHistory(t *testing.T) {
	in := jsonLike(41, 200000)
	var sizes []int
	for range len(in) / 4096 {
		sizes = append(sizes, 4096)
	}
	for level := 1; level <= 6; level++ {
		next := len(fastStream(t, f2Compressor(t, level), in, sizes))
		c := f2Compressor(t, level)
		primed, alone := 0, 0
		dst := make([]byte, c.CompressChunkBound(4096))
		for at := 0; at < len(in); at += 4096 {
			src := in[at:min(at+4096, len(in))]
			primed += c.CompressChunk(dst, in[max(0, at-matchfinderWindowSize):at], src, false)
			alone += c.CompressChunk(dst, nil, src, false)
		}
		t.Logf("level %d: %d bytes, primed %d, without history %d", level, next, primed, alone)
		if next > primed*108/100 || next > alone*95/100 {
			t.Errorf("level %d: %d bytes, with the history inserted %d, without history %d", level, next, primed, alone)
		}
	}
}

// FuzzFastStream: data[0] picks the level, data[1:9] seeds the chunk
// split; the Go and assembly searches agree and the stream decodes.
func FuzzFastStream(f *testing.F) {
	f.Add(append([]byte{0, 1, 0, 0, 0, 0, 0, 0, 0}, jsonLike(1, 20000)...))
	f.Add(append([]byte{1, 2, 0, 0, 0, 0, 0, 0, 0}, fsWords(2, 70000)...))
	f.Add(append([]byte{2, 3, 0, 0, 0, 0, 0, 0, 0}, structuredInput(3, 70000)...))
	f.Add(append([]byte{4, 4, 0, 0, 0, 0, 0, 0, 0}, bytes.Repeat([]byte("abcdabcxabcd"), 3000)...))
	var goC, asmC [6]*Compressor
	for i := range goC {
		goC[i], asmC[i] = f2Compressor(f, i+1), f2Compressor(f, i+1)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 9 {
			return
		}
		l := int(data[0]) % 6
		var seed uint64
		for _, b := range data[1:9] {
			seed = seed<<8 | uint64(b)
		}
		in := data[9:]
		sizes := fastStreamSizes(rand.New(rand.NewPCG(seed, 1)), len(in))
		var want, got []byte
		withDeflateAsm(false, func() { want = fastStream(t, goC[l], in, sizes) })
		withDeflateAsm(true, func() { got = fastStream(t, asmC[l], in, sizes) })
		if !bytes.Equal(got, want) {
			t.Fatalf("level %d, %d bytes: assembly output differs", l+1, len(in))
		}
		if err := checkDecode(t, got, in); err != nil {
			t.Fatalf("level %d, %d bytes: %v", l+1, len(in), err)
		}
	})
}
