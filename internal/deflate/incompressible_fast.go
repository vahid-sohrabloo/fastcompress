// Not a port: the estimate of SkipFast (SetSkipIncompressibleMode), for
// when the incompressible-data shortcut must cost about as little as
// storing the data. It looks at a sample of the data, as
// klauspost/compress's fast levels do, instead of at every byte as SkipSafe
// does (incompressible.go):
//
//   - A run is made of segments of skipFastSegLen bytes (the last one up
//     to skipFastSegLen + MIN_BLOCK_LENGTH, so that no shorter remainder is
//     left after it); an input, or a rest of one, of at least skipFastMin
//     bytes is one segment.
//   - A segment passes when its bytes look random (fastSample: 16 pieces
//     of 32 bytes spread over it, of 16 bytes in a segment below 16 KiB,
//     have about the byte histogram of random data, as fsIncompressible
//     checks) and a sparse search finds matches over at most
//     1/fsStoreMatchedDiv of it (fastScan). The search probes one position
//     at a time with a hash table of 4 bytes, inserting each position it
//     probes, and after a miss advances 1 + (bytes since the last match)
//     >> skipFastSkipLog positions, as the small-input level 1 search does
//     (compress_fastest_small.go); from level 4 on, the step is at most
//     about skipFastMaxStep (an eighth of it above level 6). A match found
//     counts its length times the step (at most skipFastMaxWeight when the
//     step has no limit), as the positions inserted around its source are
//     about that far apart.
//   - The table covers the whole run and the window before it (fastPrime),
//     so that repeats of earlier data are seen.
//   - A segment that fails is checked again in pieces of skipFastPiece
//     bytes, and the run takes in those before the first that fails.
//
// The search therefore crosses a random segment in a few hundred probes at
// levels 1 to 3, and in one probe per about 60 bytes at levels 4 to 6 (8
// above). It misses repeats spread thinly over random-looking data (short
// matches at varying distances), more of them the lower the level, and
// such data is then stored where SkipSafe compresses it: klauspost/
// compress's levels 1 to 6 store as much of it, measured. Data that is
// only a little compressible (JPEG, deflate streams: 0.5-2% smaller with
// codes) is stored too.
//
// An input that is incompressible from its start (after any history) to
// its end is stored before c.impl runs (runImpl), so that its matchfinder
// is not even set up. Otherwise a run found starts at a block start, and
// the look-ahead (incompressibleStart, on a grid of skipFastPiece bytes,
// without SkipSafe's refinement) ends the block before a run there. After a
// probe that fails, none runs for skipFastPiece bytes. The matchfinder
// state after a run and CompressBound's argument are as for SkipSafe (a
// run is made of whole segments and pieces, at least skipFastPiece bytes,
// or is the rest of the input).

package deflate

import (
	"math"
	"math/bits"
)

const (
	// The segment length, and the shortest rest of the input the estimate
	// runs on (fastSample needs 256 bytes, fsIncompressible fsSample).
	skipFastSegLen = 64 << 10
	skipFastMin    = 1 << 10
	// The pieces a failed segment is checked in (so a run ends at most a
	// piece before the data that failed), and the look-ahead's grid.
	skipFastPiece = 8 << 10
	// The sparse search advances 1 + (bytes since the last match) >>
	// skipFastSkipLog positions after a miss.
	skipFastSkipLog = 4
	// The step is at most skipState.fastMaxStep (no limit at levels up to
	// 3, as in klauspost/compress's fast levels; skipFastMaxStep at levels
	// 4 to 6; an eighth of it above: the higher the level, the more of the
	// data is searched) less a pseudo-random jitter of less than a quarter
	// of it, so that some of the positions searched are that far after
	// inserted ones at any distance (a fixed step would see repeats at a
	// fixed distance only at multiples of it). The jitter does not depend
	// on the data, so that the next position does not wait for the load at
	// this one. Without a limit, a match counts at most skipFastMaxWeight
	// times its length.
	skipFastMaxStep   = 64
	skipFastMaxWeight = 16
	// fastSample's pieces in a segment shorter than skipFastSmallSeg.
	skipFastSmallSeg   = 16 << 10
	skipFastSmallPiece = 16
	// The order of skipState.fastTab, the table of the sparse search; a
	// shorter segment uses fewer of its entries (bits.Len of its length
	// less skipFastOrderGap, at least skipFastMinOrder).
	skipFastOrder    = 12
	skipFastMinOrder = 8
	skipFastOrderGap = 4
)

// runImpl runs c.impl on in (with c.histLen bytes of history) and then
// clearMatchfinder (matchfinder_clear.go). Not in C: with SkipFast, an
// input that is incompressible from the end of its history to its end is
// output as stored blocks without c.impl, which would set up its
// matchfinder first (for a small input, most of the work).
func (c *Compressor) runImpl(in []byte, os *outputBitstream) {
	if c.skipIncompressible && c.skip.fast && !c.huffmanOnly {
		if start := c.histLen; c.skip.fastEnd(in, start) == len(in) {
			c.writeStoredRange(os, in[start:], !c.nonFinal)
			return
		}
	}
	c.impl(c, in, os)
	c.clearMatchfinder(in)
}

