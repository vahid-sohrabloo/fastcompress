// Not in libdeflate: the matchfinders of levels 1 to 9 continued from one
// chunk of a stream to the next (CompressNextChunk), instead of being
// emptied and run through the up to 32 KiB of history again, which is most
// of the work of a small chunk.
//
// Why the output is that of CompressChunk: the tables of the ht and hc
// matchfinders depend only on which positions were inserted, in order, not
// on what the searches found. A chunk with a history starts from tables
// that hold every history position (at its own hash) and nothing else. The
// tables an earlier chunk left hold the same positions once those it did
// not insert are added: the last ones of the chunk, which had fewer than 5
// bytes after them or were in a match that ended there, and chunks stored
// without a search. What they hold besides are positions before the
// history. Those are a full window or more behind every position of the
// chunk, so out of range for all its searches, as an empty entry is, and
// every chain and bucket has them after the ones in range. The positions
// are relative to another base, which only moves the window slides, and a
// slide changes nothing that is in range.
//
// Only a run that had a history itself is continued. A run without one
// inserts its first position at hash 0, as C does, not at its own hash; it
// can leave hash3 out (hc_nohash3.go) or leave entries of earlier inputs
// below its bias (matchfinder_bias.go). So the second chunk of a stream
// inserts the history, and the ones after it continue.
//
// The bt matchfinder of levels 10 to 12 is not continued: the shape of its
// trees depends on the search depth spent on nodes that have left the
// window since.

package deflate

// keepTables records, at the end of a run over n bytes that ended with
// window base inBase, that the next chunk can continue its matchfinder.
func (c *Compressor) keepTables(inBase, n int) {
	c.kept = c.histLen > 0 && c.nonFinal && !c.smallInput && !c.os.overflow
	c.keptBase = inBase - n
}

// keptStart returns, for a run on in that may continue the kept hc or ht
// tables (c.keptNext), the window base in terms of in and the first history
// position they do not hold. isHead reports whether the position stored as
// pos is the latest one in the bucket of the 4 bytes seq: that is so for the
// last position inserted, and for none after it (no entry is above the last
// one). ok is false if there is no such position in the history.
func (c *Compressor) keptStart(in []byte, isHead func(seq uint32, pos int) bool) (inBase, start int, ok bool) {
	inBase = c.keptBase + c.histLen
	// The last position inserted is not below the base.
	for p := c.histLen - 1; p >= max(0, inBase); p-- {
		if isHead(loadLE32(in, p), p-inBase) {
			return inBase, p + 1, true
		}
	}
	return 0, 0, false
}

func (mf *hcMatchfinder) isHead(seq uint32, pos int) bool {
	return int(mf.hash4Tab[lzHash(seq, hcMatchfinderHash4Order)&hcHash4Mask]) == pos
}

func (mf *hcRowMatchfinder) isHead(seq uint32, pos int) bool {
	return int(mf.hash4Tab[lzHash(seq, hcMatchfinderHash4Order)&hcHash4Mask]) == pos
}

func (mf *htMatchfinder) isHead(seq uint32, pos int) bool {
	return int(mf.bucket(lzHash(seq, htMatchfinderHashOrder))[0]) == pos
}
