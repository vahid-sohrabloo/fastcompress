// Not a port: the level 5 and 6 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at
// most fsMaxInput bytes, in the style of klauspost/compress's levels 5 and
// 6. Two tables, each of order 16:
//
//   - A long one, indexed by a hash of 7 bytes, with the newest two
//     positions per bucket, tried first: a hit there is usually a long
//     match and ends the search.
//   - A short one, indexed by a hash of 4 bytes, with one position.
//
// A match of less than f5LazyMax bytes found in the short table (at level
// 6 in either) is compared with the matches of the next position in both
// tables (which inserts it). A match of less than 30 bytes (level 6: 64)
// is compared with the two of the long table at its end, moved back by its
// length, 2 bytes later (the extension backwards takes those 2 bytes back
// if they match). After a miss the search advances 1 + (bytes since the
// last match) >> 5 positions (level 6: >> 6); one of each 5 (level 6: 2)
// positions a match covers is inserted. Tables of order 15 were 5-10%
// slower on 64 KiB to 1 MiB (more false candidates) for 0.05-0.1% more
// output.
//
// On the Silesia corpus in 4 KiB to 1 MiB pieces level 5 is 1.25-1.35x as
// fast as klauspost/compress's level 5 for 0-1.6% less output, level 6
// 1.2-1.35x as fast as its level 6 for 1% less to 0.2% more; both are
// 1.45-1.7x as fast as without the tuning for 2-5.5% (level 6: 1.5-5%) more
// output.

package deflate

import "math/bits"

const (
	// The order of the tables (greedyState.f5Short, 256 KiB, and
	// greedyState.f5Long, 512 KiB).
	f5Order = 16
	// A match of at least f5LazyMax bytes is taken without a look at the
	// next position.
	f5LazyMax = 8
	// After a miss the search advances 1 + (bytes since the last match) >>
	// f5SkipLog positions (level 6: f6SkipLog).
	f5SkipLog, f6SkipLog = 5, 6
	// One of each f5InsertStep (level 6: f6InsertStep) positions a match
	// covers is inserted.
	f5InsertStep, f6InsertStep = 5, 2
	// A match of less than f5EndMax (level 6: f6EndMax) bytes gets the
	// check at its end.
	f5EndMax, f6EndMax = 30, 64
	// The multiplier of f5HashL.
	f5HashMulL = 58295818150454627
)

// f5HashS returns the short table index of the 4 bytes in the low bits of u.
func f5HashS(u uint64) uint32 {
	return (uint32(u) * 2654435761) >> (32 - f5Order)
}

// f5HashL returns the long table index of the 7 bytes in the low bits of u.
func f5HashL(u uint64) uint32 {
	return uint32(((u << 8) * f5HashMulL) >> (64 - f5Order))
}

// useFast5 reports whether deflateCompressFast5 compresses an n-byte input
// (levels 5 and 6 only), on the terms of useFastestSmall.
func (c *Compressor) useFast5(n int) bool {
	return (c.compressionLevel == 5 || c.compressionLevel == 6) && c.fastTerms(n)
}

// f5Len returns the length of the match at s and t (t before s) of at
// least 4 bytes, whose first 8 bytes differ in the bits of v. At least 12
// bytes remain at s.
func f5Len(in []byte, s, t int, v uint64) uint32 {
	if v != 0 {
		return uint32(bits.TrailingZeros64(v) >> 3)
	}
	return f5Extend(in, s, t)
}

// f5Extend is f5Len for 8 matching bytes (apart so that f5Len inlines).
//
//go:noinline
func f5Extend(in []byte, s, t int) uint32 {
	return lzExtend(in, s, t, 8, uint32(min(deflateMaxMatchLen, len(in)-s)))
}

