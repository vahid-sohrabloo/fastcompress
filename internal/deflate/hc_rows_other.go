//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// hcRowsDefault: no assembly for the rows in this build.
const hcRowsDefault = false

// hcRowsMinLevel: the lowest level that uses the rows (in the tests).
const hcRowsMinLevel = 5

// hcRowLongestMatchAsmForTest is the Go method.
func hcRowLongestMatchAsmForTest(mf *hcRowMatchfinder, in []byte, inBase *int, inNext int,
	bestLen, maxLen, niceLen, maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32) {
	return mf.longestMatch(in, inBase, inNext, bestLen, maxLen, niceLen, maxSearchDepth, nextHashes)
}

// lazyRowLoopAsm is never called: deflateCompressLazyGeneric calls it only
// when hcRowsDefault is true.
func lazyRowLoopAsm(*greedyState, *hcRowMatchfinder, *deflateFreqs, *blockSplitStats, []byte, *lazyLoopState) {
}
