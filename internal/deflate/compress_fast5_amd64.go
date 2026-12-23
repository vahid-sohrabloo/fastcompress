//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useF5LoopAsm selects f5LoopAsm and f6LoopAsm for the search of
// deflateCompressFast5. It needs only amd64; the switch exists for the
// assembly equivalence tests.
var useF5LoopAsm bool

func init() {
	cpu.RegisterAsm("deflate.f5Loop", &useF5LoopAsm, func() bool { return true })
}

// The constants compress_fast5_amd64.s uses (the fsLoopState and
// deflateFreqs layouts are asserted in compress_fastest_small_amd64.go).
const (
	_ = uint(f5Order-16) + uint(16-f5Order)
	_ = uint(f5LazyMax-8) + uint(8-f5LazyMax)
	_ = uint(f5SkipLog-5) + uint(5-f5SkipLog)
	_ = uint(f6SkipLog-6) + uint(6-f6SkipLog)
	_ = uint(f5InsertStep-5) + uint(5-f5InsertStep)
	_ = uint(f6InsertStep-2) + uint(2-f6InsertStep)
	_ = uint(f5EndMax-30) + uint(30-f5EndMax)
	_ = uint(f6EndMax-64) + uint(64-f6EndMax)
	_ = uint(f5HashMulL-58295818150454627) + uint(58295818150454627-f5HashMulL)
	_ = uint(fsHashMul4-2654435761) + uint(2654435761-fsHashMul4)
	_ = uint(fsInputMargin - 13)
	_ = uint(matchfinderWindowSize-32768) + uint(32768-matchfinderWindowSize)
	_ = uint(fastSeqStoreLength-8192) + uint(8192-fastSeqStoreLength)
	_ = uint(seqLengthShift-23) + uint(23-seqLengthShift)
)

// f5LoopAsm runs the search loop of deflateCompressFast5 at level 5 for
// one segment (see compress_fast5_amd64.s).
//
//go:noescape
func f5LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)

// f6LoopAsm is f5LoopAsm at level 6.
//
//go:noescape
func f6LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
