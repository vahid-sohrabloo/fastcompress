//go:build amd64 && !appengine && !noasm && !purego && gc

package adler32

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useAVX2 selects the AVX2 loop of adler32_amd64.s.
var useAVX2 bool

func init() {
	cpu.RegisterAsm("adler32.avx2", &useAVX2, func() bool { return cpu.X86.HasAVX2 })
}

// avx2MinLen is the shortest input given to updateAVX2; below it the Go
// loop is as fast.
const avx2MinLen = 4

// updateAVX2 returns Update(adler, p[:n]) for the n bytes at p.
// Preconditions: n > 0, p holds n bytes.
//
//go:noescape
func updateAVX2(adler uint32, p *byte, n int) uint32

// updateVec adds p to adler in assembly when it can, returning the bytes
// left for the Go loop (all of p or none).
func updateVec(adler uint32, p []byte) (uint32, []byte) {
	if !useAVX2 || len(p) < avx2MinLen {
		return adler, p
	}
	return updateAVX2(adler, &p[0], len(p)), nil
}
