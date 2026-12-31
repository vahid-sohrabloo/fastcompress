package flate

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/deflate"
)

// The Writer moves its history only when buf has no room left behind it:
// whatever the lengths of the writes and of the chunks between flushes, with
// and without a dictionary, every chunk is compressed with the 32 KiB before
// it as history, and buf does not outgrow windowSize+chunkSize.
func TestWriterHistory(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 98))
	words := make([][]byte, 3000)
	for i := range words {
		words[i] = make([]byte, 3+r.IntN(9))
		for j := range words[i] {
			words[i][j] = byte('a' + r.IntN(26))
		}
	}
	var in []byte
	for len(in) < 5<<20 {
		in = append(append(in, words[r.IntN(len(words))]...), ' ')
	}
	dict := in[len(in)-40000:]
	in = in[:len(in)-40000]

	for _, d := range [][]byte{nil, dict[:1000], dict} {
		z, err := NewWriterDict(nil, 1, d)
		if err != nil {
			t.Fatal(err)
		}
		c, err := deflate.NewCompressor(1)
		if err != nil {
			t.Fatal(err)
		}
		for round, maxFlush := range []int{300, 5000, 40000, 300000, 2 << 20, 5000} {
			data := append(append([]byte(nil), d...), in[:min(len(in), 400*maxFlush)]...)
			var got, want bytes.Buffer
			z.Reset(&got)
			dst := make([]byte, c.CompressChunkBound(chunkSize))
			at := len(d) // of the pending chunk
			chunk := func(end int, final bool) {
				want.Write(dst[:c.CompressChunk(dst, data[max(0, at-windowSize):at], data[at:end], final)])
				at = end
			}
			for at < len(data) {
				flushAt := min(len(data), at+1+r.IntN(maxFlush))
				for p := at; p < flushAt; {
					k := min(flushAt-p, 1+r.IntN(maxFlush))
					if _, err := z.Write(data[p : p+k]); err != nil {
						t.Fatal(err)
					}
					p += k
				}
				for flushAt-at > chunkSize {
					chunk(at+chunkSize, false)
				}
				chunk(flushAt, false)
				if err := z.Flush(); err != nil {
					t.Fatal(err)
				}
			}
			chunk(at, true)
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Errorf("dict %d, round %d: the stream is not that of its chunks", len(d), round)
			}
			if len(z.buf) > windowSize+chunkSize {
				t.Errorf("buf has %d bytes", len(z.buf))
			}
		}
	}
}
