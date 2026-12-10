// Not a port: the level 1 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at most smallInputMax
// (64 KiB) bytes, compressed without history and without
// SetSkipIncompressible. It is a faster, simpler search than libdeflate's
// level 1, in the style of klauspost/compress's fast flate levels:
//
//   - One table of 1 << fsOrder positions, indexed by a hash of 4 bytes: one
//     probe per position and no chains. Two positions are searched from each
//     8-byte load.
//   - After a miss the search advances 2 + (bytes since the last match) >>
//     fsSkipLog positions, so that a long stretch without matches is crossed
//     quickly (its bytes are output as literals).
//   - A match found is extended forwards (up to DEFLATE_MAX_MATCH_LEN) and
//     backwards over the literals not output yet. Of the positions it covers
//     only the last two are inserted into the table; the position after it
//     is searched at once for another match.
//   - The table is never emptied. An entry holds its position plus the
//     base of its call (fastestState.fsBase), which grows by the input
//     length every call, so the entries of earlier calls (and the zero
//     entries of a new table) map to positions past the input and are
//     rejected by the window check. The output depends only on the input,
//     not on the earlier calls.
//
// The literals and matches go into the sequences of level 1 and the blocks
// out through finishBlock, as at level 1 (a block ends when the sequence
// store is full, else at the end of the input). On 1-64 KiB JSON this is
// about 1.2-1.9x as fast as level 1 without the tuning, for 2-5.5% more
// output (see SetSmallInputTuning).

package deflate

import "math/bits"

const (
	// The order of the table (fastestState.fsTab).
	fsOrder = 14
	// The search advances 2 + (bytes since the last match) >> fsSkipLog
	// positions after a miss.
	fsSkipLog = 5
	// Bytes after the last position s searched with s+1 (so that 12 bytes
	// remain at a match found at s+1).
	fsInputMargin = 13
	// The smallest input searched (smaller ones are output as literals by
	// the level 1 path; Compress and CompressChunk pass on fewer than 52
	// bytes at level 1 anyway).
	fsMinInput = 2 * fsInputMargin
	// The first base, and the largest before the table is emptied: an
	// entry of an earlier call, or a zero entry, then always maps to a
	// position past an input of at most smallInputMax bytes.
	fsBaseMin = smallInputMax
	fsBaseMax = 1<<32 - 4*smallInputMax
)

// fsHash returns the table index of the 4 bytes in the low bits of u.
func fsHash(u uint64) uint32 {
	return (uint32(u) * 2654435761) >> (32 - fsOrder)
}

// fsValid reports whether rel (a table entry minus the base, wrapped in
// uint32) is a position before s within the window. An entry of an earlier
// call (or a zero entry) is below the base, so rel is at least 2^32 -
// 4*smallInputMax: in uint64 s - rel - 1 then wraps to a large value. (In
// int on 32-bit platforms rel would be negative, a position before the
// input, and in uint32 s - rel - 1 would wrap to a small one.)
func fsValid(s int, rel uint32) bool {
	return uint64(s)-uint64(rel)-1 < matchfinderWindowSize
}

// useFastestSmall reports whether deflateCompressFastestSmall compresses
// an n-byte input (level 1 only).
func (c *Compressor) useFastestSmall(n int) bool {
	return c.smallInput && n <= smallInputMax && n >= fsMinInput && c.histLen == 0 && !c.skipIncompressible
}

// deflateCompressFastestSmall compresses in (len(in) >= fsMinInput) as
// described above. c.pf.fsTab is allocated (by SetSmallInputTuning).
func deflateCompressFastestSmall(c *Compressor, in []byte, os *outputBitstream) {
	pf := c.pf
	tbl := pf.fsTab
	if pf.fsBase > fsBaseMax {
		clear(tbl[:])
		pf.fsBase = fsBaseMin
	}
	base := pf.fsBase
	pf.fsBase += uint32(len(in))

	seqs := pf.sequences[:]
	seq := 0
	c.beginSequences(&seqs[0])
	litlen := &c.freqs.litlen
	blockBegin, nextEmit, s := 0, 0, 0
	sLimit := len(in) - fsInputMargin
	cv := loadLE64(in, 0)
outer:
	for {
		// Search for a match at s or s+1, then further on.
		var t int
		for {
			h := fsHash(cv)
			rel := tbl[h] - base
			tbl[h] = base + uint32(s)
			if t = int(rel); fsValid(s, rel) && uint32(cv) == loadLE32(in, t) {
				break
			}
			s1 := s + 1
			h = fsHash(cv >> 8)
			rel = tbl[h] - base
			tbl[h] = base + uint32(s1)
			if t = int(rel); fsValid(s1, rel) && uint32(cv>>8) == loadLE32(in, t) {
				s = s1
				break
			}
			s += 2 + (s-nextEmit)>>fsSkipLog
			if s > sLimit {
				break outer
			}
			cv = loadLE64(in, s)
		}
		for {
			// 4 bytes at s match those at t. Extend the match forwards
			// (at least 12 bytes remain at s) and backwards.
			maxLen := uint32(min(deflateMaxMatchLen, len(in)-s))
			var l uint32
			if v := loadLE64(in, t+4) ^ loadLE64(in, s+4); v != 0 {
				l = 4 + uint32(bits.TrailingZeros64(v)>>3)
			} else {
				l = lzExtend(in, s, t, 12, maxLen)
			}
			for t > 0 && s > nextEmit && l < deflateMaxMatchLen && in[t-1] == in[s-1] {
				s--
				t--
				l++
			}

			// Output the literals before the match, and the match.
			lits := in[nextEmit:s]
			for len(lits) >= 4 {
				litlen[lits[0]]++
				litlen[lits[1]]++
				litlen[lits[2]]++
				litlen[lits[3]]++
				lits = lits[4:]
			}
			for _, b := range lits {
				litlen[b]++
			}
			offset := uint32(s - t)
			offsetSlot := deflateGetOffsetSlot(offset)
			litlen[deflateFirstLenSym+uint32(deflateLengthSlot[l])]++
			c.freqs.offset[offsetSlot]++
			sq := &seqs[seq]
			sq.litrunlenAndLength = uint32(s-nextEmit) | l<<seqLengthShift
			sq.offset = uint16(offset)
			sq.offsetSlot = uint16(offsetSlot)
			seq++
			seqs[seq].litrunlenAndLength = 0
			s += int(l)
			nextEmit = s

			// End the block when the sequence store is full, unless the
			// input ends here: then the final block below takes the full
			// store (it has room for the end of the last sequence), not an
			// empty block after it.
			if seq >= fastSeqStoreLength && s < len(in) {
				c.finishBlock(os, in[blockBegin:s], seqs, false)
				if os.overflow {
					return
				}
				blockBegin, seq = s, 0
				c.beginSequences(&seqs[0])
			}
			if s >= sLimit {
				break outer
			}

			// Insert the last two positions of the match, and look for a
			// match at s.
			x := loadLE64(in, s-2)
			tbl[fsHash(x)] = base + uint32(s-2)
			tbl[fsHash(x>>8)] = base + uint32(s-1)
			cv = x >> 16
			h := fsHash(cv)
			rel := tbl[h] - base
			tbl[h] = base + uint32(s)
			if t = int(rel); !fsValid(s, rel) || uint32(cv) != loadLE32(in, t) {
				s++
				cv = loadLE64(in, s)
				break
			}
		}
	}

	// The literals after the last match, and the final block.
	for _, b := range in[nextEmit:] {
		c.chooseLiteral(uint32(b), &seqs[seq])
	}
	c.finishBlock(os, in[blockBegin:], seqs, !c.nonFinal)
}
