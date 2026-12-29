//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// useFsLoopAsm is false: there is no assembly search loop for
// deflateCompressFastestSmall in this build.
const useFsLoopAsm = false

// useF2LoopAsm is false, likewise, for deflateCompressFast2.
const useF2LoopAsm = false

// useF3LoopAsm is false, likewise, for deflateCompressFast3.
const useF3LoopAsm = false

// useF4LoopAsm is false, likewise, for deflateCompressFast4.
const useF4LoopAsm = false

func fsLoopAsm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func f2LoopAsm(tbl *[1 << f2Order]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func f3LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func f4LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}
