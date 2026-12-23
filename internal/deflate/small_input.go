// Not a port: the opt-in small-input tuning (SetSmallInputTuning), for
// workloads of many small payloads (a few KiB of JSON per call). With it on,
// levels 1..6 compress most inputs without history, and levels 1..4 inputs
// with history of at most smallInputMax (64 KiB) bytes, differently from
// libdeflate:
//
//   - Level 1, on an input compressed without history (Compress, or the
//     first CompressChunk of a stream without a dictionary) and without
//     SetSkipIncompressible, also above 64 KiB (up to fsMaxInput) unless
//     more chunks follow: a different, faster search
//     (compress_fastest_small.go), about 1.2-1.9x as fast as level 1
//     without the tuning on 1-64 KiB JSON for 2-5.5% more output. Its
//     table (64 KiB) is allocated when the tuning is first turned on.
//     Otherwise (with history or SetSkipIncompressible) level 1 uses
//     libdeflate's search with the smaller hash table below.
//   - Levels 2 and 3, on the same terms: searches of their own
//     (compress_fast2.go, compress_fast3.go), with a 256 KiB (level 2) or
//     512 KiB (level 3) table allocated when the tuning is first turned
//     on. With history (or SkipSafe) they use the greedy search tuned as
//     below.
//   - Level 4 likewise (compress_fast4.go, with the 512 KiB table of
//     level 3).
//   - Levels 5 and 6 likewise (compress_fast5.go, with a 256 KiB and a
//     512 KiB table). With history (or SkipSafe) they use libdeflate's lazy
//     search unchanged.
//   - Smaller hash tables. libdeflate sizes its matchfinder hash tables for
//     any input (level 1: 1 << 15 buckets, 128 KiB; levels 2..4: 1 << 15 +
//     1 << 16 heads, 192 KiB) and every call empties them all, which on a
//     few KiB costs as much as a large part of the search. Here the orders
//     scale with the input (htHashOrder, hcHashOrders; the level 1 order
//     is libdeflate's from 8 KiB on, the hash4 order of levels 2..4 at most
//     smallMaxHC4Order), so only the first
//     1 << order entries of each table are used and emptied. The tables
//     keep their size and layout: an entry past the used ones may hold
//     anything, as it is never read. The hash is the same lz_hash with
//     fewer bits (its top bits), so the assembly loops only need another
//     shift (the variants fastestLoopNAsm, greedyLoopNAsm).
//   - Levels 2..4: other search depths and nice lengths (smallGreedyParams;
//     on small JSON a longer nice length shrinks the output at no measurable
//     cost), no block splitting and no split statistics (an input this
//     short is split rarely if ever: no size change on the test corpus),
//     and, up to 2 KiB and from 4 KiB on, only the first smallInsertLimits
//     positions of a match are inserted into the hash chains (inserting
//     every position of the long matches of such data was most of the time
//     at 8-64 KiB).
//
// The output is valid DEFLATE like any other. At levels 2..4 with the
// greedy search tuned as above it is within a few tenths of a percent of
// libdeflate's size at the same level (smaller at level 3 on the JSON
// corpus of the benchmarks up to 16 KiB, the same at 16-64 KiB); for the
// searches of their own see their files, for level 1 above.
// Larger inputs with history at levels 2..4, inputs with history at levels
// 5 and 6, levels 0 and 7..12 and HuffmanOnly are unaffected. A larger input at level 1 takes the same search (with a hash
// of 6 bytes), with 9-14% more output on JSON than without the tuning; with history, with
// SetSkipIncompressible or as the first of several chunks it is compressed
// as without the tuning.
//
// Above 32 KiB (history included) the window slides during the run, as
// in libdeflate: the tables keep their size and layout, so a slide rebases
// them whole as usual (the entries past the used buckets too, which are
// never read). Positions of a match left out by the insert limit are not
// inserted, so the slide such a position would have done (at cur_pos
// MATCHFINDER_WINDOW_SIZE) is done after the match instead; nothing is
// written to the tables in between, so they end the same.
//
// With the sparse reset of matchfinder_clear.go: a run with the lower
// orders that finds the tables clean (mfClean) skips initOrder too, and its
// reset hashes with the orders it used (recorded in runOrd; runB3, runB4).
// A run that had to empty the tables itself empties only the buckets it
// uses (initOrder), so the rest may still hold an earlier larger run's
// entries; it is not followed by a reset and leaves the state not clean.

package deflate

import (
	"math"
	"math/bits"
)

const (
	// The largest input (CompressChunk: history included) that gets the
	// tuning (but for level 1's own search: fsMaxInput).
	smallInputMax = 64 << 10
	// The smallest order used (hash4; hash3 is one less).
	smallMinOrder = 11
	// The largest hash4 order of levels 2..4, also for 32-64 KiB (with
	// libdeflate's 16 they would run greedyLoopAsm, which inserts every
	// position and gathers the split statistics: on 32-64 KiB JSON 2.2x
	// slower than 15 with the insert limit, for 0.3-0.8% less output).
	smallMaxHC4Order = 15
)

// The order offsets, from the bit length of len(in)-1 (12 for 2049..4096
// bytes): the level 1 hash table, and the hash4 heads of levels 2..4 (the
// hash3 order is one less). Variables only for the measurements of the
// tests.
var (
	smallHTBias  = 1
	smallHC4Bias = 0
)

