// Not a port: the opt-in incompressible-data shortcut
// (SetSkipIncompressible). libdeflate runs its full match search on every
// block and then, for data that does not compress (random bytes, or data
// that is already compressed), outputs stored blocks anyway. With the
// shortcut on, each parser estimates at the start of every block whether
// the data there can shrink; if it clearly cannot, the run of such data is
// output as stored blocks without any match search, and the parser
// continues with C's code after it. It also looks ahead on a fixed 32 KiB
// grid (each grid position is probed at most once per call), so that a
// block of compressible data is ended where an incompressible run starts
// (the run then starts the next block).
//
// The estimate runs in stages, so that compressible data (the common case)
// pays only the first:
//
//  1. A 1 KiB probe: the collision entropy of its byte histogram (from the
//     sum of the squared counts, kept as the bytes are counted, no
//     logarithms) must be at least about 7.2 bits per byte. Text and most
//     binary data stop here, most of them after the probe's first 256
//     bytes.
//  2. Segment by segment (16 KiB; the last one up to 21 KiB, so that no
//     shorter remainder is left after it), the estimated coded size of the
//     segment must be at least skipMinRatio of its size. The estimate is the
//     order-0 entropy of the segment's bytes (a lower bound on any Huffman
//     coding of them as literals; inside a run, of half of them) minus 8
//     bits for every position estimated to start an LZ77 match. An order-0
//     estimate alone cannot see LZ77 redundancy (a random 32 KiB chunk
//     repeated is 8 bits per byte, yet compresses to almost nothing), so the
//     same pass counts repeats in three ways, estimates of the number of
//     repeat positions whose blind spots the others cover:
//     - By content: position p is sampled when
//     (in[p] ^ in[p+1]) & 15 == 3 (1 in 16 positions of data that passes
//     the entropy test), and every sampled position of the segment and of
//     the window before the run is looked up in, then inserted into, a
//     small hash table. A sampled position whose 3 bytes equal those of the
//     entry at most 4 KiB back, or whose 4 bytes equal them less than a
//     window back (the matches libdeflate's parsers use), counts as 16
//     repeat positions. As the sample depends only on the bytes, both copies
//     of repeated data are sampled at the same bytes, whatever the data's
//     layout (fixed-size records included; a sample of every k-th position
//     sees the same bytes of every record and can miss them all). Its blind
//     spot is data with few distinct repeated strings, none of which may be
//     sampled.
//     - By position, for periodic data (the extreme of few distinct
//     strings): every 512th position whose 8 bytes equal those 1..64 bytes
//     back counts as 512, and every 128th position also goes through the
//     content table (counting as 128 when its 4 bytes repeat), which finds
//     long periodic runs of any period.
//     In random data such repeats are rare (a sampled 3-byte repeat about
//     once in eight segments), well within the budget the threshold leaves.
//     The counting stops as soon as the segment fails.
//
// A run ends at the first segment that fails, refined to 1 KiB: the run
// takes in the 1 KiB pieces after it that pass on their own, with every
// position counted (piecesPass), and a run found by the look-ahead takes
// in the passing pieces before it. Everything outside the run goes through
// C's code. A stage 2 that failed on strong repeats (estimated to save 5%
// or more) stops all probing for a backoff distance (1 MiB, doubled after
// each consecutive such failure up to 16 MiB), which bounds its cost on
// data that looks random but repeats (repeated random data); one that
// failed otherwise stops it for 64 KiB, which bounds its cost on data that
// looks random to stage 1 but is not quite (parts of JPEG files, small
// random pieces in compressible data).
//
// Matchfinder state: the positions of a skipped run are not searched, and
// all but its last window are never inserted into the matchfinder; the
// window base is advanced past them as C's sliding would have (skipTo: one
// slide for one window, the hash tables emptied for more, as two slides
// leave nothing in range anyway). Its last window (32 KiB, and never a
// position the parser already inserted) is then inserted as the bytes
// covered by a match are (skipRun; for the binary trees, one skip_byte per
// position), so that later data can match into it as in C. Every match
// found is therefore within the window and refers to bytes before the
// current position. The near-optimal parser starts the costs of the block
// after a run from the defaults, as C does after a big change in the
// statistics.
//
// The output from the first skipped range on can differ from libdeflate's
// (block boundaries around it, and the matchfinder state after it). Every
// skipped range is at least 8 KiB (or the rest of the input) and every
// block ended before one at least MIN_BLOCK_LENGTH long, so CompressBound's
// argument (no non-final block under MIN_BLOCK_LENGTH) still holds.

