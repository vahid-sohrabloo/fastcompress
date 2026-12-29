//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// useF5LoopAsm is false: there is no assembly search loop for
// deflateCompressFast5 in this build.
const useF5LoopAsm = false

func f5LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}

func f6LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState) {
	panic("unreachable")
}
