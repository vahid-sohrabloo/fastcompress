//go:build arm64 && !appengine && !noasm && !purego && gc

package deflate

import "unsafe"

// hcRowsDefault: the arm64 assembly loop has the rows (lazyRowLoopAsm).
const hcRowsDefault = true

// hcRowsMinLevel: the lowest level that uses the rows. On a Neoverse-N1
// (Silesia files) they gain 7% at level 7 and 14-19% at levels 8 and 9
// (x-ray, with few matches, loses 7-13%), but only 1-3% at levels 5 and 6,
// which on 4 KiB inputs lose as much.
const hcRowsMinLevel = 7

// The byte offsets of hcRowMatchfinder that hc_matchfinder_arm64.s uses
// (HASH4_OFF, NEXT_OFF) and the struct size its window slide rebases.
const (
	_ = uint(unsafe.Offsetof(hcRowMatchfinder{}.hash4Tab) - 65536)
	_ = uint(65536 - unsafe.Offsetof(hcRowMatchfinder{}.hash4Tab))
	_ = uint(unsafe.Offsetof(hcRowMatchfinder{}.rowTab) - 196608)
	_ = uint(196608 - unsafe.Offsetof(hcRowMatchfinder{}.rowTab))
	_ = uint(unsafe.Sizeof(hcRowMatchfinder{}) - 458752)
	_ = uint(458752 - unsafe.Sizeof(hcRowMatchfinder{}))
	_ = uint(hcRowLinks-4) + uint(4-hcRowLinks)
)

// hcRowLongestMatchAsmForTest is mf.longestMatch in assembly, with
// lazyRowLoopAsm's search (hcSearchRow), for the equivalence tests.
// Preconditions: those of hcLongestMatchAsmForTest.
//
//go:noescape
func hcRowLongestMatchAsmForTest(mf *hcRowMatchfinder, in []byte, inBase *int, inNext int,
	bestLen, maxLen, niceLen, maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32)

// lazyRowLoopAsm is lazyLoopAsm on the matchfinder mf (pg.rowMf) instead of
// pg.hcMf.
//
//go:noescape
func lazyRowLoopAsm(pg *greedyState, mf *hcRowMatchfinder, freqs *deflateFreqs, stats *blockSplitStats,
	in []byte, st *lazyLoopState)

// lazyRowLoopBiasAsm is lazyRowLoopAsm for a biased run, as
// greedyLoopBiasAsm.
//
//go:noescape
func lazyRowLoopBiasAsm(pg *greedyState, mf *hcRowMatchfinder, freqs *deflateFreqs, stats *blockSplitStats,
	in []byte, st *lazyLoopState)
