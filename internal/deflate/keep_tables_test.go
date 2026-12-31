package deflate

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

// keptStream compresses in as chunks of the given sizes (the last one takes
// the rest) with next (CompressNextChunk) and with prime (CompressChunk,
// which inserts the whole history), and compares every chunk. It returns
// how many chunks after the second could continue the tables.
func keptStream(t testing.TB, next, prime *Compressor, in []byte, sizes []int) (kept int) {
	t.Helper()
	dst := make([]byte, next.CompressChunkBound(len(in)))
	want := make([]byte, len(dst))
	for at, i := 0, 0; ; i++ {
		end := len(in)
		if i < len(sizes) {
			end = min(at+sizes[i], len(in))
		}
		hist, src, final := in[max(0, at-matchfinderWindowSize):at], in[at:end], end == len(in)
		if next.kept && i > 1 {
			kept++
		}
		compress := next.CompressNextChunk
		if i == 0 {
			compress = next.CompressChunk
		}
		n, m := compress(dst, hist, src, final), prime.CompressChunk(want, hist, src, final)
		if m == 0 || !bytes.Equal(dst[:n], want[:m]) {
			t.Fatalf("level %d, chunk %d (%d bytes at %d): %d bytes differ from CompressChunk's %d",
				next.Level(), i, end-at, at, n, m)
		}
		if final {
			return kept
		}
		at = end
	}
}

func keptInputs() [][]byte {
	run := bytes.Repeat([]byte{'x'}, 100000)
	return append(fastStreamInputs(), run, append(jsonLike(51, 3000), run...), dnaLike(52, 200000), mixedLike(53, 300000))
}

// mixedLike switches between data whose blocks have a minimum match length
// of 3 (many different literals, short repeats) and above (text), so that
// the greedy compressor leaves hash3 out for some chunks and needs it again
// in later ones (hc_nohash3.go).
func mixedLike(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 4))
	b := make([]byte, 0, n+20000)
	for len(b) < n {
		if r.IntN(2) == 0 {
			b = append(b, dnaLike(r.Uint64(), 500+r.IntN(19000))...)
			continue
		}
		for end := len(b) + 500 + r.IntN(19000); len(b) < end; {
			b = append(b, byte(r.Uint32()), byte(r.Uint32()))
			if at := len(b) - 1 - r.IntN(min(len(b)-1, 40000)); at+3 <= len(b) {
				b = append(b, b[at:at+3]...)
			}
		}
	}
	return b[:n]
}

// dnaLike has few different literals (a minimum match length above 3).
func dnaLike(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 3))
	b := make([]byte, n)
	for i := range b {
		b[i] = "acgt"[r.IntN(4)]
	}
	return b
}

// Every chunk of a stream is the one CompressChunk gives, at every level,
// with the assembly and the Go loops, and with the incompressible-data
// shortcut.
func TestKeepTables(t *testing.T) {
	for level := 0; level <= 12; level++ {
		for _, asm := range []bool{false, true} {
			t.Run(fmt.Sprintf("level%d/asm=%v", level, asm), func(t *testing.T) {
				withDeflateAsm(asm, func() {
					r := rand.New(rand.NewPCG(uint64(level), 78))
					next, prime := newChunkCompressor(t, level), newChunkCompressor(t, level)
					prime.keepMatchfinder = true // with hash3 in every block
					kept := 0
					for i, in := range keptInputs() {
						if level >= 10 {
							in = in[:min(len(in), 60000)]
						}
						for _, mode := range []SkipMode{SkipOff, SkipFast, SkipSafe} {
							next.SetSkipIncompressibleMode(mode)
							prime.SetSkipIncompressibleMode(mode)
							kept += keptStream(t, next, prime, in, fastStreamSizes(r, len(in)))
							if mode == SkipOff || i == 0 {
								var sizes []int
								for n := 0; n < len(in); n += 4096 {
									sizes = append(sizes, 4096)
								}
								kept += keptStream(t, next, prime, in, sizes)
							}
						}
					}
					if want := level >= 1 && level <= 9; (kept > 100) != want {
						t.Errorf("level %d: %d chunks continued the tables", level, kept)
					}
				})
			})
		}
	}
}

// FuzzKeepTables: data[0] picks the level and the shortcut, data[1:9]
// seeds the chunk split.
func FuzzKeepTables(f *testing.F) {
	for l := byte(0); l < 9; l++ {
		f.Add(append([]byte{l, l, 0, 0, 0, 0, 0, 0, 0}, jsonLike(uint64(l), 50000)...))
		f.Add(append([]byte{l + 9, l, 1, 0, 0, 0, 0, 0, 0}, bytes.Repeat([]byte("abcdabcxabcd"), 4000)...))
	}
	var next, prime [9]*Compressor
	for i := range next {
		next[i], prime[i] = newChunkCompressor(f, i+1), newChunkCompressor(f, i+1)
		prime[i].keepMatchfinder = true
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 10 {
			return
		}
		l := int(data[0]) % 9
		var seed uint64
		for _, b := range data[1:9] {
			seed = seed<<8 | uint64(b)
		}
		mode := []SkipMode{SkipOff, SkipFast, SkipSafe}[int(data[0])/9%3]
		next[l].SetSkipIncompressibleMode(mode)
		prime[l].SetSkipIncompressibleMode(mode)
		in := data[9:]
		keptStream(t, next[l], prime[l], in, fastStreamSizes(rand.New(rand.NewPCG(seed, 1)), len(in)))
	})
}