// SetSmallInputTuning turns the small-input tuning on or off (it is off in
// a new Compressor). With it on, levels 1 to 6 compress inputs faster, as
// described above; the output then differs from libdeflate's. Other inputs and levels
// are unaffected.
// At level 1 the first call with on allocates the 64 KiB table of the
// small-input search; it is kept when the tuning is turned off.
func (c *Compressor) SetSmallInputTuning(on bool) {
	c.smallInput = on
	// Level 1: the table of its small-input search (allocated once, kept
	// when the tuning is turned off).
	if on {
		c.allocFastestSmall()
		c.allocFast2()
	}
}

// allocFast2 allocates the table of compress_fast2.go at level 2, of
// compress_fast3.go and compress_fast4.go at levels 3 and 4, or the tables
// of compress_fast5.go at levels 5 and 6, once.
func (c *Compressor) allocFast2() {
	if c.compressionLevel == 2 && c.pg.f2Tab == nil {
		c.pg.f2Tab = new([1 << f2Order]uint32)
		c.pg.f2Base = fsBaseMin
	}
	if (c.compressionLevel == 3 || c.compressionLevel == 4) && c.pg.f3Tab == nil {
		c.pg.f3Tab = new([1 << f3Order][2]uint32)
		c.pg.f2Base = fsBaseMin
	}
	if (c.compressionLevel == 5 || c.compressionLevel == 6) && c.pg.f5Long == nil {
		c.pg.f5Short = new([1 << f5Order]uint32)
		c.pg.f5Long = new([1 << f5Order][2]uint32)
		c.pg.f2Base = fsBaseMin
	}
}

// allocFastestSmall allocates the table of compress_fastest_small.go at
// level 1, once.
func (c *Compressor) allocFastestSmall() {
	if c.pf != nil && c.pf.fsTab == nil {
		c.pf.fsTab = new([1 << fsOrder]uint32)
		c.pf.fsBase = fsBaseMin
	}
}

// SmallInputTuning reports whether the small-input tuning is on.
func (c *Compressor) SmallInputTuning() bool { return c.smallInput }

// smallOrder returns the order for an n-byte input, offset by bias and
// clamped to [smallMinOrder, full].
func smallOrder(n, bias int, full uint) uint {
	o := bits.Len(uint(n-1)) + bias
	return uint(min(max(o, smallMinOrder), int(full)))
}

// smallGreedyParams are the max_search_depth and nice_match_length of
// levels 2..4 (index level-2) for small inputs; libdeflate's are 6 / 10,
// 12 / 14 and 16 / 30. A variable only for the measurements of the tests.
var smallGreedyParams = [3][2]uint32{{6, 32}, {12, 64}, {24, 64}}

// greedyParams returns the search depth and nice match length of levels
// 2..4 for an input of n bytes.
func (c *Compressor) greedyParams(n int) (depth, nice uint32) {
	if !c.smallInput || n > smallInputMax {
		return c.maxSearchDepth, c.niceMatchLength
	}
	p := smallGreedyParams[c.compressionLevel-2]
	return p[0], p[1]
}

// smallInsertLimits are, by hash4 order, the number of positions of a
// match (after its first) inserted into the matchfinder for small inputs
// (0: all of them, as libdeflate). Long matches are common in such data
// and inserting every position they cover was most of the time of levels
// 2..4 on 8-64 KiB inputs. Up to 2 KiB (order 11) a limit of 32 was 2-3%
// faster at 0.1-0.3% more output on the JSON corpus; at 2-4 KiB any limit
// that helped cost too much size (64: +0.25%), and inserting the skipped
// positions into the hash4 chains only, or every second one, cost 0.5-1.4%.
// At 16-64 KiB (order 15) a limit of 32 was 1.25x faster than none at
// 0.3-0.6% more output (16: another 4% faster, +0.2%; 64: 5% slower than
// 32, -0.2%).
// A variable only for the measurements of the tests; the assembly variants
// have them written in (MAXINS).
var smallInsertLimits = [smallMaxHC4Order + 1]uint32{11: 32, 13: 64, 14: 32, 15: 32}

// smallMaxInsert returns how many positions of a match (after its first)
// are inserted into the matchfinder for an input of n bytes with the hash4
// order b4: all (MaxUint32) unless the small-input tuning limits it.
func (c *Compressor) smallMaxInsert(n int, b4 uint) uint32 {
	if !c.smallInput || n > smallInputMax || b4 >= uint(len(smallInsertLimits)) || smallInsertLimits[b4] == 0 {
		return math.MaxUint32
	}
	return smallInsertLimits[b4]
}

// smallNoSplit: no block splitting for small inputs (levels 2..4). A
// variable only for the measurements of the tests; the assembly variants
// assume it (NOBLOCKSPLIT).
var smallNoSplit = true

// htHashOrder returns the level 1 hash order for an input of n bytes.
func (c *Compressor) htHashOrder(n int) uint {
	if !c.smallInput || n > smallInputMax {
		return htMatchfinderHashOrder
	}
	return smallOrder(n, smallHTBias, htMatchfinderHashOrder)
}

// hcHashOrders returns the hash3 / hash4 orders of levels 2..4 for an input
// of n bytes.
func (c *Compressor) hcHashOrders(n int) (b3, b4 uint) {
	if !c.smallInput || n > smallInputMax {
		return hcMatchfinderHash3Order, hcMatchfinderHash4Order
	}
	b4 = smallOrder(n, smallHC4Bias, smallMaxHC4Order)
	return b4 - 1, b4
}
