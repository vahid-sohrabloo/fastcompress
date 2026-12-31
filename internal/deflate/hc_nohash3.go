// Not in libdeflate: the greedy compressor without hash3 in the blocks
// whose minimum match length is 4 or more (text-like data: fewer than 80
// different literals), with the assembly loops that have such a variant.
//
// Why it is exact: with min_len >= 4 a search starts with best_len =
// min_len - 1 >= 3, so hc_matchfinder_longest_match never looks for a
// length 3 match; it reads the hash3 bucket only to stop early when its
// node is out of range. That node is the latest position with the same
// hash3, so no position in range then starts with the same 3 bytes, and the
// walk of the hash4 chain that the early stop saves finds no match either
// (every candidate is compared in its first 4 bytes): the search returns
// the same length (best_len, no match) without it. So in such a block
// hash3_tab changes nothing, and the loop neither reads nor writes it (nor
// computes its hashes).
//
// One position is not under its own hash3: position 0, which C inserts at
// hash 0 in both tables (next_hashes starts as {0, 0}). The bucket of its
// real hash3 can then be out of range while position 0 has the same 3
// bytes; the hash4 chain of a search reaches position 0 only from bucket 0,
// and it matches there in 4 bytes only if its own hash4 is 0. An input
// whose first 4 bytes have hash4 0 therefore keeps hash3 (hcNoH3).
//
// A later block with min_len 3 needs hash3_tab as C has it. Before its
// first search the positions passed without hash3 are inserted
// (hcMatchfinder.rebuildHash3), in order, position 0 at hash 0 as in C,
// those of the last MATCHFINDER_WINDOW_SIZE bytes: a bucket then holds the latest of them with
// its hash, as in C, or, if none has it, what it held before (rebased by the
// window slides like every entry) - in C the latest position with that hash,
// which is the same position unless one of the passed positions before the
// last MATCHFINDER_WINDOW_SIZE bytes has the hash; both are then out of
// range for good. So every later search sees a node in range exactly when C
// does, and then the same one. (hash3_tab itself can differ from C's in the
// out-of-range entries; the tests that compare the tables with libdeflate's
// run with keepMatchfinder, which keeps hash3.)
//
// With the incompressible-data shortcut (incompressible.go) the same holds.
// Of a stored run only the last MATCHFINDER_WINDOW_SIZE positions are ever
// inserted (skipRun, into hash3_tab too, each under its own hash), and the
// earlier ones are out of range for every later search, so a node of
// hash3_tab out of range still means that no position in range starts with
// the same 3 bytes. A rebuild inserts the last MATCHFINDER_WINDOW_SIZE
// positions before its end, all of which a run with hash3 has inserted
// (those of a stored run a second time, to the same effect).
//
// A chunk with history (CompressChunk) inserts every history position under
// its own hash, position 0 too, so the exception above does not arise. A
// stream that continues its tables (keep_tables.go) can go on without hash3
// from one chunk to the next: the position from which it was left out is
// kept with the tables. (A rebuild then starts at position 0 only if that
// is MATCHFINDER_WINDOW_SIZE bytes back, out of range for every search: the
// hash rebuildHash3 inserts it at does not matter.)
//
// A biased run (matchfinder_bias.go) has a single compressed block, so it
// never rebuilds; the entries it leaves in hash3_tab are older ones, below
// its bias.

package deflate

import "encoding/binary"

// hcNoH3 reports whether the greedy compressor may leave hash3 out of the
// blocks that do not need it: only with the assembly loops that have the
// variant, and not for an input without history in whose first 4 bytes hash4
// is 0 (see above).
func (c *Compressor) hcNoH3(in []byte) bool {
	return hcNoH3Asm && !c.keepMatchfinder &&
		(c.histLen > 0 || len(in) < 4 || lzHash(loadLE32(in, 0), hcMatchfinderHash4Order) != 0)
}

// rebuildHash3 inserts the positions from..end-1 of in (those of the last
// MATCHFINDER_WINDOW_SIZE bytes before end) into hash3_tab, as the searches
// and skips of a run with hash3 would have, and returns the hash3 of the
// bytes at end, the next search's (next: the value to return when fewer than
// 4 bytes are left there, where no search reads it). inBase is the input
// position of matchfinder position 0. Input position 0 is the start of the
// input, which C inserts at hash 0 (next_hashes starts as {0, 0}). Positions
// before the last MATCHFINDER_WINDOW_SIZE bytes are left out: they are out
// of range, and further back than mf_pos_t can hold. A position p is inserted by C only if
// p + 5 <= len(in); if one is not, fewer than 5 bytes are left at end and no
// later search reads the table.
func (mf *hcMatchfinder) rebuildHash3(in []byte, inBase, from, end int, next uint32) uint32 {
	from = max(from, end-matchfinderWindowSize)
	stop := min(end, len(in)-4)
	p := from
	if p == 0 && stop > 0 {
		mf.hash3Tab[0] = mfPos(-inBase)
		p = 1
	}
	for ; p+4 <= stop; p += 4 {
		w := binary.LittleEndian.Uint64(in[p:])
		pos := p - inBase
		mf.hash3Tab[lzHash(uint32(w)&0xFFFFFF, hcMatchfinderHash3Order)] = mfPos(pos)
		mf.hash3Tab[lzHash(uint32(w>>8)&0xFFFFFF, hcMatchfinderHash3Order)] = mfPos(pos + 1)
		mf.hash3Tab[lzHash(uint32(w>>16)&0xFFFFFF, hcMatchfinderHash3Order)] = mfPos(pos + 2)
		mf.hash3Tab[lzHash(uint32(w>>24)&0xFFFFFF, hcMatchfinderHash3Order)] = mfPos(pos + 3)
	}
	for ; p < stop; p++ {
		mf.hash3Tab[lzHash(loadLE32(in, p)&0xFFFFFF, hcMatchfinderHash3Order)] = mfPos(p - inBase)
	}
	if len(in)-end >= 4 {
		next = lzHash(loadLE32(in, end)&0xFFFFFF, hcMatchfinderHash3Order)
	}
	return next
}
