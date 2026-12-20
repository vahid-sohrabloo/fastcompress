//go:build !amd64 || appengine || noasm || purego || !gc

package deflate

// useFsLoopAsm is false: there is no assembly search loop for
// deflateCompressFastestSmall in this build.
const useFsLoopAsm = false

func fsLoopAsm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}
