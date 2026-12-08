// Not a port: the opt-in small-input tuning (SetSmallInputTuning), for
// workloads of many small payloads (a few KiB of JSON per call). With it on,
// levels 1..4 compress an input of at most smallInputMax bytes differently
// from libdeflate:
//
//   - Smaller hash tables. libdeflate sizes its matchfinder hash tables for
//     any input (level 1: 1 << 15 buckets, 128 KiB; levels 2..4: 1 << 15 +
//     1 << 16 heads, 192 KiB) and every call empties them all, which on a
//     few KiB costs as much as a large part of the search. Here the orders
//     scale with the input (htHashOrder, hcHashOrders), so only the first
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
//     at 8-16 KiB).
//
// The output is valid DEFLATE like any other, within a few tenths of a
// percent of libdeflate's size at the same level (smaller at level 3 on the
// JSON corpus of the benchmarks). Larger inputs, levels 0 and 5..12 and
// HuffmanOnly are unaffected.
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
	// smaller orders.
	smallInputMax = 16 << 10
	// The smallest order used (hash4; hash3 is one less).
	smallMinOrder = 11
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
// a new Compressor). With it on, levels 1..4 compress inputs of at most
// 16 KiB (smallInputMax) faster, as described above; the output then
// differs from libdeflate's. Other levels and larger inputs are unaffected.
func (c *Compressor) SetSmallInputTuning(on bool) { c.smallInput = on }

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
// 2..4 on 8-16 KiB inputs. Up to 2 KiB (order 11) a limit of 32 was 2-3%
// faster at 0.1-0.3% more output on the JSON corpus; at 2-4 KiB any limit
// that helped cost too much size (64: +0.25%), and inserting the skipped
// positions into the hash4 chains only, or every second one, cost 0.5-1.4%.
// A variable only for the measurements of the tests; the assembly variants
// have them written in (MAXINS).
var smallInsertLimits = [15]uint32{11: 32, 13: 64, 14: 32}

// smallMaxInsert returns how many positions of a match (after its first)
// are inserted into the matchfinder for an input of n bytes with the hash4
// order b4: all (MaxUint32) unless the small-input tuning limits it. It is
// only limited for inputs shorter than a window, so no slide is ever
// skipped.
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
	b4 = smallOrder(n, smallHC4Bias, hcMatchfinderHash4Order)
	return b4 - 1, b4
}
