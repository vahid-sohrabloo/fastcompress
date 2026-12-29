// Not a port: the level 4 compressor of the small-input tuning
// (SetSmallInputTuning, small_input.go) for inputs of at
// most fsMaxInput bytes, in the style of klauspost/compress's level 4. It
// is the level 3 search of compress_fast3.go (see there; the table is the
// same one) with:
//
//   - A hash of 5 bytes, which finds more matches than one of 6 (on the
//     Silesia corpus in 4 KiB to 1 MiB pieces 1.7-2.4% less output; one of
//     4 bytes gave less again on binary data, more on text, and was 4-9%
//     slower).
//   - Lazy matching: after a match of less than f4LazyMax bytes the next
//     position is searched too, and a longer match there is taken.
//   - A faster skip over data without matches (f4SkipLog).
//
// On the Silesia corpus in 4 KiB to 1 MiB pieces this is 1.25-1.4x as fast
// as klauspost/compress's level 4 for 0.7-3.7% less output, and 1.5-1.6x as
// fast as level 4 without the tuning, for 1.6-5.7% more output.

package deflate

const (
	// The search advances 2 + (bytes since the last match) >> f4SkipLog
	// positions after a miss.
	f4SkipLog = 6
	// One of each f4InsertStep positions a match covers is inserted.
	f4InsertStep = 9
	// A match of at least f4LazyMax bytes is taken without a look at the
	// next position.
	f4LazyMax = 32
)

// f4Hash returns the table index of the 5 bytes in the low bits of u.
func f4Hash(u uint64) uint32 {
	return uint32(((u << 24) * 227718039650203) >> (64 - f3Order))
}

// useFast4 reports whether deflateCompressFast4 compresses an n-byte input
// (level 4 only), on the terms of useFastestSmall.
func (c *Compressor) useFast4(n int) bool {
	return c.compressionLevel == 4 && c.fastTerms(n)
}

// f4Probe makes p the newest entry of its bucket and returns the longer
// match of the bucket's two former entries, the newer on a tie (l == 0:
// neither matches 4 bytes within the window). At least 12 bytes remain at
// p.
func f4Probe(tbl *[1 << f3Order][2]uint32, in []byte, base uint32, p int) (t int, l uint32) {
	cv := loadLE64(in, p)
	h := f4Hash(cv)
	b := tbl[h]
	tbl[h] = [2]uint32{base + uint32(p), b[0]}
	if r := b[0] - base; fsValid(p, r) && uint32(cv) == loadLE32(in, int(r)) {
		t, l = int(r), f3Len(in, p, int(r))
	}
	if r := b[1] - base; fsValid(p, r) && uint32(cv) == loadLE32(in, int(r)) {
		if l1 := f3Len(in, p, int(r)); l1 > l {
			t, l = int(r), l1
		}
	}
	return t, l
}

// deflateCompressFast4 compresses in (len(in) >= fsMinInput) as described
// above. c.pg.f3Tab is allocated (by SetSmallInputTuning).
func deflateCompressFast4(c *Compressor, in []byte, os *outputBitstream) {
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
	matched := 0
	// not in C: CompressChunk's history in[:c.histLen] goes into the table
	// (from prime on), and the search starts after it.
	for p := prime; p < c.histLen; p++ {
		f3Insert(tbl, f4Hash(loadLE64(in, p)), base+uint32(p))
	}
	blockBegin, nextEmit, s := c.histLen, c.histLen, c.histLen
	for {
		sLimit := fsLimit(s, len(in))
		if useF4LoopAsm {
			// The loop "outer" below in assembly, as in deflateCompressFast3.
			st := fsLoopState{s: s, nextEmit: nextEmit, seq: seq, matched: matched, sLimit: sLimit, base: base, count: 1}
			for {
				f4LoopAsm(tbl, &c.freqs, &seqs[0], in, &st)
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
					if t, l = f4Probe(tbl, in, base, s); l != 0 {
						break
					}
					if t, l = f4Probe(tbl, in, base, s+1); l != 0 {
						s++
						break
					}
					s += 2 + (s-nextEmit)>>f4SkipLog
					if s > sLimit {
						break outer
					}
				}
				for {
					// Lazy matching: a longer match at the next position wins
					// (the byte at s is then a literal, unless the extension backwards
					// below takes it into the match). s+1 is at most sLimit,
					// so 12 bytes remain there.
					if l < f4LazyMax && s < sLimit {
						if t2, l2 := f4Probe(tbl, in, base, s+1); l2 > l {
							s++
							t, l = t2, l2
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
					if s >= sLimit {
						break outer
					}
					// Insert one of each f4InsertStep positions the match
					// covers, from its third, then its second-to-last, and look
					// for a match at s.
					for i := begin + 2; i < s-8; i += f4InsertStep {
						f3Insert(tbl, f4Hash(loadLE64(in, i)), base+uint32(i))
					}
					x := loadLE64(in, s-2)
					f3Insert(tbl, f4Hash(x), base+uint32(s-2))
					if t, l = f4Probe(tbl, in, base, s); l == 0 {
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
