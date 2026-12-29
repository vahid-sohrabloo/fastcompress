// Not a port: the level 1 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at most fsMaxInput
// (1 GiB) bytes, history included, and of the Huffman tables
// (huffman_table.go) for inputs of at most smallInputMax bytes without
// history, compressed without SetSkipIncompressible's SkipSafe (SkipFast's estimate runs first, in
// runImpl, and this search stores incompressible blocks itself). It is a faster, simpler search than libdeflate's
// level 1, in the style of klauspost/compress's fast flate levels:
//
//   - One table of 1 << fsOrder positions, indexed by a hash of 4 bytes (6
//     above smallInputMax): one probe per position and no chains. Two
//     positions are searched from each 8-byte load. On single JSON documents
//     of up to 64 KiB the hash of 6 bytes gave 0.3-1 points more output
//     (fewer short matches); above, 1-14% less (JSON, the Silesia corpus),
//     at least as fast.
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
//     not on the earlier calls (but for a CompressNextChunk, whose run
//     continues with the entries of the chunk before, fastBegin).
//
// On amd64 and arm64 the search loop of a segment runs in assembly
// (fsLoopAsm, compress_fastest_small_{amd64,arm64}.s), with the same output:
// 1.04-1.2x as fast on JSON and the Silesia corpus on amd64, 1.1-1.2x on the
// Silesia corpus on arm64.
//
// A block with hardly any matches and bytes that look random is stored
// without counting its symbols and building codes (fsIncompressible).
//
// The literals and matches go into the sequences of level 1 and the blocks
// out through finishBlock, as at level 1: a block ends when the sequence
// store is full and at the end of each segment of about fsSegmentLength
// bytes, so an input of up to 64 KiB is one block unless the store fills.
// (A block cut short by the end of a segment follows one of a full store, of
// at least 32 KiB, so CompressBound's count of the blocks holds.) On
// 1-64 KiB JSON this is about 1.2-1.9x as fast as level 1 without the
// tuning, for 2-5.5% more output (see SetSmallInputTuning).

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
	// position past the input (fsValid).
	fsBaseMin = smallInputMax
	fsBaseMax = 1<<32 - 4*smallInputMax
	// The largest input searched: it fits between the two bases, and its
	// positions in an int32.
	fsMaxInput = 1 << 30
	// The segment length, so the soft maximum block length (libdeflate's
	// level 1 has 65535). On JSON of 72 KiB to 1 MiB 128 KiB was 3-9%
	// faster than 64 KiB at the same size, and 300000 no faster.
	fsSegmentLength = 128 << 10

	// A block is stored if its matches cover at most 1/fsStoreMatchedDiv of
	// it and fsSamplePieces pieces of fsSamplePiece bytes, spread over it,
	// have about the byte histogram of random data: at most 1.3 times as many
	// pairs of equal bytes (random data is within 1.3 by more than 6 standard
	// deviations). Other codes than of 8 bits could then save at most
	// log2(1.3) = 0.38 bits per byte, 4.7%, if the sample is typical, and
	// usually about half of that, less their header. (Blocks of compressed
	// data with 1.2-1.3 times saved 0.3% with codes. A sample with fewer
	// equal pairs than its block lets a few through that lose more.)
	fsStoreMatchedDiv = 128
	fsSamplePieces    = 16
	fsSamplePiece     = 32
	fsSample          = fsSamplePieces * fsSamplePiece
	fsSampleMaxPairs  = fsSample * (fsSample - 1) / 2 / 256 * 13 / 10
)

// fsIncompressible reports whether block, of which matches cover matched
// bytes, is to be stored as described above.
func fsIncompressible(block []byte, matched int) bool {
	if len(block) < fsSample || matched > len(block)/fsStoreMatchedDiv {
		return false
	}
	if useSampleAsm {
		return samplePairsAsm(&block[0], len(block)/fsSamplePieces, fsSamplePiece, fsSampleMaxPairs)
	}
	var counts [256]uint16
	pairs := uint32(0)
	// One piece in each of fsSamplePieces equal parts, at a different place
	// in each (158/256 is about the golden ratio), as pieces at equal
	// distances could all hit the same field of fixed-size records. All of
	// them: any fewer can all hit the random fields of some records.
	// The count only grows: a piece past the bound decides (compressible
	// data, the common case, is out after a piece or two).
	part := len(block) / fsSamplePieces
	for i := range fsSamplePieces {
		at := i*part + (part-fsSamplePiece)*(i*158&255)>>8
		for _, b := range (*[fsSamplePiece]byte)(block[at:]) {
			pairs += uint32(counts[b])
			counts[b]++
		}
		if pairs > fsSampleMaxPairs {
			return false
		}
	}
	return true
}

// fsLimit returns where the segment of an n-byte input that begins at begin
// stops being searched: n - fsInputMargin if it is the last one, else its
// end (at least minBlockLength before n).
func fsLimit(begin, n int) int {
	if end := chooseMaxBlockEnd(begin, n, fsSegmentLength); end < n {
		return end
	}
	return n - fsInputMargin
}