// fastEnd is incompressibleEnd for SkipFast.
func (s *skipState) fastEnd(in []byte, start int) int {
	inEnd := len(in)
	if inEnd-start < skipFastMin || start < s.retry || start == s.fail {
		return start
	}
	s.stats.probes++
	// The byte histograms first: compressible data fails them, and then
	// needs no priming of the sparse search (the scans below would not
	// run).
	segEnd := chooseMaxBlockEnd(start, inEnd, skipFastSegLen)
	if pEnd := chooseMaxBlockEnd(start, segEnd, skipFastPiece); !fastSample(in[start:segEnd]) &&
		(pEnd == segEnd || !fastSample(in[start:pEnd])) {
		s.stats.stage2++
		s.stats.fails++
		s.retry = start + skipFastPiece
		return start
	}
	s.fastPrime(in, start)
	end := start
	for end < inEnd && end-start < skipMaxRun {
		segEnd := chooseMaxBlockEnd(end, inEnd, skipFastSegLen)
		s.stats.stage2++
		if s.fastPass(in, end, segEnd) {
			end = segEnd
			continue
		}
		// The run takes in the pieces of the failed segment before the
		// first that fails on its own (with the window before it primed
		// again: the failed scan inserted positions after it).
		if pEnd := chooseMaxBlockEnd(end, segEnd, skipFastPiece); pEnd != segEnd && fastSample(in[end:pEnd]) {
			s.fastPrime(in, end)
			for end < segEnd {
				pEnd = chooseMaxBlockEnd(end, segEnd, skipFastPiece)
				if !s.fastPass(in, end, pEnd) {
					break
				}
				end = pEnd
			}
		}
		break
	}
	if end == start {
		s.stats.fails++
		s.retry = start + skipFastPiece
		return start
	}
	s.stats.runs++
	if end != inEnd {
		s.fail = end
	}
	s.runStart, s.runEnd = start, end
	return end
}

// fastPrime empties the sparse search's table and runs the window before
// a (in[max(0, a-window):a]) through it, so that the scans from a see
// repeats of the data before them.
func (s *skipState) fastPrime(in []byte, a int) {
	s.fastOrigin = max(0, a-matchfinderWindowSize)
	n := len(in) - s.fastOrigin
	s.fastOrd = uint8(min(skipFastOrder, max(skipFastMinOrder, bits.Len(uint(n))-skipFastOrderGap)))
	clear(s.fastTab[:1<<s.fastOrd])
	if s.fastOrigin < a {
		s.fastScan(in, s.fastOrigin, a, math.MaxInt)
	}
}

// fastSample is fsIncompressible's byte-histogram test (without the
// matches), on pieces of skipFastSmallPiece bytes instead of fsSamplePiece
// in a segment shorter than skipFastSmallSeg: half the work, for a small
// input most of the estimate's, for a looser bound (random data is within
// 1.3 times as many equal pairs by 3.4 standard deviations on 256 bytes).
func fastSample(seg []byte) bool {
	if len(seg) >= skipFastSmallSeg {
		return fsIncompressible(seg, 0)
	}
	const sample = fsSamplePieces * skipFastSmallPiece
	const maxPairs = sample * (sample - 1) / 2 / 256 * 13 / 10
	if useSampleAsm {
		return samplePairsAsm(&seg[0], len(seg)/fsSamplePieces, skipFastSmallPiece, maxPairs)
	}
	var counts [256]uint16
	pairs := uint32(0)
	part := len(seg) / fsSamplePieces
	for i := range fsSamplePieces {
		at := i*part + (part-skipFastSmallPiece)*(i*158&255)>>8
		for _, b := range (*[skipFastSmallPiece]byte)(seg[at:]) {
			pairs += uint32(counts[b])
			counts[b]++
		}
		if pairs > maxPairs { // the count only grows (see fsIncompressible)
			return false
		}
	}
	return true
}

// fastPass reports whether in[a:b] passes SkipFast's estimate: its byte
// histogram (fastSample), and the sparse search, which continues from the
// scans of the data before it since fastPrime.
func (s *skipState) fastPass(in []byte, a, b int) bool {
	return fastSample(in[a:b]) && s.fastScan(in, a, b, (b-a)/fsStoreMatchedDiv)
}

// fastScan runs the sparse search over the positions a..b-1 (up to 8 bytes
// before the end of in), inserting the positions it probes, and reports
// whether the matches it finds, each counted as its length times the step
// at it, stay within limit.
func (s *skipState) fastScan(in []byte, a, b, limit int) bool {
	tab := s.fastTab[:1<<s.fastOrd]
	shift := 32 - s.fastOrd
	origin := s.fastOrigin
	maxStep, maxWeight := s.fastMaxStep, s.fastMaxStep
	if maxStep == 0 {
		maxStep, maxWeight = math.MaxInt, skipFastMaxWeight
	}
	jitter := uint32(max(s.fastMaxStep/4-1, 0))
	matched := 0
	k := uint32(0) // the jitter's sequence
	last := a      // the end of the last match
	end := min(b, len(in)-8)
	for p := a; p < end; {
		u := loadLE32(in, p)
		h := (u * 2654435761) >> shift
		e := tab[h]
		tab[h] = uint32(p - origin + 1)
		k += 0x9E3779B9
		step := min(1+(p-last)>>skipFastSkipLog, maxStep-int(k>>28&jitter))
		if q := int(e) - 1 + origin; e != 0 && q < p && p-q <= matchfinderWindowSize && loadLE32(in, q) == u {
			l := int(lzExtend(in, p, q, 4, uint32(min(len(in)-p, deflateMaxMatchLen))))
			// A match found stands for the step's positions: the
			// positions inserted around its source are that far apart
			// (at most skipFastMaxWeight without a limit on the step, so
			// that one 4-byte coincidence cannot fail a segment).
			if matched += l * min(step, maxWeight); matched > limit {
				return false
			}
			p += l
			last = p
			continue
		}
		p += step
	}
	return true
}
