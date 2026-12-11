package flate_test

import (
	"bytes"
	stdflate "compress/flate"
	"fmt"
	"io"
	"math/rand/v2"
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

// With SetSmallInputTuning on, streams of 16-64 KiB (where the window slides
// inside a chunk) written whole or in flushed pieces (chunks with the data
// before them as history), with and without a dictionary, decode to the
// input at levels 1..4.
func TestWriterSmallInputTuningRoundTrip(t *testing.T) {
	dicts := [][]byte{nil, streamData(94, 5000), streamData(95, 40000)}
	for _, level := range []int{1, 2, 3, 4} {
		for di, dict := range dicts {
			for i, n := range []int{16385, 30000, 32768, 32769, 50000, 65536, 65537} {
				data := streamData(uint64(i+40), n)
				for _, flushProb := range []float64{0, 0.5} {
					var b bytes.Buffer
					z, err := flate.NewWriterDict(&b, level, dict)
					if err != nil {
						t.Fatal(err)
					}
					z.SetSmallInputTuning(true)
					writeAll(t, z, rand.New(rand.NewPCG(uint64(level), uint64(n))), data, 20000, flushProb)
					r := stdflate.NewReaderDict(bytes.NewReader(b.Bytes()), dict)
					got, err := io.ReadAll(r)
					if err != nil || !bytes.Equal(got, data) {
						t.Fatalf("level %d dict %d, %d bytes, flushes %v: decoded %d bytes, err %v", level, di, n,
							flushProb, len(got), err)
					}
				}
			}
		}
	}
}

// Level 1 with SetSmallInputTuning has its own search for inputs of at most
// 64 KiB compressed without history: a Writer reaches it for the first
// chunk of a stream without a dictionary (a stream written whole and closed
// is then byte-identical to the Compressor's Compress with the tuning on),
// and uses level 1's usual search for the chunks after a flush (with the
// data before them as history) and with a dictionary. Every stream decodes.
func TestWriterLevel1SmallInput(t *testing.T) {
	c, err := flate.NewCompressor(1)
	if err != nil {
		t.Fatal(err)
	}
	c.SetSmallInputTuning(true)
	off, err := flate.NewCompressor(1)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range []int{100, 1500, 3000, 20000, 65536, 70000} {
		data := streamData(uint64(i+70), n)
		var b bytes.Buffer
		z, err := flate.NewWriter(&b, 1)
		if err != nil {
			t.Fatal(err)
		}
		z.SetSmallInputTuning(true)
		if _, err := z.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		want, err := c.AppendCompress(nil, data)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b.Bytes(), want) {
			t.Fatalf("%d bytes: Writer stream differs from Compress with the tuning", n)
		}
		if libd, _ := off.AppendCompress(nil, data); n >= 1500 && n <= 65536 && bytes.Equal(want, libd) {
			t.Fatalf("%d bytes: output with the tuning equals level 1's without it", n)
		}
		for _, dict := range [][]byte{nil, streamData(96, 3000)} {
			for _, flushProb := range []float64{0.3, 1} {
				var b bytes.Buffer
				z, err := flate.NewWriterDict(&b, 1, dict)
				if err != nil {
					t.Fatal(err)
				}
				z.SetSmallInputTuning(true)
				writeAll(t, z, rand.New(rand.NewPCG(uint64(n), 9)), data, 2000, flushProb)
				got, err := io.ReadAll(stdflate.NewReaderDict(bytes.NewReader(b.Bytes()), dict))
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("%d bytes, dict %d, flushes %v: decoded %d bytes, err %v", n, len(dict), flushProb,
						len(got), err)
				}
			}
		}
	}
}