// fsHashMul4 and fsHashMul6 are the multipliers of fsHashW for 4 bytes
// (shift 32: the same index as fsHash) and 6 bytes (shift 16).
const (
	fsHashMul4 = 2654435761
	fsHashMul6 = 227718039650203
)

// fsHashW returns the table index of the 8-sh/8 bytes in the low bits of u:
// fsHash for sh 32 and mul fsHashMul4, a hash of 6 bytes for sh 16 and mul
// fsHashMul6.
func fsHashW(u uint64, sh uint, mul uint64) uint32 {
	return uint32(((u << (sh & 63)) * mul) >> (64 - fsOrder))
}

// fsHash returns the table index of the 4 bytes in the low bits of u.
func fsHash(u uint64) uint32 {
	return (uint32(u) * 2654435761) >> (32 - fsOrder)
}

// fsValid reports whether rel (a table entry minus the base, wrapped in
// uint32) is a position before s within the window. An entry of an earlier
// call (or a zero entry) is below the base, and base + len(in) is at most
// fsBaseMax, so rel is past the input: in uint64 s - rel - 1 then wraps to
// a large value. (In int on 32-bit platforms rel would be negative, a
// position before the input, and in uint32 s - rel - 1 would wrap to a
// small one.)
func fsValid(s int, rel uint32) bool {
	return uint64(s)-uint64(rel)-1 < matchfinderWindowSize
}

// useFastestSmall reports whether deflateCompressFastestSmall compresses
// an n-byte input, history included (level 1 only): with the tuning
// (fastTerms), or with a Huffman table for a small one without history.
func (c *Compressor) useFastestSmall(n int) bool {
	return c.fastTerms(n) || c.huff != nil && n >= huffMinBlock && n <= smallInputMax && c.histLen == 0 &&
		(!c.skipIncompressible || c.skip.fast)
}

// fastTerms reports whether the searches of the small-input tuning
// (compress_fastest_small.go, compress_fast{2,3,4,5}.go) take an n-byte
// input, of which the first c.histLen bytes are history. The search and the
// segment limits (fsLimit) need fsMinInput bytes after the history.
func (c *Compressor) fastTerms(n int) bool {
	return c.smallInput && n <= fsMaxInput && n-c.histLen >= fsMinInput && (!c.skipIncompressible || c.skip.fast)
}

// fastBegin starts a run of one of those searches on n bytes, the first
// c.histLen of them history, and returns the base of its table entries and
// the first history position to insert before the search. next is the base
// after the last run; it is advanced. wide is the search's choice of hash.
//
// Usually the whole history is inserted. When the run continues the stream
// of the last run (CompressNextChunk) and that run used the same table and
// hash, the table holds the history already: the base is then set back, so
// that the entries map to the same bytes in this input, and only the
// positions after the last one that run could search are inserted.
//
// If wrap is not 0 the bases are used up and start again at fsBaseMin: the
// caller must then lower every entry by wrap (fsRebase). Neither that nor
// the entries of earlier streams change the output.
func (c *Compressor) fastBegin(next *uint32, n int, wide bool) (base uint32, prime int, wrap uint32) {
	base = *next
	if c.fastNext && c.fastWide == wide {
		base -= uint32(c.histLen)
		prime = max(0, c.histLen-(fsInputMargin-2))
	}
	if uint64(base)+uint64(n) > fsBaseMax {
		wrap = base - fsBaseMin
		base = fsBaseMin
	}
	*next = base + uint32(n)
	c.fastRan, c.fastWide = true, wide
	return base, prime, wrap
}

// fsRebase lowers the entries of tbl by d; those below d become zero
// entries (never valid, as every entry below fsBaseMin).
func fsRebase(tbl []uint32, d uint32) {
	for i, e := range tbl {
		tbl[i] = max(e, d) - d
	}
}

// fsRebase2 is fsRebase for buckets of two.
func fsRebase2(tbl [][2]uint32, d uint32) {
	for i := range tbl {
		fsRebase(tbl[i][:], d)
	}
}

// fsLoopState is the state of the search loop fsLoopAsm runs (the locals
// of deflateCompressFastestSmall's loop "outer"); its layout is asserted
// in compress_fastest_small_amd64.go.
type fsLoopState struct {
	s, nextEmit, seq, matched, sLimit int
	base                              uint32
	count                             uint32 // 1: count the symbols
	mode                              int    // 0: search from s; 1: s is the end of a match
	ret                               int    // 1: the sequence store is full; 0: the segment ended
	wide                              uint32 // 1: the hash of 6 bytes
	begin                             int    // f2LoopAsm, f3LoopAsm, f4LoopAsm, mode 1: the start of that match
}

