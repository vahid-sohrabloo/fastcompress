// Not in libdeflate: the hash chains matchfinder of hc_matchfinder.go with
// its chains stored as rows of links. The row of a position holds the next
// hcRowLinks positions of its chain (the low 16 bits first), not only the
// next one: inserting a position before the head h of its chain writes
// h followed by the first hcRowLinks-1 links of h's row. A walk then loads
// one row per hcRowLinks nodes instead of one next_tab entry per node, so
// the chain of dependent loads is that many times shorter. The nodes are
// visited in the same order, with the same cutoff and depth limits, so the
// results and the hash tables are those of hcMatchfinder, and the low link
// of every inserted position's row is its next_tab entry.
//
// A link is right as long as every node before it in the chain is in the
// window: a row is overwritten only when its position leaves the window (a
// later position with the same row index is a full window later), and the
// links of a row are used in order, each only after the node before it was
// found in range. The links after an out-of-range node (including those of
// rows never written for this input) are never used. A slide rebases every
// 16-bit link on its own, as it does next_tab.
//
// The cost is a load of the head's row at each insertion, a table four
// times as large as next_tab (256 KiB instead of 64 KiB) and its slide. On
// an AMD EPYC 9454P (Silesia files) the lazy levels gain 2-18% at level 5
// and 44-69% at levels 8 and 9, and lose 2-3% on data with few matches
// (x-ray); the greedy levels (depth <= 16, most positions inserted without
// a search) keep hcMatchfinder.

package deflate

import "encoding/binary"

// hcRowLinks is the number of links in a row.
const hcRowLinks = 4

// useHCRows selects hcRowMatchfinder for the lazy compressors (levels
// hcRowsMinLevel..9; hcRowsDefault: on where the assembly loop has it, amd64
// and arm64; a variable for the tests).
var useHCRows = hcRowsDefault

// hcRowsGo selects the rows also when the assembly loop is off. The Go loop
// with the rows is up to 10% slower than without on data with few matches
// (x-ray), so only the tests set it, to compare the Go and assembly loops.
var hcRowsGo bool

// hcRowsMinInput: inputs (history included) of at most this many bytes
// keep hcMatchfinder. On 1 KiB buffers the rows were 2-3% slower at levels
// 5 and 6 (few deep searches), and a fresh Compressor then does not
// allocate rowMf. It is hcSparseClearMax, so that a run with the rows is
// never followed by a sparse clear: switching between the two matchfinders
// costs no init that the run would not do anyway (see matchfinder_clear.go).
const hcRowsMinInput = hcSparseClearMax

// hcRowMatchfinder is hcMatchfinder with rows of links instead of
// next_tab. The hash tables are hcMatchfinder's.
type hcRowMatchfinder struct {
	hash3Tab [1 << hcMatchfinderHash3Order]mfPos
	hash4Tab [1 << hcMatchfinderHash4Order]mfPos

	// rowTab[pos] holds the hcRowLinks nodes after the node of pos in its
	// chain, the next one in the low 16 bits.
	rowTab [matchfinderWindowSize]uint64
}

// init empties the hash tables (rowTab is left as is, like next_tab).
func (mf *hcRowMatchfinder) init() {
	matchfinderInit(mf.hash3Tab[:])
	matchfinderInit(mf.hash4Tab[:])
}

// slideWindow rebases every position, each link of rowTab on its own.
func (mf *hcRowMatchfinder) slideWindow() {
	matchfinderRebase(mf.hash3Tab[:])
	matchfinderRebase(mf.hash4Tab[:])
	for i, v := range mf.rowTab {
		// matchfinderRebase on each 16-bit lane: a negative link becomes
		// -32768, a nonnegative one gets the sign bit set.
		neg := (v & 0x8000800080008000) >> 15 * 0xFFFF
		mf.rowTab[i] = v&^neg | 0x8000800080008000
	}
}

// link inserts the node of curPos before head, the head of its chain.
func (mf *hcRowMatchfinder) link(curPos uint32, head mfPos) {
	mf.rowTab[curPos&hcPosMask] = mf.rowTab[int(head)&hcPosMask]<<16 | uint64(uint16(head))
}

// hcRowWalk is the position of a chain walk: row holds the n (>= 1) nodes
// after the current one.
type hcRowWalk struct {
	row uint64
	n   uint
}

// next returns the node after the current one, which becomes the current
// one.
func (w *hcRowWalk) next(mf *hcRowMatchfinder) mfPos {
	node := mfPos(uint16(w.row))
	w.row >>= 16
	w.n--
	if w.n == 0 {
		w.row, w.n = mf.rowTab[int(node)&hcPosMask], hcRowLinks
	}
	return node
}

// skipTo is hcMatchfinder.skipTo (full hash orders).
func (mf *hcRowMatchfinder) skipTo(inBase, inNext int) int {
	k := (inNext - inBase) / matchfinderWindowSize
	if k == 1 {
		mf.slideWindow()
	} else if k > 1 {
		mf.init()
	}
	return inBase + k*matchfinderWindowSize
}

// skipRun is hcMatchfinder.skipRun (full hash orders).
func (mf *hcRowMatchfinder) skipRun(in []byte, inBase, start, end int, nextHashes *[2]uint32) int {
	p := max(start, end-matchfinderWindowSize)
	inBase = mf.skipTo(inBase, p)
	seq := loadLE32(in, p)
	nextHashes[0] = lzHash(seq&0xFFFFFF, hcMatchfinderHash3Order)
	nextHashes[1] = lzHash(seq, hcMatchfinderHash4Order)
	mf.skipBytes(in, &inBase, p, len(in), uint32(end-p), nextHashes)
	return inBase
}

