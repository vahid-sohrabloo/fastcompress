package zstd

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// Blocks without sequences are entropy-coded from the input itself, and
// their raw literals are not written when the block is stored: random data
// (stored), and bytes of a small alphabet without repeats long enough to
// match (Huffman-coded literals, no sequences) both round-trip, at block
// sizes around the block limit and with a short destination.
func TestEncodeBlocksWithoutSequences(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	random := make([]byte, 300<<10)
	skewed := make([]byte, 300<<10)
	for i := range random {
		random[i] = byte(r.Uint32())
		skewed[i] = "abcdefghijklmnop"[r.IntN(16)] + byte(r.IntN(2))*32
	}
	dec, err := NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	for _, lv := range []EncoderLevel{SpeedFastest, SpeedDefault, SpeedBetterCompression, SpeedBestCompression} {
		enc, err := NewWriter(nil, WithEncoderLevel(lv), WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"random": random, "skewed": skewed} {
			for _, n := range []int{7, 100, 4096, 128<<10 - 1, 128 << 10, 128<<10 + 1, 300 << 10} {
				src := data[:n]
				for _, dst := range [][]byte{nil, make([]byte, 0, n/2), make([]byte, 5, n+64)} {
					out := enc.EncodeAll(src, dst)
					got, err := dec.DecodeAll(out[len(dst):], nil)
					if err != nil || !bytes.Equal(got, src) {
						t.Fatalf("%v %s %d: err=%v, equal=%v", lv, name, n, err, bytes.Equal(got, src))
					}
					if name == "random" && n >= 4096 && len(out)-len(dst) > n+n/100+32 {
						t.Fatalf("%v random %d: %d bytes of output", lv, n, len(out)-len(dst))
					}
					if name == "skewed" && n >= 4096 && len(out)-len(dst) > n*3/4 {
						t.Fatalf("%v skewed %d: %d bytes of output, literals not compressed", lv, n, len(out)-len(dst))
					}
				}
			}
		}
	}
}