// deflateCompressFastestSmall compresses in (len(in) >= fsMinInput) as
// described above. c.pf.fsTab is allocated (by
// allocFastestSmall).
func deflateCompressFastestSmall(c *Compressor, in []byte, os *outputBitstream) {
	pf := c.pf
	tbl := pf.fsTab
	base, prime, wrap := c.fastBegin(&pf.fsBase, len(in), len(in) > smallInputMax)
	if wrap != 0 {
		fsRebase(tbl[:], wrap)
	}

	seqs := pf.sequences[:]
	seq := 0
	c.beginSequences(&seqs[0])
	litlen := &c.freqs.litlen
	huff := c.huff
	if len(in) > smallInputMax || c.histLen > 0 {
		huff = nil
	}
	matched := 0             // bytes of the block covered by matches
	count := !huff.useNext() // whether the search counts the symbols
	// The hash: of 4 bytes up to smallInputMax, of 6 above (longer matches
	// on larger inputs, fewer on small ones; see the comment above).
	sh, mul, wide := uint(32), uint64(fsHashMul4), uint32(0)
	if len(in) > smallInputMax {
		sh, mul, wide = 16, fsHashMul6, 1
	}
	// not in C: CompressChunk's history in[:c.histLen] goes into the table
	// (from prime on), and the search starts after it.
	for p := prime; p < c.histLen; p++ {
		tbl[fsHashW(loadLE64(in, p), sh, mul)] = base + uint32(p)
	}
	blockBegin, nextEmit, s := c.histLen, c.histLen, c.histLen
	// The input is searched in segments that end at sLimit (constant in the
	// search loop, which is faster than a limit that follows the blocks).
	for {
		sLimit := fsLimit(s, len(in))
		if useFsLoopAsm {
			// The loop "outer" below in assembly; it returns at the end of
			// the segment, or when the sequence store is full (the block
			// then ends as below, and it goes on after the match).
			st := fsLoopState{s: s, nextEmit: nextEmit, seq: seq, matched: matched, sLimit: sLimit, base: base, wide: wide}
			for {
				st.count = 0
				if count {
					st.count = 1
				}
				if wide != 0 {
					fsLoop6Asm(tbl, &c.freqs, &seqs[0], in, &st)
				} else {
					fsLoopAsm(tbl, &c.freqs, &seqs[0], in, &st)
				}
				if st.ret == 0 {
					break
				}
				c.finishFastestSmall(huff, os, in[blockBegin:st.s], nil, seqs[:st.seq+1], st.matched, count, false)
				if os.overflow {
					return
				}
				blockBegin, st.seq = st.s, 0
				c.beginSequences(&seqs[0])
				st.matched, count = 0, !huff.useNext()
				st.mode = 1
			}
			s, nextEmit, seq, matched = st.s, st.nextEmit, st.seq, st.matched
		} else {
			cv := loadLE64(in, s)
		outer:
			for {
				// Search for a match at s or s+1, then further on.
				var t int
				for {
					h := fsHashW(cv, sh, mul)
					rel := tbl[h] - base
					tbl[h] = base + uint32(s)
					if t = int(rel); fsValid(s, rel) && uint32(cv) == loadLE32(in, t) {
						break
					}
					s1 := s + 1
					h = fsHashW(cv>>8, sh, mul)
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
					offset := uint32(s - t)
					offsetSlot := deflateGetOffsetSlot(offset)
					if count {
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
						litlen[deflateFirstLenSym+uint32(deflateLengthSlot[l])]++
						c.freqs.offset[offsetSlot]++
					}
					matched += int(l)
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
						c.finishFastestSmall(huff, os, in[blockBegin:s], nil, seqs[:seq+1], matched, count, false)
						if os.overflow {
							return
						}
						blockBegin, seq = s, 0
						c.beginSequences(&seqs[0])
						matched, count = 0, !huff.useNext()
					}
					if s >= sLimit {
						break outer
					}

					// Insert the last two positions of the match, and look for a
					// match at s.
					x := loadLE64(in, s-2)
					tbl[fsHashW(x, sh, mul)] = base + uint32(s-2)
					tbl[fsHashW(x>>8, sh, mul)] = base + uint32(s-1)
					cv = x >> 16
					h := fsHashW(cv, sh, mul)
					rel := tbl[h] - base
					tbl[h] = base + uint32(s)
					if t = int(rel); !fsValid(s, rel) || uint32(cv) != loadLE32(in, t) {
						s++
						cv = loadLE64(in, s)
						break
					}
				}
			}

		}
		if sLimit == len(in)-fsInputMargin {
			break
		}

		// The end of a segment: end the block there, or after the match
		// that reaches past it, unless it ended there already (full
		// sequence store).
		s = max(sLimit, nextEmit)
		if s > blockBegin {
			c.finishFastestSmall(huff, os, in[blockBegin:s], in[nextEmit:s], seqs[:seq+1], matched, count, false)
			if os.overflow {
				return
			}
			c.beginSequences(&seqs[0])
			matched, count = 0, !huff.useNext()
		}
		blockBegin, nextEmit, seq = s, s, 0
	}

	// The literals after the last match, and the final block.
	c.finishFastestSmall(huff, os, in[blockBegin:], in[nextEmit:], seqs[:seq+1], matched, count, !c.nonFinal)
}
