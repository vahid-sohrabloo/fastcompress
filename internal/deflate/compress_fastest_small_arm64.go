//go:build arm64 && !appengine && !noasm && !purego && gc

package deflate

import (
	"unsafe"

	"github.com/vahid-sohrabloo/fastcompress/internal/cpu"
)

// useFsLoopAsm selects fsLoopAsm for the search of
// deflateCompressFastestSmall. It needs only arm64; the switch exists for
// the assembly equivalence tests.
var useFsLoopAsm bool

// useF2LoopAsm selects f2LoopAsm for the search of deflateCompressFast2,
// likewise.
var useF2LoopAsm bool

func init() {
	cpu.RegisterAsm("deflate.fsLoop", &useFsLoopAsm, func() bool { return true })
	cpu.RegisterAsm("deflate.f2Loop", &useF2LoopAsm, func() bool { return true })
}

// The layouts compress_fastest_small_arm64.s uses.
const (
	_ = uint(unsafe.Offsetof(fsLoopState{}.nextEmit)-8) + uint(8-unsafe.Offsetof(fsLoopState{}.nextEmit))
	_ = uint(unsafe.Offsetof(fsLoopState{}.seq)-16) + uint(16-unsafe.Offsetof(fsLoopState{}.seq))
	_ = uint(unsafe.Offsetof(fsLoopState{}.matched)-24) + uint(24-unsafe.Offsetof(fsLoopState{}.matched))
	_ = uint(unsafe.Offsetof(fsLoopState{}.sLimit)-32) + uint(32-unsafe.Offsetof(fsLoopState{}.sLimit))
	_ = uint(unsafe.Offsetof(fsLoopState{}.base)-40) + uint(40-unsafe.Offsetof(fsLoopState{}.base))
	_ = uint(unsafe.Offsetof(fsLoopState{}.count)-44) + uint(44-unsafe.Offsetof(fsLoopState{}.count))
	_ = uint(unsafe.Offsetof(fsLoopState{}.mode)-48) + uint(48-unsafe.Offsetof(fsLoopState{}.mode))
	_ = uint(unsafe.Offsetof(fsLoopState{}.ret)-56) + uint(56-unsafe.Offsetof(fsLoopState{}.ret))
	_ = uint(unsafe.Offsetof(fsLoopState{}.begin)-72) + uint(72-unsafe.Offsetof(fsLoopState{}.begin))
	_ = uint(fsOrder-14) + uint(14-fsOrder)
	_ = uint(f2Order-16) + uint(16-f2Order)
	_ = uint(f2SkipLog-6) + uint(6-f2SkipLog)
	_ = uint(fsInputMargin - 13)
	_ = uint(fsHashMul4-2654435761) + uint(2654435761-fsHashMul4)
	_ = uint(fsHashMul6-227718039650203) + uint(227718039650203-fsHashMul6)
	_ = uint(fsSkipLog-5) + uint(5-fsSkipLog)
	_ = uint(fastSeqStoreLength-8192) + uint(8192-fastSeqStoreLength)
	_ = uint(unsafe.Offsetof(deflateFreqs{}.offset)-1152) + uint(1152-unsafe.Offsetof(deflateFreqs{}.offset))
)

// fsLoopAsm runs the search loop of deflateCompressFastestSmall for one
// segment (see compress_fastest_small_arm64.s).
//
//go:noescape
func fsLoopAsm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)

// fsLoop6Asm is fsLoopAsm with the hash of 6 bytes (st.wide).
//
//go:noescape
func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)

// f2LoopAsm runs the search loop of deflateCompressFast2 for one segment
// (see compress_fastest_small_arm64.s).
//
//go:noescape
func f2LoopAsm(tbl *[1 << f2Order]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)

// useF3LoopAsm is false: there is no arm64 assembly search loop for deflateCompressFast3.
const useF3LoopAsm = false

// useF4LoopAsm is false, likewise, for deflateCompressFast4.
const useF4LoopAsm = false

func f3LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func f4LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}