package deflate

import (
	"encoding/binary"
	"math"
	"math/bits"

	"github.com/vahid-sohrabloo/fastcompress/internal/hist"
)

const (
	// The probe of stage 1, the segment of stage 2, and the pieces by which
	// the ends of a run are refined.
	skipProbeLen   = 1 << 10
	skipSegmentLen = 16 << 10
	skipFineLen    = 1 << 10
	// The look-ahead's grid.
	skipGridLen = 32 << 10

	// Stage 1 passes when sum(count^2) * 256 <= probe^2 * skipProbeMaxSq /
	// skipProbeMaxSqDiv, i.e. sum(p^2) <= 1.75/256 (collision entropy >=
	// 8 - log2(1.75) = 7.19 bits per byte). Uniform random bytes give about
	// 1.25 (+- 0.075) on a 1 KiB probe.
	skipProbeMaxSq    = 7
	skipProbeMaxSqDiv = 4
	// The first skipQuickLen bytes of the probe reject when the ratio of
	// sum(count^2) * 256 to their number squared is above 4.
	skipQuickLen = 256

	// The content sample of stage 2: positions p with
	// (in[p] ^ in[p+1]) & (skipSampleRate-1) == skipSampleVal (1 in
	// skipSampleRate), in a table of 1 << skipTableBits entries (2048
	// sampled positions per window in 4096 entries); 3-byte repeats count
	// up to skipLen3MaxDist back (libdeflate's greedy parsers take length 3
	// matches up to 4096 back).
	skipSampleBits  = 4
	skipSampleVal   = 3
	skipSampleRate  = 1 << skipSampleBits
	skipTableBits   = 12
	skipLen3MaxDist = 4096
	skipHashMul     = 0x9E3779B1
	// The table of exactRepeats, which holds every position.
	skipFullBits = 15
	// scan works on skipChunk positions at a time.
	skipChunk = 256

	// The short-period check of stage 2: every skipPeriodStride-th position
	// is compared with the 1..skipMaxPeriod positions before it. And every
	// skipPosStride-th position is also run through the content table
	// (looked up, then inserted), which finds long periodic runs of any
	// period.
	skipPeriodStride = 512
	skipMaxPeriod    = 64
	skipPosStride    = 128

	// After stage 2 failed on strong repeats, no probe runs for
	// skipBackoff bytes, doubled after each consecutive such failure up to
	// skipMaxBackoff; after it failed otherwise, for skipEntropyBackoff
	// bytes.
	skipBackoff        = 1 << 20
	skipMaxBackoff     = 16 << 20
	skipEntropyBackoff = 64 << 10
	// Repeats estimated to save this fraction of a segment are strong.
	skipStrongRepeats = 0.05

	// The longest run one incompressibleEnd call reports (the table holds
	// int32 positions); a longer one continues at the next block start.
	skipMaxRun = 1 << 30
)

// skipMinRatio is the threshold of stage 2: a segment is skipped when its
// estimated coded size is at least this fraction of its size. The entropy
// is estimated with the Miller-Madow correction ((K-1)/(2 ln 2) bits for K
// byte values used), so that samples of different sizes compare alike:
// random bytes give 1.0000 (+- 0.0001), already-compressed data 0.991
// (JPEG) to 0.9999 (xz, zstd). 0.9914 is the 0.99 of the first version on
// the uncorrected entropy of a 16 KiB segment of all 256 byte values (whose
// correction is 0.0014). See TestSkipIncompressibleThreshold and
// TestSkipIncompressibleFiresOnlyOnIncompressible for the measurements
// behind it.
const skipMinRatio = 0.9914

