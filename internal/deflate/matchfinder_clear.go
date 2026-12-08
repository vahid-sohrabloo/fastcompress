// Not in libdeflate: a sparse reset of the matchfinder hash tables after a
// small input, so that the next compression can skip the full
// matchfinder_init (on inputs of a few KiB, filling the 128-384 KiB of
// hash tables costs as much as the compression itself).
//
// Why it is exact: a run of the compressor starts with the hash tables all
// MATCHFINDER_INITVAL (after init, or after a sparse clear). If the run's
// input in is shorter than MATCHFINDER_WINDOW_SIZE, the window never slides
// (no rebase and no skipTo past a window: every position is below the
// window size), so the only hash table entries the run writes are those of
// the buckets it inserts positions into, and every such bucket is indexed
// either by the lz_hash of the 3 or 4 bytes at an input position p with
// p + 4 <= len(in) (positions are inserted only when p + 5 <= len(in); the
// last p is a deliberate one-position superset, its hash being computed as
// a next hash), or by 0: as in C, the compressors start with next_hash(es) 0
// rather than the hashes of the first bytes, so the first position of a
// run without history is inserted into bucket 0 (the bucket shifts of the
// ht matchfinder and the 2-way hash3 buckets of the bt matchfinder stay
// inside the bucket). Resetting bucket 0 and the buckets of every such p
// (a superset of those written) to
// MATCHFINDER_INITVAL therefore leaves the hash tables exactly as init
// does. next_tab (hc) and child_tab (bt) are not touched by init either,
// so the whole matchfinder is then in the state init would give it, and
// the next run's output is unchanged.
//
// The reset reads the input again, so it relies on the input not changing
// during the call (Compress's dst must not overlap src). It runs at the end
// of the run (the input may change once Compress returns), and marks the state clean (mfClean); the impls skip init only
// when it is set and clear it on entry, so a run that panics, slid the
// window, or was too long to be worth a sparse reset leaves it unset and the
// next run does the full init.

package deflate

import "encoding/binary"

// The input sizes up to which the sparse reset is used. It costs about
// 1 ns per input byte (a hash and a random store per position), the full
// init a fill of the whole tables (on an AMD EPYC 9454P: ht 2.2 us, hc
// 3.4 us, bt 6.8 us, plus the cache lines it evicts); the limits are the
// measured break-even points of whole compressions (BenchmarkSparseClear
// and gzip's BenchmarkCorpusBuckets). Keeping them below
// MATCHFINDER_WINDOW_SIZE is a safety margin, not needed for exactness: a
// slide only rebases entries in buckets the reset covers anyway.
const (
	htSparseClearMax = 4 << 10
	hcSparseClearMax = 4 << 10
	btSparseClearMax = 8 << 10
)

const (
	_ = uint(matchfinderWindowSize - 1 - htSparseClearMax)
	_ = uint(matchfinderWindowSize - 1 - hcSparseClearMax)
	_ = uint(matchfinderWindowSize - 1 - btSparseClearMax)
)

// clearMatchfinder resets the hash tables of the level's matchfinder after
// a run of c.impl over in, when it is short enough; see above.
func (c *Compressor) clearMatchfinder(in []byte) {
	if c.keepMatchfinder {
		return
	}
	switch {
	case c.pf != nil:
		if len(in) <= htSparseClearMax {
			c.pf.htMf.clearBuckets(in)
			c.pf.mfClean = true
		}
	case c.pg != nil:
		if len(in) <= hcSparseClearMax {
			c.pg.hcMf.clearBuckets(in)
			c.pg.mfClean = true
		}
	case c.pnState != nil:
		if len(in) <= btSparseClearMax {
			c.pnState.btMf.clearBuckets(in)
			c.pnState.mfClean = true
		}
	}
}

// clearBuckets sets bucket 0 and the bucket of the 4 bytes at every
// position p of in (p + 4 <= len(in)) to MATCHFINDER_INITVAL. Four
// positions are hashed from each 8-byte load.
func (mf *htMatchfinder) clearBuckets(in []byte) {
	clr := func(seq uint32) {
		b := mf.bucket(lzHash(seq, htMatchfinderHashOrder))
		b[0], b[1] = matchfinderInitval, matchfinderInitval
	}
	mf.hashTab[0], mf.hashTab[1] = matchfinderInitval, matchfinderInitval
	for ; len(in) >= 8; in = in[4:] {
		w := binary.LittleEndian.Uint64(in)
		clr(uint32(w))
		clr(uint32(w >> 8))
		clr(uint32(w >> 16))
		clr(uint32(w >> 24))
	}
	for ; len(in) >= 4; in = in[1:] {
		clr(binary.LittleEndian.Uint32(in))
	}
}

// clearBuckets sets hash3 and hash4 bucket 0 and the hash3 and hash4
// buckets of the bytes at every position p of in (p + 4 <= len(in)) to
// MATCHFINDER_INITVAL.
func (mf *hcMatchfinder) clearBuckets(in []byte) {
	clr := func(seq uint32) {
		mf.hash3Tab[lzHash(seq&0xFFFFFF, hcMatchfinderHash3Order)&hcHash3Mask] = matchfinderInitval
		mf.hash4Tab[lzHash(seq, hcMatchfinderHash4Order)&hcHash4Mask] = matchfinderInitval
	}
	mf.hash3Tab[0], mf.hash4Tab[0] = matchfinderInitval, matchfinderInitval
	for ; len(in) >= 8; in = in[4:] {
		w := binary.LittleEndian.Uint64(in)
		clr(uint32(w))
		clr(uint32(w >> 8))
		clr(uint32(w >> 16))
		clr(uint32(w >> 24))
	}
	for ; len(in) >= 4; in = in[1:] {
		clr(binary.LittleEndian.Uint32(in))
	}
}

// clearBuckets sets (2-way) hash3 and hash4 bucket 0 and the hash3 and
// hash4 buckets of the bytes at every position p of in (p + 4 <= len(in))
// to MATCHFINDER_INITVAL.
func (mf *btMatchfinder) clearBuckets(in []byte) {
	clr := func(seq uint32) {
		h3 := lzHash(seq&0xFFFFFF, btMatchfinderHash3Order) & btHash3Mask
		b3 := (*[btMatchfinderHash3Ways]mfPos)(mf.hash3Tab[2*h3:])
		b3[0], b3[1] = matchfinderInitval, matchfinderInitval
		mf.hash4Tab[lzHash(seq, btMatchfinderHash4Order)&btHash4Mask] = matchfinderInitval
	}
	mf.hash3Tab[0], mf.hash3Tab[1], mf.hash4Tab[0] = matchfinderInitval, matchfinderInitval, matchfinderInitval
	for ; len(in) >= 8; in = in[4:] {
		w := binary.LittleEndian.Uint64(in)
		clr(uint32(w))
		clr(uint32(w >> 8))
		clr(uint32(w >> 16))
		clr(uint32(w >> 24))
	}
	for ; len(in) >= 4; in = in[1:] {
		clr(binary.LittleEndian.Uint32(in))
	}
}
