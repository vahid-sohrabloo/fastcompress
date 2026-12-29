// Not a port: the level 2 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at
// most fsMaxInput bytes, in the style of klauspost/compress's level 2. It is
// the level 1 search of compress_fastest_small.go (see there) with three
// differences, which find more and longer matches:
//
//   - The table has 1 << f2Order entries, indexed by a hash of 6 bytes (4
//     found more but shorter matches, 5 longer ones at more cost: on JSON
//     and the Silesia corpus 6 gave the smallest output and was fastest).
//   - A long stretch without matches is crossed more slowly (f2SkipLog).
//   - Three of each seven positions a match covers are inserted into the
//     table, and its second-to-last one (not its last).
//
// On JSON and the Silesia corpus (4 KiB to 16 MiB) this is 1.0-1.6x as fast
// as klauspost/compress's level 2 at about the same size (within 0.9
// points; x-ray, which klauspost/compress stores, aside), and 1.3-6x as
// fast as level 2 without the tuning, for 0-13% more output.

package deflate

import "math/bits"

const (
	// The order of the table (greedyState.f2Tab): 17 was no smaller, 15
	// slightly larger on JSON.
	f2Order = 16
	// The search advances 2 + (bytes since the last match) >> f2SkipLog
	// positions after a miss.
	f2SkipLog = 6
)

// f2Hash returns the table index of the 6 bytes in the low bits of u.
func f2Hash(u uint64) uint32 {
	return uint32(((u << 16) * 227718039650203) >> (64 - f2Order))
}

// useFast2 reports whether deflateCompressFast2 compresses an n-byte input
// (level 2 only), on the terms of useFastestSmall.
func (c *Compressor) useFast2(n int) bool {
	return c.compressionLevel == 2 && c.fastTerms(n)
}

// deflateCompressFast2 compresses in (len(in) >= fsMinInput) as described
// above. c.pg.f2Tab is allocated (by SetSmallInputTuning).
func deflateCompressFast2(c *Compressor, in []byte, os *outputBitstream) {
	pg := c.pg
	tbl := pg.f2Tab
	base, prime, wrap := c.fastBegin(&pg.f2Base, len(in), false)
	if wrap != 0 {
		fsRebase(tbl[:], wrap)
	}

	seqs := pg.sequences[:]
	seq := 0
	c.beginSequences(&seqs[0])
	litlen := &c.freqs.litlen
	matched := 0 // bytes of the block covered by matches
	// not in C: CompressChunk's history in[:c.histLen] goes into the table
	// (from prime on), and the search starts after it.
	for p := prime; p < c.histLen; p++ {
		tbl[f2Hash(loadLE64(in, p))] = base + uint32(p)
	}
	blockBegin, nextEmit, s := c.histLen, c.histLen, c.histLen
	for {
		sLimit := fsLimit(s, len(in))
		if useF2LoopAsm {
			// The loop "outer" below in assembly; it returns at the end of
			// the segment, or when the sequence store is full (the block
			// then ends as below, and it goes on after the match).
			st := fsLoopState{s: s, nextEmit: nextEmit, seq: seq, matched: matched, sLimit: sLimit, base: base, count: 1}
			for {
				f2LoopAsm(tbl, &c.freqs, &seqs[0], in, &st)
				if st.ret == 0 {
					break
				}
				c.finishFastestSmall(nil, os, in[blockBegin:st.s], nil, seqs[:st.seq+1], st.matched, true, false)
				if os.overflow {
					return
				}
				blockBegin, st.seq = st.s, 0
				c.beginSequences(&seqs[0])
				st.matched = 0
				st.mode = 1
			}
			s, nextEmit, seq, matched = st.s, st.nextEmit, st.seq, st.matched
		} else {
			cv := loadLE64(in, s)
		outer:
			for {
				var t int
				for {
					h := f2Hash(cv)
					rel := tbl[h] - base
					tbl[h] = base + uint32(s)
					if t = int(rel); fsValid(s, rel) && uint32(cv) == loadLE32(in, t) {
						break
					}
					s1 := s + 1
					h = f2Hash(cv >> 8)
					rel = tbl[h] - base
					tbl[h] = base + uint32(s1)
					if t = int(rel); fsValid(s1, rel) && uint32(cv>>8) == loadLE32(in, t) {
						s = s1
						break
					}
					s += 2 + (s-nextEmit)>>f2SkipLog
					if s > sLimit {
						break outer
					}
					cv = loadLE64(in, s)
				}
				for {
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

					offset := uint32(s - t)
					offsetSlot := deflateGetOffsetSlot(offset)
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
					matched += int(l)
					sq := &seqs[seq]
					sq.litrunlenAndLength = uint32(s-nextEmit) | l<<seqLengthShift
					sq.offset = uint16(offset)
					sq.offsetSlot = uint16(offsetSlot)
					seq++
					seqs[seq].litrunlenAndLength = 0
					begin := s
					s += int(l)
					nextEmit = s

					if seq >= fastSeqStoreLength && s < len(in) {
						c.finishFastestSmall(nil, os, in[blockBegin:s], nil, seqs[:seq+1], matched, true, false)
						if os.overflow {
							return
						}
						blockBegin, seq = s, 0
						c.beginSequences(&seqs[0])
						matched = 0
					}
					if s >= sLimit {
						break outer
					}

					// Insert three of each seven positions the match covers,
					// from its third, then its second-to-last, and look for a
					// match at s.
					for i := begin + 2; i < s-8; i += 7 {
						x := loadLE64(in, i)
						tbl[f2Hash(x)] = base + uint32(i)
						tbl[f2Hash(x>>16)] = base + uint32(i+2)
						tbl[f2Hash(loadLE64(in, i+4))] = base + uint32(i+4)
					}

					x := loadLE64(in, s-2)
					tbl[f2Hash(x)] = base + uint32(s-2)
					cv = x >> 16
					h := f2Hash(cv)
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
		s = max(sLimit, nextEmit)
		if s > blockBegin {
			c.finishFastestSmall(nil, os, in[blockBegin:s], in[nextEmit:s], seqs[:seq+1], matched, true, false)
			if os.overflow {
				return
			}
			c.beginSequences(&seqs[0])
			matched = 0
		}
		blockBegin, nextEmit, seq = s, s, 0
	}
	c.finishFastestSmall(nil, os, in[blockBegin:], in[nextEmit:], seqs[:seq+1], matched, true, !c.nonFinal)
}