// deflateCompressFast5 compresses in (len(in) >= fsMinInput) as described
// above. c.pg.f5Short and c.pg.f5Long are allocated (by SetSmallInputTuning).
func deflateCompressFast5(c *Compressor, in []byte, os *outputBitstream) {
	pg := c.pg
	short, long := pg.f5Short, pg.f5Long
	base, prime, wrap := c.fastBegin(&pg.f2Base, len(in), false)
	if wrap != 0 {
		fsRebase(short[:], wrap)
		fsRebase2(long[:], wrap)
	}
	deep := c.compressionLevel == 6
	skipLog, insertStep, endMax := f5SkipLog, f5InsertStep, uint32(f5EndMax)
	if deep {
		skipLog, insertStep, endMax = f6SkipLog, f6InsertStep, f6EndMax
	}

	seqs := pg.sequences[:]
	seq := 0
	c.beginSequences(&seqs[0])
	litlen := &c.freqs.litlen
	matched := 0
	// not in C: CompressChunk's history in[:c.histLen] goes into the table
	// (from prime on), and the search starts after it.
	for p := prime; p < c.histLen; p++ {
		x := loadLE64(in, p)
		h := f5HashL(x)
		long[h] = [2]uint32{base + uint32(p), long[h][0]}
		short[f5HashS(x)] = base + uint32(p)
	}
	blockBegin, nextEmit, s := c.histLen, c.histLen, c.histLen
	for {
		sLimit := fsLimit(s, len(in))
		if useF5LoopAsm {
			// The loop "outer" below in assembly; it returns at the end of
			// the segment, or when the sequence store is full (the block
			// then ends as below, and it goes on after the match).
			st := fsLoopState{s: s, nextEmit: nextEmit, seq: seq, matched: matched, sLimit: sLimit, base: base}
			for {
				if deep {
					f6LoopAsm(short, long, &c.freqs, &seqs[0], in, &st)
				} else {
					f5LoopAsm(short, long, &c.freqs, &seqs[0], in, &st)
				}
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
				lazy := deep
				for {
					cv := loadLE64(in, s)
					hs, hl := f5HashS(cv), f5HashL(cv)
					sc, lb := short[hs], long[hl]
					p := base + uint32(s)
					short[hs] = p
					long[hl] = [2]uint32{p, lb[0]}
					// lb[1] is older than lb[0]: not valid if lb[0] is not.
					if r := lb[0] - base; fsValid(s, r) {
						r1 := lb[1] - base
						if v := loadLE64(in, int(r)) ^ cv; uint32(v) == 0 {
							t, l = int(r), f5Len(in, s, int(r), v)
							if fsValid(s, r1) {
								if v := loadLE64(in, int(r1)) ^ cv; uint32(v) == 0 {
									if l1 := f5Len(in, s, int(r1), v); l1 > l {
										t, l = int(r1), l1
									}
								}
							}
							break
						}
						if fsValid(s, r1) {
							if v := loadLE64(in, int(r1)) ^ cv; uint32(v) == 0 {
								t, l = int(r1), f5Len(in, s, int(r1), v)
								break
							}
						}
					}
					if r := sc - base; fsValid(s, r) {
						if v := loadLE64(in, int(r)) ^ cv; uint32(v) == 0 {
							t, l = int(r), f5Len(in, s, int(r), v)
							lazy = true
							break
						}
					}
					s += 1 + (s-nextEmit)>>skipLog
					if s > sLimit {
						break outer
					}
				}

				if l < f5LazyMax && lazy {
					// The next position (12 bytes remain there): a longer match
					// there wins (the byte at s is then a literal, unless the
					// extension backwards takes it into the match).
					s1 := s + 1
					cv1 := loadLE64(in, s1)
					h := f5HashL(cv1)
					b := long[h]
					long[h] = [2]uint32{base + uint32(s1), b[0]}
					if r := b[0] - base; fsValid(s1, r) {
						if v := loadLE64(in, int(r)) ^ cv1; uint32(v) == 0 {
							if l1 := f5Len(in, s1, int(r), v); l1 > l {
								s, t, l = s1, int(r), l1
							}
						}
						if r := b[1] - base; deep && fsValid(s1, r) {
							if v := loadLE64(in, int(r)) ^ cv1; uint32(v) == 0 {
								if l1 := f5Len(in, s1, int(r), v); l1 > l {
									s, t, l = s1, int(r), l1
								}
							}
						}
					}
					if s != s1 {
						h := f5HashS(cv1)
						r := short[h] - base
						short[h] = base + uint32(s1)
						if fsValid(s1, r) {
							if v := loadLE64(in, int(r)) ^ cv1; uint32(v) == 0 {
								if l1 := f5Len(in, s1, int(r), v); l1 > l {
									s, t, l = s1, int(r), l1
								}
							}
						}
					}
				}

				// The end of the match: a longer one 2 bytes later.
				if e := s + int(l); l < endMax && e <= sLimit {
					b := long[f5HashL(loadLE64(in, e))]
					s2, l0 := s+2, int(l)
					cv2 := loadLE64(in, s2)
					if r := b[0] - base; fsValid(e, r) && int(r) >= l0-2 {
						t2 := int(r) - l0 + 2
						if v := loadLE64(in, t2) ^ cv2; uint32(v) == 0 {
							if l2 := f5Len(in, s2, t2, v); l2 > l {
								s, t, l = s2, t2, l2
							}
						}
						if r := b[1] - base; fsValid(e, r) && int(r) >= l0-2 {
							t2 := int(r) - l0 + 2
							if v := loadLE64(in, t2) ^ cv2; uint32(v) == 0 {
								if l2 := f5Len(in, s2, t2, v); l2 > l {
									s, t, l = s2, t2, l2
								}
							}
						}
					}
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
				if s > sLimit {
					break outer
				}
				// Insert one of each insertStep positions the match covers,
				// from its second, into the long table and the next one into
				// the short table, then the last one into both.
				for i := begin + 1; i < s-2; i += insertStep {
					x := loadLE64(in, i)
					h := f5HashL(x)
					long[h] = [2]uint32{base + uint32(i), long[h][0]}
					short[f5HashS(x>>8)] = base + uint32(i+1)
				}
				x := loadLE64(in, s-1)
				h := f5HashL(x)
				long[h] = [2]uint32{base + uint32(s-1), long[h][0]}
				short[f5HashS(x)] = base + uint32(s-1)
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