// longestMatch is hcMatchfinder.longestMatch, statement for statement but
// for the chain walk.
func (mf *hcRowMatchfinder) longestMatch(in []byte, inBase *int, inNext int, bestLen, maxLen, niceLen,
	maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32) {
	depthRemaining := maxSearchDepth
	bestMatchptr := inNext
	curPos := uint32(inNext - *inBase)

	if curPos == matchfinderWindowSize {
		mf.slideWindow()
		*inBase += matchfinderWindowSize
		curPos = 0
	}
	base := *inBase
	cutoff := mfPos(curPos - matchfinderWindowSize)

	if maxLen < 5 {
		return bestLen, 0
	}

	hash3 := nextHashes[0] & hcHash3Mask
	hash4 := nextHashes[1] & hcHash4Mask

	curNode3 := mf.hash3Tab[hash3]
	curNode4 := mf.hash4Tab[hash4]

	mf.hash3Tab[hash3] = mfPos(curPos)

	// The row of the head holds the nodes after it, the walk's first row.
	mf.hash4Tab[hash4] = mfPos(curPos)
	w := hcRowWalk{mf.rowTab[int(curNode4)&hcPosMask], hcRowLinks}
	mf.rowTab[curPos&hcPosMask] = w.row<<16 | uint64(uint16(curNode4))

	nextHashseq := loadLE32(in, inNext+1)
	nextHashes[0] = lzHash(nextHashseq&0xFFFFFF, hcMatchfinderHash3Order)
	nextHashes[1] = lzHash(nextHashseq, hcMatchfinderHash4Order)

	var matchptr int
	if bestLen < 4 {
		if curNode3 <= cutoff {
			return bestLen, uint32(inNext - bestMatchptr)
		}

		seq4 := loadLE32(in, inNext)

		if bestLen < 3 {
			matchptr = base + int(curNode3)
			if loadLE32(in, matchptr)&0xFFFFFF == seq4&0xFFFFFF {
				bestLen = 3
				bestMatchptr = matchptr
			}
		}

		if curNode4 <= cutoff {
			return bestLen, uint32(inNext - bestMatchptr)
		}

		for {
			matchptr = base + int(curNode4)

			if loadLE32(in, matchptr) == seq4 {
				break
			}

			curNode4 = w.next(mf)
			depthRemaining--
			if curNode4 <= cutoff || depthRemaining == 0 {
				return bestLen, uint32(inNext - bestMatchptr)
			}
		}

		bestMatchptr = matchptr
		bestLen = lzExtend(in, inNext, bestMatchptr, 4, maxLen)
		if bestLen >= niceLen {
			return bestLen, uint32(inNext - bestMatchptr)
		}
		curNode4 = w.next(mf)
		depthRemaining--
		if curNode4 <= cutoff || depthRemaining == 0 {
			return bestLen, uint32(inNext - bestMatchptr)
		}
	} else if curNode4 <= cutoff || bestLen >= niceLen {
		return bestLen, uint32(inNext - bestMatchptr)
	}

	seqFirst := loadLE32(in, inNext)
	for {
		seqLast := loadLE32(in, inNext+int(bestLen)-3)
		for {
			matchptr = base + int(curNode4)

			if loadLE32(in, matchptr+int(bestLen)-3) == seqLast &&
				loadLE32(in, matchptr) == seqFirst {
				break
			}

			curNode4 = w.next(mf)
			depthRemaining--
			if curNode4 <= cutoff || depthRemaining == 0 {
				return bestLen, uint32(inNext - bestMatchptr)
			}
		}

		if l := lzExtend(in, inNext, matchptr, 4, maxLen); l > bestLen {
			bestLen = l
			bestMatchptr = matchptr
			if bestLen >= niceLen {
				return bestLen, uint32(inNext - bestMatchptr)
			}
		}

		curNode4 = w.next(mf)
		depthRemaining--
		if curNode4 <= cutoff || depthRemaining == 0 {
			return bestLen, uint32(inNext - bestMatchptr)
		}
	}
}

// skipBytes is hcMatchfinder.skipBytes (full hash orders).
func (mf *hcRowMatchfinder) skipBytes(in []byte, inBase *int, inNext, inEnd int, count uint32,
	nextHashes *[2]uint32) {
	if int(count)+5 > inEnd-inNext {
		return
	}

	curPos := uint32(inNext - *inBase)
	hash3 := nextHashes[0]
	hash4 := nextHashes[1]
	next := in[inNext+1 : inNext+int(count)+4]
	for len(next) >= 4 {
		if curPos == matchfinderWindowSize {
			mf.slideWindow()
			*inBase += matchfinderWindowSize
			curPos = 0
		}
		mf.hash3Tab[hash3&hcHash3Mask] = mfPos(curPos)
		mf.link(curPos, mf.hash4Tab[hash4&hcHash4Mask])
		mf.hash4Tab[hash4&hcHash4Mask] = mfPos(curPos)

		nextHashseq := binary.LittleEndian.Uint32(next)
		next = next[1:]
		hash3 = lzHash(nextHashseq&0xFFFFFF, hcMatchfinderHash3Order)
		hash4 = lzHash(nextHashseq, hcMatchfinderHash4Order)
		curPos++
	}
	nextHashes[0] = hash3
	nextHashes[1] = hash4
}
