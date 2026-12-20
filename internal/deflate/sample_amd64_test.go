//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

import (
	"math/rand"
	"testing"
)

// samplePairsAsm answers as the Go sample loops (fsIncompressible,
// fastSample) on random, near-random and compressible data of many sizes:
// both piece sizes, and the bound crossed in every piece.
func TestSamplePairsAsmEquiv(t *testing.T) {
	defer func(use bool) { useSampleAsm = use }(useSampleAsm)
	r := rand.New(rand.NewSource(1))
	var ins [][]byte
	for _, n := range []int{fsSample, fsSample + 1, 1000, 1 << 10, 4097, 8 << 10, skipFastSmallSeg - 1, skipFastSmallSeg, 64 << 10, 70001} {
		for alpha := 2; alpha <= 256; alpha += 3 { // fewer symbols: more pairs
			b := make([]byte, n)
			for i := range b {
				b[i] = byte(r.Intn(alpha))
			}
			ins = append(ins, b)
		}
		ins = append(ins, jsonLike(uint64(n), n), structuredInput(uint64(n), n))
	}
	seen := [2]int{}
	for _, in := range ins {
		useSampleAsm = false
		wantFS, wantFast := fsIncompressible(in, 0), fastSample(in)
		useSampleAsm = true
		gotFS, gotFast := fsIncompressible(in, 0), fastSample(in)
		if gotFS != wantFS || gotFast != wantFast {
			t.Fatalf("%d bytes: asm %v %v, Go %v %v", len(in), gotFS, gotFast, wantFS, wantFast)
		}
		if wantFast {
			seen[1]++
		} else {
			seen[0]++
		}
	}
	if seen[0] == 0 || seen[1] == 0 {
		t.Fatalf("only one answer seen: %v", seen)
	}
}
