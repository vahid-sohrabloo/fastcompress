// Not in libdeflate: biased runs of the hash chains matchfinders on small
// inputs, so that most of them need no matchfinder_init (on a 4 KiB input
// the fill of the hash tables is 10-14% of a level 2..9 compression).
//
// A biased run numbers its positions from a bias instead of 0: position p
// of the input is stored as bias + p, and its bytes are found through an
// input base lowered by the bias. Its cutoff is bias - 1 at every position,
// not cur_pos - MATCHFINDER_WINDOW_SIZE. The run is short enough to stay
// below MATCHFINDER_WINDOW_SIZE (bias + len(in) <= MATCHFINDER_WINDOW_SIZE),
// so the window never slides.
//
// Why it is exact: without a slide, every position a C run inserts is in
// range for the rest of the run (cur_pos - MATCHFINDER_WINDOW_SIZE is below
// 0), and every other hash table entry is MATCHFINDER_INITVAL, out of
// range. Here the entries of the run are bias + p >= bias, in range, and
// every other entry is below the bias, out of range: the tables start with
// all entries below the bias (after init, or after earlier biased runs that
// ended at or below it). next_tab (or the rows) is only read at positions
// found in range, which this run wrote, at an index (the stored position)
// no other position of the run has. So each search visits the nodes a C run
// visits, shifted by the bias, and returns the same length and offset.
//
// A run takes the bias where the last one ended; when the input no longer
// fits below MATCHFINDER_WINDOW_SIZE the tables are emptied (init) and the
// bias is 0 again. A run that is not biased leaves the tables with entries
// anywhere, so the next biased run does the init. A biased run is not
// followed by the sparse reset of matchfinder_clear.go, which it replaces
// where the biased loops exist.

package deflate

// hcBiasMax: inputs of at most this many bytes are run biased (three or
// more runs per init). It is the longest input that is always a single
// block (should_end_block needs MIN_BLOCK_LENGTH bytes on both sides; with
// the incompressible-data shortcut, a block and a stored rest), so the
// biased loops gather no block split statistics; and the lazy
// compressors recalculate the minimum match length, in Go, only after 10000
// bytes (a biased run must not leave the assembly loop: the Go searches have
// the cutoff of C). Above it the init is a few percent of a run at most.
const hcBiasMax = 2*minBlockLength - 1

const _ = uint(10000 - 1 - hcBiasMax)

// With the incompressible-data shortcut on, a biased run relies on a stored
// run reaching the end of so short an input (see hcBiased).
const (
	_ = uint(skipFastPiece + minBlockLength - 1 - hcBiasMax)
	_ = uint(skipSegmentLen - 1 - hcBiasMax)
)

// hcBiased reports whether a run over n bytes can be biased: only with the
// assembly loops that have the biased cutoff and without history
// (CompressChunk). The incompressible-data shortcut (incompressible.go)
// does not prevent it: in so short an input a run it stores reaches the end
// of the input (SkipSafe finds none in fewer than skipSegmentLen bytes; a
// rest of fewer than skipFastPiece + MIN_BLOCK_LENGTH bytes is one piece
// for SkipFast, stored whole or not at all), so it only ends the block
// before it early, and the matchfinder is not continued after it (skipRun,
// in Go; it would only insert positions, which needs no cutoff).
func (c *Compressor) hcBiased(n int) bool {
	return hcBiasAsm && n <= hcBiasMax && c.histLen == 0 && !c.keepMatchfinder
}

// hcBiasStart returns the bias of a run over n bytes (n <= hcBiasMax) on
// hash tables whose entries are all below MATCHFINDER_WINDOW_SIZE - *left,
// and whether the tables must be emptied first; *left is updated for the
// entries the run writes.
func hcBiasStart(left *int, n int) (bias int, init bool) {
	if n > *left {
		*left = matchfinderWindowSize
		init = true
	}
	bias = matchfinderWindowSize - *left
	*left -= n
	return bias, init
}
