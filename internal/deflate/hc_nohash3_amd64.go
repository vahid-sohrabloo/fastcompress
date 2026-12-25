//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

// hcNoH3Asm: the amd64 assembly greedy loop has variants without hash3
// (hc_nohash3.go).
const hcNoH3Asm = true

// greedyLoopNoH3Asm is greedyLoopAsm without hash3: for a block with
// st.minLen >= 4; hash3_tab is not read or written and st.nextHash3 is left
// as it is.
//
//go:noescape
func greedyLoopNoH3Asm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte, st *greedyLoopState)
