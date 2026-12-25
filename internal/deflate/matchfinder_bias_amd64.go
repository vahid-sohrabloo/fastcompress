//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

// hcBiasAsm: the amd64 assembly loops have biased variants
// (matchfinder_bias.go).
const hcBiasAsm = true

// greedyLoopBiasAsm is greedyLoopAsm for a biased run: st.inCurBase is minus
// the bias, the cutoff is the bias - 1 at every position, and no block split
// statistics are gathered.
//
//go:noescape
func greedyLoopBiasAsm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte, st *greedyLoopState)

// greedyLoopBiasNoH3Asm is greedyLoopBiasAsm without hash3 (hc_nohash3.go).
//
//go:noescape
func greedyLoopBiasNoH3Asm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte,
	st *greedyLoopState)

// lazyLoopBiasAsm is lazyLoopAsm for a biased run, as greedyLoopBiasAsm.
//
//go:noescape
func lazyLoopBiasAsm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte, st *lazyLoopState)

// lazyRowLoopBiasAsm is lazyRowLoopAsm for a biased run, as
// greedyLoopBiasAsm.
//
//go:noescape
func lazyRowLoopBiasAsm(pg *greedyState, mf *hcRowMatchfinder, freqs *deflateFreqs, stats *blockSplitStats,
	in []byte, st *lazyLoopState)