// skipState is the working memory of the estimate (about 34 KiB, plus the
// 128 KiB table of exactRepeats for SkipSafe and the 16 KiB table of the
// sparse search for SkipFast), allocated when the shortcut (the mode) is
// first turned on, kept when it is turned off and reused when it is turned
// on again.
type skipState struct {
	count [256]uint32
	// The repeat table: per entry, the sampled position - origin + 1 (0:
	// empty) in the high 32 bits and its 4 bytes in the low 32 bits.
	tab  [1 << skipTableBits]uint64
	full *[1 << skipFullBits]int32 // piecesPass's table (SkipSafe only)
	// SkipFast: the mode is on, and its table (incompressible_fast.go).
	// fastOrigin is the position of the table's entry 1 and fastOrd the
	// table's order, for the current run (fastPrime).
	fast        bool
	fastMaxStep int
	fastOrd     uint8
	fastOrigin  int
	fastTab     *[1 << skipFastOrder]uint32
	// Whether the last sample's 4 bytes all equal the entry's, and the
	// number of content samples since repeatsFit last reset it.
	lastExact bool
	sampled   int

	// Per Compress / CompressChunk call (reset by resetSkip): no probe
	// before retry, the next backoff, [runStart, runEnd) the last run found
	// and fail the segment that ended it by failing (-1 if none), so that
	// the block starts there do not repeat the work; grid is the last
	// look-ahead position probed.
	retry, backoff, runStart, runEnd, fail, grid int

	// Counters for the tests and the measurements (never read by the
	// compressor): stage 1 probes, stage 2 evaluations, failed ones, runs
	// found, and input bytes output as stored blocks.
	stats skipStats
}

// skipStats counts the estimate's work (see skipState.stats).
type skipStats struct {
	probes, stage2, fails, runs, skipped int
}

// SkipMode selects the incompressible-data shortcut
// (SetSkipIncompressibleMode).
type SkipMode uint8

const (
	// SkipOff: no shortcut, libdeflate's output.
	SkipOff SkipMode = iota
	// SkipSafe: the estimate above, which reads every byte so that data
	// LZ77 compresses is never stored.
	SkipSafe
	// SkipFast: the estimate of incompressible_fast.go, which samples the
	// data and can store random-looking data that has repeats.
	SkipFast
)

// SetSkipIncompressible turns the incompressible-data shortcut on
// (SkipSafe) or off (SkipOff); see SetSkipIncompressibleMode.
func (c *Compressor) SetSkipIncompressible(on bool) {
	if on {
		c.SetSkipIncompressibleMode(SkipSafe)
	} else {
		c.SetSkipIncompressibleMode(SkipOff)
	}
}

// SetSkipIncompressibleMode selects the incompressible-data shortcut (it
// is off in a new Compressor). With it on, data that the mode's estimate
// deems incompressible is output as stored blocks without a match search,
// so the output can differ from libdeflate's in and around such ranges;
// with it off the output is libdeflate's. Levels 0 and HuffmanOnly do no
// match search, so it changes nothing there. A mode out of range is
// SkipOff.
func (c *Compressor) SetSkipIncompressibleMode(m SkipMode) {
	if m > SkipFast {
		m = SkipOff
	}
	c.skipIncompressible = m != SkipOff
	if m == SkipOff {
		if c.skip != nil {
			c.skip.fast = false
		}
		return
	}
	if c.skip == nil {
		c.skip = &skipState{}
	}
	c.skip.fast = m == SkipFast
	switch {
	case c.compressionLevel <= 3:
		c.skip.fastMaxStep = 0 // no limit
	case c.compressionLevel <= 6:
		c.skip.fastMaxStep = skipFastMaxStep
	default:
		c.skip.fastMaxStep = skipFastMaxStep / 8
	}
	// The mode's table, allocated here so that compressing never
	// allocates, and kept.
	if m == SkipSafe && c.skip.full == nil {
		c.skip.full = new([1 << skipFullBits]int32)
	}
	if m == SkipFast && c.skip.fastTab == nil {
		c.skip.fastTab = new([1 << skipFastOrder]uint32)
	}
}

