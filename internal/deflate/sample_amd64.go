//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useSampleAsm selects samplePairsAsm for the byte-histogram samples of
// fsIncompressible and fastSample. It needs only amd64; the switch exists
// for the equivalence tests.
var useSampleAsm bool

func init() {
	cpu.RegisterAsm("deflate.sample", &useSampleAsm, func() bool { return true })
}

// samplePairsAsm is the sample loop of fsIncompressible (fastSample) in
// assembly: over the fsSamplePieces pieces of piece bytes at
// i*part + (part-piece)*(i*158&255)>>8 from p, it counts the pairs of equal
// bytes, and reports whether they stay within maxPairs. It first prefetches
// the pieces (each a cache line or two that the compression has not read
// yet), so that their misses overlap, and it stops at the first piece past
// maxPairs. It needs piece <= part and 16*part bytes at p.
//
//go:noescape
func samplePairsAsm(p *byte, part, piece int, maxPairs uint32) bool
