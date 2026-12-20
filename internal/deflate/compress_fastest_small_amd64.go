//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

import (
	"unsafe"

	"github.com/vahid-sohrabloo/fastcompress/internal/cpu"
)

// useFsLoopAsm selects fsLoopAsm for the search of
// deflateCompressFastestSmall. It needs only amd64; the switch exists for
// the assembly equivalence tests.
var useFsLoopAsm bool

func init() {
	cpu.RegisterAsm("deflate.fsLoop", &useFsLoopAsm, func() bool { return true })
}

// The layouts compress_fastest_small_amd64.s uses.
const (
	_ = uint(unsafe.Offsetof(fsLoopState{}.nextEmit)-8) + uint(8-unsafe.Offsetof(fsLoopState{}.nextEmit))
	_ = uint(unsafe.Offsetof(fsLoopState{}.seq)-16) + uint(16-unsafe.Offsetof(fsLoopState{}.seq))
	_ = uint(unsafe.Offsetof(fsLoopState{}.matched)-24) + uint(24-unsafe.Offsetof(fsLoopState{}.matched))
	_ = uint(unsafe.Offsetof(fsLoopState{}.sLimit)-32) + uint(32-unsafe.Offsetof(fsLoopState{}.sLimit))
	_ = uint(unsafe.Offsetof(fsLoopState{}.base)-40) + uint(40-unsafe.Offsetof(fsLoopState{}.base))
	_ = uint(unsafe.Offsetof(fsLoopState{}.count)-44) + uint(44-unsafe.Offsetof(fsLoopState{}.count))
	_ = uint(unsafe.Offsetof(fsLoopState{}.mode)-48) + uint(48-unsafe.Offsetof(fsLoopState{}.mode))
	_ = uint(unsafe.Offsetof(fsLoopState{}.ret)-56) + uint(56-unsafe.Offsetof(fsLoopState{}.ret))
	_ = uint(fsOrder-14) + uint(14-fsOrder)
	_ = uint(fsHashMul4-2654435761) + uint(2654435761-fsHashMul4)
	_ = uint(fsHashMul6-227718039650203) + uint(227718039650203-fsHashMul6)
	_ = uint(fsSkipLog-5) + uint(5-fsSkipLog)
	_ = uint(fastSeqStoreLength-8192) + uint(8192-fastSeqStoreLength)
	_ = uint(unsafe.Offsetof(deflateFreqs{}.offset)-1152) + uint(1152-unsafe.Offsetof(deflateFreqs{}.offset))
)

// fsLoopAsm runs the search loop of deflateCompressFastestSmall for one
// segment (see compress_fastest_small_amd64.s).
//
//go:noescape
func fsLoopAsm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)

// fsLoop6Asm is fsLoopAsm with the hash of 6 bytes (st.wide).
//
//go:noescape
func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