// SkipIncompressible reports whether the shortcut is on (in either mode).
func (c *Compressor) SkipIncompressible() bool { return c.skipIncompressible }

// SkipIncompressibleMode returns the shortcut's mode.
func (c *Compressor) SkipIncompressibleMode() SkipMode {
	switch {
	case !c.skipIncompressible:
		return SkipOff
	case c.skip.fast:
		return SkipFast
	}
	return SkipSafe
}

// resetSkip forgets the previous call's backoff, run and look-ahead
// (positions in another buffer), so that the output depends only on the
// call's input.
func (c *Compressor) resetSkip() {
	if s := c.skip; s != nil {
		s.retry, s.backoff, s.runStart, s.runEnd, s.fail, s.grid = 0, skipBackoff, -1, -1, -1, -1
	}
}

// incompressibleEnd returns the end of the run of incompressible segments
// that starts at in[start:], or start if there is none.
func (c *Compressor) incompressibleEnd(in []byte, start int) int {
	s := c.skip
	inEnd := len(in)
	if s.runStart <= start && start < s.runEnd {
		// SkipFast's runs can be as short as a piece (but at the end of
		// the input): one that a look-ahead ended the block before is
		// stored even if the block's last match reaches into it.
		rest := skipSegmentLen / 2
		if s.fast {
			rest = skipFastMin
		}
		if s.runEnd-start >= rest || s.runEnd == inEnd {
			return s.runEnd
		}
		return start // a short rest of a known run: not worth a block
	}
	if s.fast {
		return s.fastEnd(in, start)
	}
	if inEnd-start < skipSegmentLen || start < s.retry || start == s.fail {
		return start
	}

	// Stage 1: the sum of the squared byte counts, kept as the bytes are
	// counted; the first 256 bytes already reject most compressible data
	// (random bytes give a ratio of 2.0 +- 0.2 on them, the limit is 4).
	s.stats.probes++
	var cnt [256]uint16
	var sumSq uint64
	b := (*[skipProbeLen]byte)(in[start : start+skipProbeLen])
	for _, x := range b[:skipQuickLen] {
		sumSq += 2*uint64(cnt[x]) + 1
		cnt[x]++
	}
	if sumSq*256 > skipQuickLen*skipQuickLen*4 {
		return start
	}
	for _, x := range b[skipQuickLen:] {
		sumSq += 2*uint64(cnt[x]) + 1
		cnt[x]++
	}
	if sumSq*256*skipProbeMaxSqDiv > skipProbeLen*skipProbeLen*skipProbeMaxSq {
		return start
	}

	// Stage 2.
	s.stats.stage2++
	end, failed := s.run(in, start)
	if end == start {
		s.stats.fails++
		if failed {
			s.retry = start + s.backoff
			s.backoff = min(2*s.backoff, skipMaxBackoff)
		} else {
			s.retry = start + skipEntropyBackoff
		}
		return start
	}
	s.backoff = skipBackoff
	s.stats.runs++
	if failed {
		// Refine the end: the run grows by the 1 KiB pieces after it that
		// pass on their own (at most 15, so less than the failed segment),
		// keeping MIN_BLOCK_LENGTH bytes before the end of the input.
		n := min(skipSegmentLen/skipFineLen-1, (inEnd-minBlockLength-end)/skipFineLen)
		if n > 0 {
			end += bits.TrailingZeros32(^s.piecesPass(in, end, n)) * skipFineLen
		}
		s.fail = end
	}
	s.runStart, s.runEnd = start, end
	return end
}

