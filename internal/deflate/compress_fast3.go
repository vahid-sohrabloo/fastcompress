// Not a port: the level 3 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at
// most fsMaxInput bytes, in the style of klauspost/compress's level 3. It
// is the level 2 search of compress_fast2.go (see there) with:
//
//   - Two entries per bucket, the newest two positions of the hash, both
//     tried at each position searched (the longer match is taken).
//   - A slower skip over data without matches (f3SkipLog).
//   - One of each f3InsertStep positions a match covers inserted (6, as
//     klauspost/compress, was slower at the same size), and its
//     second-to-last one. A table of order 15 was slower on 1 MiB inputs.
//
// On JSON and the Silesia corpus (4 KiB to 16 MiB) this is about 1.0-1.3x
// as fast as klauspost/compress's level 3 at about the same size (smaller
// on JSON and XML; x-ray, which klauspost/compress stores up to 4 KiB,
// aside).

package deflate

import "math/bits"

const (
	// The order of the table (greedyState.f3Tab, 512 KiB).
	f3Order = 16
	// The search advances 2 + (bytes since the last match) >> f3SkipLog
	// positions after a miss.
	f3SkipLog = 7
	// One of each f3InsertStep positions a match covers is inserted.
	f3InsertStep = 9
)

// f3Hash returns the table index of the 6 bytes in the low bits of u.
func f3Hash(u uint64) uint32 {
	return uint32(((u << 16) * 227718039650203) >> (64 - f3Order))
}

// useFast3 reports whether deflateCompressFast3 compresses an n-byte input
// (level 3 only), on the terms of useFastestSmall.
func (c *Compressor) useFast3(n int) bool {
	return c.compressionLevel == 3 && c.fastTerms(n)
}

// f3Insert makes p (relative to base) the newest entry of bucket h.
func f3Insert(tbl *[1 << f3Order][2]uint32, h, p uint32) {
	b := &tbl[h]
	b[1] = b[0]
	b[0] = p
}

// f3Len returns the length of the match of at least 4 bytes at s and t (at
// least 12 bytes remain at s).
func f3Len(in []byte, s, t int) uint32 {
	if v := loadLE64(in, t+4) ^ loadLE64(in, s+4); v != 0 {
		return 4 + uint32(bits.TrailingZeros64(v)>>3)
	}
	return lzExtend(in, s, t, 12, uint32(min(deflateMaxMatchLen, len(in)-s)))
}

// deflateCompressFast3 compresses in (len(in) >= fsMinInput) as described
// above. c.pg.f3Tab is allocated (by SetSmallInputTuning).
func deflateCompressFast3(c *Compressor, in []byte, os *outputBitstream) {
	pg := c.pg
	tbl := pg.f3Tab
	base, prime, wrap := c.fastBegin(&pg.f2Base, len(in), false)
	if wrap != 0 {
		fsRebase2(tbl[:], wrap)
	}

	seqs := pg.sequences[:]
	seq := 0
	c.beginSequences(&seqs[0])
	litlen := &c.freqs.litlen
	matched := 0 // bytes of the block covered by matches
	// not in C: CompressChunk's history in[:c.histLen] goes into the table
	// (from prime on), and the search starts after it.
	for p := prime; p < c.histLen; p++ {
		f3Insert(tbl, f3Hash(loadLE64(in, p)), base+uint32(p))
	}
	blockBegin, nextEmit, s := c.histLen, c.histLen, c.histLen
	for {
		sLimit := fsLimit(s, len(in))
		if useF3LoopAsm {
			// The loop "outer" below in assembly; it returns at the end of
			// the segment, or when the sequence store is full (the block
			// then ends as below, and it goes on after the match).
			st := fsLoopState{s: s, nextEmit: nextEmit, seq: seq, matched: matched, sLimit: sLimit, base: base, count: 1}
			for {
				f3LoopAsm(tbl, &c.freqs, &seqs[0], in, &st)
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
		outer:
			for {
				var t int
				var l uint32
				for {
					cv := loadLE64(in, s)
					var h uint32
					var b [2]uint32
					h = f3Hash(cv)
					b = tbl[h]
					tbl[h] = [2]uint32{base + uint32(s), b[0]}
					if r := b[0] - base; fsValid(s, r) && uint32(cv) == loadLE32(in, int(r)) {
						t, l = int(r), f3Len(in, s, int(r))
						if r1 := b[1] - base; fsValid(s, r1) && uint32(cv) == loadLE32(in, int(r1)) {
							if l1 := f3Len(in, s, int(r1)); l1 > l {
								t, l = int(r1), l1
							}
						}
						break
					}
					if r := b[1] - base; fsValid(s, r) && uint32(cv) == loadLE32(in, int(r)) {
						t, l = int(r), f3Len(in, s, int(r))
						break
					}
					s1 := s + 1
					h = f3Hash(cv >> 8)
					b = tbl[h]
					tbl[h] = [2]uint32{base + uint32(s1), b[0]}
					if r := b[0] - base; fsValid(s1, r) && uint32(cv>>8) == loadLE32(in, int(r)) {
						t, l = int(r), f3Len(in, s1, int(r))
						if r1 := b[1] - base; fsValid(s1, r1) && uint32(cv>>8) == loadLE32(in, int(r1)) {
							if l1 := f3Len(in, s1, int(r1)); l1 > l {
								t, l = int(r1), l1
							}
						}
						s = s1
						break
					}
					if r := b[1] - base; fsValid(s1, r) && uint32(cv>>8) == loadLE32(in, int(r)) {
						t, l = int(r), f3Len(in, s1, int(r))
						s = s1
						break
					}
					s += 2 + (s-nextEmit)>>f3SkipLog
					if s > sLimit {
						break outer
					}
				}
				for {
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

					// Insert one of each f3InsertStep positions the match
					// covers, from its third, then its second-to-last, and look
					// for a match at s.
					for i := begin + 2; i < s-8; i += f3InsertStep {
						f3Insert(tbl, f3Hash(loadLE64(in, i)), base+uint32(i))
					}
					x := loadLE64(in, s-2)
					f3Insert(tbl, f3Hash(x), base+uint32(s-2))
					cv := loadLE64(in, s)
					h := f3Hash(cv)
					b := tbl[h]
					tbl[h] = [2]uint32{base + uint32(s), b[0]}
					l = 0
					if r := b[0] - base; fsValid(s, r) && uint32(cv) == loadLE32(in, int(r)) {
						t, l = int(r), f3Len(in, s, int(r))
					}
					if r := b[1] - base; fsValid(s, r) && uint32(cv) == loadLE32(in, int(r)) {
						if l1 := f3Len(in, s, int(r)); l1 > l {
							t, l = int(r), l1
						}
					}
					if l == 0 {
						s++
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
