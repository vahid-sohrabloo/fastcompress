package flate_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/flate"
)

// A Writer reused through Reset (with and without a dictionary, with
// flushes after pieces of every size, so that its compressor sees small and
// large chunks with and without history in any order) writes each stream
// byte for byte as a fresh Writer does, with SetSmallInputTuning toggled
// between streams (the fresh Writer set the same way). This covers the
// matchfinder's sparse reset across CompressChunk calls, and its
// interaction with the lower hash orders of the small-input tuning.
func TestWriterReuseMatchesFresh(t *testing.T) {
	sizes := []int{1, 60, 500, 1500, 3000, 4096, 4097, 6000, 8192, 8193, 12000, 20000, 32767, 32768, 32769, 50000}
	dicts := [][]byte{nil, streamData(91, 100), streamData(92, 5000), streamData(93, 40000)}
	for _, level := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		for di, dict := range dicts {
			t.Run(fmt.Sprintf("level%d/dict%d", level, di), func(t *testing.T) {
				var got bytes.Buffer
				reused, err := flate.NewWriterDict(&got, level, dict)
				if err != nil {
					t.Fatal(err)
				}
				for stream := range 4 {
					// Pieces of a stream: sizes rotated per stream, a flush after
					// all but every third.
					var pieces [][]byte
					for k := range 6 {
						n := sizes[(stream*5+k*3+di)%len(sizes)]
						if level >= 10 && n > 20000 {
							n /= 4 // keep the slowest levels' run time down
						}
						pieces = append(pieces, streamData(uint64(stream*7+k), n))
					}
					var want bytes.Buffer
					fresh, err := flate.NewWriterDict(&want, level, dict)
					if err != nil {
						t.Fatal(err)
					}
					on := (stream+di)%2 == 1
					fresh.SetSmallInputTuning(on)
					reused.SetSmallInputTuning(on)
					got.Reset()
					reused.Reset(&got)
					for k, p := range pieces {
						for _, z := range []*flate.Writer{reused, fresh} {
							if _, err := z.Write(p); err != nil {
								t.Fatal(err)
							}
							if k%3 != 2 {
								if err := z.Flush(); err != nil {
									t.Fatal(err)
								}
							}
						}
					}
					if err := reused.Close(); err != nil {
						t.Fatal(err)
					}
					if err := fresh.Close(); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(got.Bytes(), want.Bytes()) {
						t.Fatalf("stream %d (tuning %v): reused Writer wrote %d bytes, fresh %d (or different bytes)",
							stream, on, got.Len(), want.Len())
					}
				}
			})
		}
	}
}