// run returns the end of the run of segments from start that pass stage 2,
// and whether it ended at a failing segment (not at the end of the input
// or at skipMaxRun). If the first segment fails it returns start, and
// whether it failed on strong repeats (LZ77-compressible data, worth the
// long backoff) rather than on its entropy or marginal repeats.
func (s *skipState) run(in []byte, start int) (end int, failed bool) {
	inEnd := len(in)
	end = start
	segEnd := chooseMaxBlockEnd(end, inEnd, skipSegmentLen)
	bits := s.entropyBits(in[end:segEnd])
	if bits < skipMinRatio*8*float64(segEnd-end) {
		return start, false
	}
	origin := max(0, start-matchfinderWindowSize)
	s.prime(in, origin, start)
	for {
		if fits, strong := s.repeatsFit(in, origin, end, segEnd, bits); !fits {
			if end == start {
				return start, strong
			}
			return end, true
		}
		if end == start {
			// The first segment's repeats are also counted exactly: a run
			// starts only where a sample's luck cannot start it (inside a
			// run, whose data is known to be incompressible, the sample
			// suffices). The repeat table is not needed for it, so the
			// exact count, which uses its own, is made after the sample.
			var reps [32]int
			s.exactRepeats(in, start, (segEnd-start)/skipFineLen, &reps)
			sum := 0
			for _, r := range reps {
				sum += r
			}
			if bits-float64(8*sum) < skipMinRatio*8*float64(segEnd-start) {
				return start, float64(8*sum) >= skipStrongRepeats*8*float64(segEnd-start)
			}
		}
		end = segEnd
		if end == inEnd || end-origin >= skipMaxRun {
			return end, false
		}
		segEnd = chooseMaxBlockEnd(end, inEnd, skipSegmentLen)
		// Inside a run, the entropy of half the segment (its first and
		// third quarters) is enough to see compressible data longer than a
		// quarter; shorter compressible pieces have repeats, which the scan
		// counts over the whole segment.
		q := (segEnd - end) / 4
		// The sample's uncorrected entropy is too low by about (K-1)/(2 ln 2)
		// bits in total whatever its size, so the corrected (unbiased)
		// estimate of the half is doubled, correction included.
		plugin, corr := s.entropyParts(in[end:end+q], in[end+2*q:end+3*q])
		bits = 2 * (plugin + corr)
		if bits < skipMinRatio*8*float64(segEnd-end) {
			return end, true
		}
	}
}

// piecesPass reports which of the n (at most 31) 1 KiB pieces from in[a:]
// at an end of a run pass stage 2 on their own, with every position
// counted (bit i for piece i; exactRepeats): a piece's entropy, less 8
// bits per repeat, must stay at least skipMinRatio of its size. On a
// piece, a sample would miss repeats that save a few hundred bytes.
func (s *skipState) piecesPass(in []byte, a, n int) uint32 {
	var reps [32]int
	s.exactRepeats(in, a, n, &reps)
	var mask uint32
	for i := range n {
		p := a + i*skipFineLen
		if s.entropyBits(in[p:p+skipFineLen])-float64(8*reps[i]) >= skipMinRatio*8*skipFineLen {
			mask |= 1 << i
		}
	}
	return mask
}

// exactRepeats counts, for each of the n (at most 32) 1 KiB pieces from
// in[a:], the positions whose 3 bytes appear at most skipLen3MaxDist back
// or whose 4 bytes appear less than a window back, with every position
// looked up and inserted (a table of the last position per hash, over the
// window before the pieces and the pieces).
func (s *skipState) exactRepeats(in []byte, a, n int, reps *[32]int) {
	clear(s.full[:])
	origin := max(0, a-matchfinderWindowSize)
	for p := origin; p < min(a+n*skipFineLen, len(in)-3); p++ {
		v := binary.LittleEndian.Uint32(in[p:])
		i := (v << 8) * skipHashMul >> (32 - skipFullBits)
		if q := int(s.full[i]) - 1; p >= a && q >= 0 {
			x := binary.LittleEndian.Uint32(in[origin+q:]) ^ v
			if d := p - origin - q; x&0xFFFFFF == 0 && (d <= skipLen3MaxDist || (x == 0 && d < matchfinderWindowSize)) {
				reps[(p-a)/skipFineLen&31]++
			}
		}
		s.full[i] = int32(p - origin + 1)
	}
}

// prime empties the repeat table and runs in[origin:a] (the window before
// a run) through it.
func (s *skipState) prime(in []byte, origin, a int) {
	clear(s.tab[:])
	s.scan(in, origin, origin, a)
}

// repeatsFit runs the segment in[a:b], whose entropy is bits, through the
// repeat counters and reports whether its estimated coded size stays at
// least skipMinRatio of its size, and, if not, whether the repeats are
// strong (estimated to save skipStrongRepeats of it or more: LZ77
// compressible data, not a marginal case); it stops counting once they are.
func (s *skipState) repeatsFit(in []byte, origin, a, b int, bits float64) (fits, strong bool) {
	budget := bits - skipMinRatio*8*float64(b-a) // bits the repeats may save
	strongAt := skipStrongRepeats * 8 * float64(b-a)
	used := 0.0
	low := false
	for p := a; p < b; p += 4 << 10 {
		e := min(p+4<<10, b)
		s.sampled = 0
		hc, hp, hq := s.scan(in, origin, p, e)
		used += float64(8 * (hc*skipSampleRate + hp*skipPeriodStride + hq*skipPosStride))
		if used > budget && used >= strongAt {
			return false, true
		}
		// Uniform bytes give (e-p)/16 samples +- 6% on 4 KiB.
		low = low || s.sampled*skipSampleRate*4 < 3*(e-p)
	}
	if used > budget {
		return false, false
	}
	// The content sample counts only what it sees: data built to avoid
	// it (uniform bytes that rarely or never satisfy the sample's rule)
	// would pass with any repeats. When a 4 KiB piece of the segment had
	// fewer than 3/4 of the samples expected, the segment's repeats are
	// counted exactly.
	if low {
		var reps [32]int
		s.exactRepeats(in, a, (b-a)/skipFineLen, &reps)
		sum := 0
		for _, r := range reps {
			sum += r
		}
		return float64(8*sum) <= budget, float64(8*sum) >= strongAt
	}
	return true, false
}

// incompressibleStart returns the first grid position (a multiple of
// 32 KiB, or of skipFastPiece with SkipFast, at least MIN_BLOCK_LENGTH
// after from) before limit at which an
// incompressible run starts, or limit if there is none: the look-ahead that
// ends a block where such a run starts. Grid positions probed by an earlier
// look-ahead of the call are not probed again. The start found is refined
// as the end of a run is (moved back 4 KiB, then 1 KiB at a time while the
// segment starting there passes), keeping the block before it at least
// MIN_BLOCK_LENGTH long.
func (c *Compressor) incompressibleStart(in []byte, from, limit int) int {
	s := c.skip
	if s.runStart >= from+minBlockLength && s.runStart < limit {
		return s.runStart // found by an earlier look-ahead
	}
	grid, minLen := skipGridLen, skipSegmentLen
	if s.fast {
		grid, minLen = skipFastPiece, skipFastMin
	}
	g0 := (from + minBlockLength + grid - 1) / grid * grid
	for g := max(g0, s.grid+grid); g < limit && len(in)-g >= minLen; g += grid {
		s.grid = g
		if c.incompressibleEnd(in, g) == g {
			continue
		}
		// Refine the start: the run takes in the 1 KiB pieces before it
		// that pass on their own (less than a grid step of them), keeping
		// the block before it at least MIN_BLOCK_LENGTH long.
		p := g
		if n := min(skipGridLen/skipFineLen-1, (g-from-minBlockLength)/skipFineLen); n > 0 && !s.fast {
			mask := s.piecesPass(in, g-n*skipFineLen, n) << (32 - n)
			p -= bits.LeadingZeros32(^mask) * skipFineLen
		}
		s.runStart = p
		return p
	}
	return limit
}

// skipPrimeHook, when set (by tests only), is called by the near-optimal
// parser with the first position of a skipped run's last window it inserts
// into the binary trees, the parser's next position, the window base and
// the run's end.
var skipPrimeHook func(p, inNext, inCurBase, end int)

// skipLog2Tab[i] is log2(1 + i/256).
var skipLog2Tab = func() (t [257]float64) {
	for i := range t {
		t[i] = math.Log2(1 + float64(i)/256)
	}
	return t
}()

// fastLog2 returns log2(x) for x >= 1, to about 1e-5 (a table of the top 8
// mantissa bits, interpolated linearly).
func fastLog2(x uint32) float64 {
	e := bits.Len32(x) - 1
	m := x << (31 - e) // the leading one at bit 31
	i := (m >> 23) & 255
	f := float64(m&(1<<23-1)) * (1.0 / (1 << 23))
	return float64(e) + skipLog2Tab[i] + f*(skipLog2Tab[i+1]-skipLog2Tab[i])
}

// entropyBits returns entropyParts' entropy of b with its correction.
func (s *skipState) entropyBits(b []byte) float64 {
	plugin, corr := s.entropyParts(b, nil)
	return plugin + corr
}

// entropyParts returns the order-0 entropy of the bytes of b and b2 in
// bits (the sum over the byte values of -count * log2(count / n), n the
// number of bytes) and its Miller-Madow correction (K-1)/(2 ln 2) bits for
// the K byte values used.
func (s *skipState) entropyParts(b, b2 []byte) (plugin, corr float64) {
	maxSym := uint32(255)
	hist.CountFast(&s.count, &maxSym, b)
	n := len(b)
	if len(b2) > 0 {
		var c2 [256]uint32
		m2 := uint32(255)
		hist.CountFast(&c2, &m2, b2)
		for i := range s.count {
			s.count[i] += c2[i]
		}
		maxSym = 255
		n += len(b2)
	}
	sum := 0.0
	used := -1
	for _, k := range s.count[:maxSym+1] {
		if k != 0 {
			used++
			if k > 1 {
				sum += float64(k) * fastLog2(k)
			}
		}
	}
	return float64(n)*fastLog2(uint32(n)) - sum, float64(used) * (0.5 / math.Ln2)
}

// scan runs the positions from..to-1 through the repeat counters (with
// origin the start of the window before the run) and returns the content
// hits (each standing for skipSampleRate repeat positions), the period
// hits (each standing for skipPeriodStride) and the hits of the positions
// at skipPosStride (each standing for skipPosStride).
func (s *skipState) scan(in []byte, origin, from, to int) (hc, hp, hq int) {
	to = min(to, len(in)-3) // positions with 4 bytes
	p := from
	for ; to-p >= skipChunk; p += skipChunk {
		hc += s.scanChunk(in, origin, p)
	}
	for ; p < to; p++ {
		if (in[p]^in[p+1])&(skipSampleRate-1) == skipSampleVal {
			s.sampled++
			hc += s.sample(binary.LittleEndian.Uint32(in[p:]), p-origin)
		}
	}
	// The positions at a multiple of skipPosStride from origin.
	for q := origin + (from-origin+skipPosStride-1)/skipPosStride*skipPosStride; q < to; q += skipPosStride {
		// (Counted only for 4 equal bytes: a 3-byte coincidence, rare as
		// it is, would weigh skipPosStride positions.)
		if s.sample(binary.LittleEndian.Uint32(in[q:]), q-origin) != 0 && s.lastExact {
			hq++
		}
	}
	// The short-period check, on positions at a multiple of
	// skipPeriodStride from origin with 64 bytes before them and 8 at them.
	q := origin + (max(from, origin+skipMaxPeriod)-origin+skipPeriodStride-1)/skipPeriodStride*skipPeriodStride
	for ; q < to && q+8 <= len(in); q += skipPeriodStride {
		w := (*[skipMaxPeriod + 8]byte)(in[q-skipMaxPeriod : q+8])
		x := binary.LittleEndian.Uint64(w[skipMaxPeriod:])
		acc := uint64(0)
		for d := 1; d <= skipMaxPeriod; d++ {
			y := binary.LittleEndian.Uint64(w[skipMaxPeriod-d:]) ^ x
			acc |= (y - 1) &^ y
		}
		hp += int(acc >> 63)
	}
	return hc, hp, hq
}

// scanChunk is scan's content sample of the skipChunk positions from p,
// all of which have 4 bytes in in: the sampled positions are found eight
// at a time, then looked up and inserted.
func (s *skipState) scanChunk(in []byte, origin, p int) int {
	b := (*[skipChunk + 3]byte)(in[p : p+skipChunk+3])
	hits := 0
	for j := 0; j < skipChunk; j += 8 {
		// The positions k of the word with (b[k] ^ b[k+1]) & 15 == 3: t
		// has a zero byte exactly there, and z has bit 7 of exactly those
		// bytes set.
		t := (binary.LittleEndian.Uint64(b[j:])^binary.LittleEndian.Uint64(b[j+1:]))&
			(0x0101010101010101*(skipSampleRate-1)) ^ (0x0101010101010101 * skipSampleVal)
		z := ^((t&0x7F7F7F7F7F7F7F7F + 0x7F7F7F7F7F7F7F7F) | t | 0x7F7F7F7F7F7F7F7F)
		s.sampled += bits.OnesCount64(z)
		for z != 0 {
			k := j + bits.TrailingZeros64(z)>>3
			z &= z - 1
			// s.sample, written out (the call per sample costs more than
			// the sample).
			v := binary.LittleEndian.Uint32(b[k&(skipChunk-1):])
			i := (v << 8) * skipHashMul >> (32 - skipTableBits)
			e := s.tab[i]
			x := uint32(e) ^ v
			r := p + k - origin
			if q := int(e >> 32); q != 0 && x&0xFFFFFF == 0 {
				if d := r - (q - 1); d > 0 && (d <= skipLen3MaxDist || (x == 0 && d < matchfinderWindowSize)) {
					hits++
				}
			}
			s.tab[i] = uint64(r+1)<<32 | uint64(v)
		}
	}
	return hits
}

// sample looks the sampled position p (relative to the origin, with the 4
// bytes v) up in the repeat table and inserts it. It returns 1 if p repeats
// the table's entry (3 bytes at most skipLen3MaxDist back, or 4 bytes less
// than a window back), else 0.
func (s *skipState) sample(v uint32, p int) int {
	i := (v << 8) * skipHashMul >> (32 - skipTableBits)
	e := s.tab[i]
	x := uint32(e) ^ v
	hit := 0
	s.lastExact = x == 0
	if q := int(e >> 32); q != 0 && x&0xFFFFFF == 0 {
		// (d is 0 when a position at skipPosStride was also sampled by
		// content: no repeat.)
		if d := p - (q - 1); d > 0 && (d <= skipLen3MaxDist || (x == 0 && d < matchfinderWindowSize)) {
			hit = 1
		}
	}
	if int(e>>32)-1 < p { // (no newer position is overwritten)
		s.tab[i] = uint64(p+1)<<32 | uint64(v)
	}
	return hit
}

// skipBlockStart is the shortcut at a block start (inNext, the block's
// limit maxEnd): if in[inNext:] starts with an incompressible run, the run
// is output as stored blocks (the last one final if the run ends the input
// and the call is final) and its end returned, with maxEnd. Otherwise
// inNext is returned, with maxEnd lowered to where the look-ahead finds an
// incompressible run. The caller stops on os.overflow, and, when the run
// was stored, recomputes the block limit from the run's end.
func (c *Compressor) skipBlockStart(os *outputBitstream, in []byte, inNext, maxEnd int) (int, int) {
	end := c.incompressibleEnd(in, inNext)
	if end != inNext {
		c.writeStoredRange(os, in[inNext:end], end == len(in) && !c.nonFinal)
		return end, maxEnd
	}
	return inNext, c.incompressibleStart(in, inNext, maxEnd)
}

// writeStoredRange outputs block (not empty) as stored blocks, or sets
// os.overflow if they do not fit (the space flushBlock computes for its
// uncompressed choice) and os.out may not grow.
func (c *Compressor) writeStoredRange(os *outputBitstream, block []byte, isFinalBlock bool) {
	n := uint64(len(block))
	bitcount := uint64(os.bitcount)
	cost := 3 + (-(bitcount + 3) & 7) + 32 + 40*((n+math.MaxUint16-1)/math.MaxUint16-1) + 8*n
	if need := (bitcount + cost + 7) / 8; need > uint64(len(os.out)-os.next) {
		if os.growMax == 0 {
			os.overflow = true
			return
		}
		os.grow(int(need)) // (compress_append.go)
	}
	c.writeUncompressedBlocks(os, block, isFinalBlock)
	if c.skip != nil { // may be nil for compress_fastest_small.go
		c.skip.stats.skipped += len(block)
	}
}
