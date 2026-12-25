// Port of libdeflate v1.26 lib/deflate_compress.c (Copyright 2016 Eric
// Biggers, MIT; see NOTICE): the near-optimal compressor of levels 10..12,
// deflate_compress_near_optimal, with its part of the compressor (the 'p.n'
// member of struct libdeflate_compressor, incl. the match cache and the
// optimum nodes), struct deflate_optimum_node, OPTIMUM_OFFSET_SHIFT,
// OPTIMUM_LEN_MASK, deflate_tally_item_list, deflate_choose_all_literals,
// deflate_find_min_cost_path, deflate_optimize_and_flush_block and
// deflate_near_optimal_{init,merge,save,clear_old}_stats. The cost model is
// in costs.go, the binary trees matchfinder in bt_matchfinder.go; the block
// output from the optimum nodes is part of flushBlock (flush_block.go).

package deflate

// The match/literal representation of deflateOptimumNode.item: the low
// bits are the length (1 for a literal, else the match length), the high
// bits the literal byte or the match offset. C: OPTIMUM_OFFSET_SHIFT,
// OPTIMUM_LEN_MASK
const (
	optimumOffsetShift = 9
	optimumLenMask     = (uint32(1) << optimumOffsetShift) - 1
)

// deflateOptimumNode is a byte position of the block and a node in the
// graph of possible match/literal choices: costToEnd is the minimum cost to
// reach the end of the block from this position, item the literal or match
// that starts that minimum-cost path. C: struct deflate_optimum_node
type deflateOptimumNode struct {
	costToEnd uint32 // C: cost_to_end
	item      uint32 // C: item
}

// nearOptimalState is the data for near-optimal parsing. C allocates it
// inside the compressor's parser union 'p'; the port allocates it only for
// levels 10..12 (it is about 9 MiB). The parameters max_optim_passes,
// min_improvement_to_continue, min_bits_to_use_nonfinal_path and
// max_len_to_optimize_static_block are compressorState.pn.
// C: struct libdeflate_compressor p.n
type nearOptimalState struct {
	// Binary tree matchfinder. C: bt_mf
	btMf btMatchfinder

	// Cached matches for the current block: for each position, the
	// matches found there (sorted by strictly increasing length), then a
	// header whose length is the number of those matches and whose offset
	// is the literal at the position. In rare cases the array would
	// overflow; the block is ended once MATCH_CACHE_LENGTH entries are
	// used, and the extra entries absorb the worst case (from entry
	// MATCH_CACHE_LENGTH - 1: MAX_MATCHES_PER_POS matches and a header,
	// then the headers of DEFLATE_MAX_MATCH_LEN - 1 skipped positions).
	// C: match_cache
	matchCache [matchCacheLength + maxMatchesPerPos + deflateMaxMatchLen - 1]lzMatch

	// One node per position for the minimum-cost path algorithm: the
	// worst case MAX_BLOCK_LENGTH plus the end-of-block node.
	// C: optimum_nodes
	optimumNodes [maxBlockLength + 1]deflateOptimumNode

	// The current cost model, and a saved one. C: costs, costs_saved
	costs      deflateCosts
	costsSaved deflateCosts

	// Offset => offset slot, the full map for offsets 1..32768
	// (Compressor.offsetSlotFull points here). C: offset_slot_full
	offsetSlotFull [deflateMaxMatchOffset + 1]uint8

	// Literal/match statistics saved from the previous block.
	// C: prev_observations, prev_num_observations
	prevObservations    [numObservationTypes]uint32
	prevNumObservations uint32

	// Approximate match length frequencies based on a greedy parse,
	// gathered during matchfinding, for setting the initial symbol costs.
	// C: new_match_len_freqs, match_len_freqs
	newMatchLenFreqs [deflateMaxMatchLen + 1]uint32
	matchLenFreqs    [deflateMaxMatchLen + 1]uint32

	// The one sequence of the "only literals" strategy's block (C: the
	// local seq_ of deflate_optimize_and_flush_block; kept here so that it
	// does not escape to the heap per block).
	onlyLitsSeq [1]deflateSequence

	// Not in C: whether every btMf.hash3Tab and btMf.hash4Tab entry is
	// MATCHFINDER_INITVAL (set by Compressor.clearMatchfinder), so that the
	// next run can skip bt_matchfinder_init.
	mfClean bool
}

// btMatchLoopState is the state btMatchLoopAsm reads and updates (the
// locals of deflateCompressNearOptimal's matchfinding loop; inNext,
// nextObservation, cachePtr and the next hashes are updated, the rest is
// read only).
type btMatchLoopState struct {
	inNext          int
	inCurBase       int
	limit           int // the assembly starts a position only at inNext < limit
	inBlockBegin    int
	inMaxBlockEnd   int
	nextObservation int
	cachePtr        int
	nextHash3       uint32
	nextHash4       uint32
	minLen          uint32
	niceLen         uint32
	maxSearchDepth  uint32
}

// btMatchLoopMaxBytes bounds the work of one btMatchLoopAsm call (it is not
// preemptible while it runs): st.limit is at most btMatchLoopMaxBytes input
// bytes past st.inNext, so a call advances in_next by at most
// btMatchLoopMaxBytes + DEFLATE_MAX_MATCH_LEN - 1 bytes (a position started
// just before limit skips up to 257 more), each walking at most
// max_search_depth tree nodes.
const btMatchLoopMaxBytes = 4096

// tallyItemList follows the minimum-cost path from optimum node 0 to the
// end of the block and counts the Huffman symbols it needs (and the
// end-of-block symbol) in c.freqs. port of deflate_tally_item_list
func (c *Compressor) tallyItemList(blockLength uint32) {
	ns := c.pnState
	nodes := &ns.optimumNodes
	slotFull := c.offsetSlotFull

	for cur := uint32(0); cur != blockLength; {
		item := nodes[cur].item
		length := item & optimumLenMask
		offset := item >> optimumOffsetShift

		if length == 1 {
			// Literal
			c.freqs.litlen[offset&0xFF]++
		} else {
			// Match
			c.freqs.litlen[deflateFirstLenSym+uint32(deflateLengthSlot[length])]++
			c.freqs.offset[slotFull[offset]&0x1F]++
		}
		cur += length
	}

	// Tally the end-of-block symbol.
	c.freqs.litlen[deflateEndOfBlock]++
}

// chooseAllLiterals sets c.freqs and c.codes for the block output as
// literals only. port of deflate_choose_all_literals
func (c *Compressor) chooseAllLiterals(block []byte) {
	c.resetSymbolFrequencies()
	for _, b := range block {
		c.freqs.litlen[b]++
	}
	c.freqs.litlen[deflateEndOfBlock]++

	deflateMakeHuffmanCodes(&c.freqs, &c.codes)
}

// findMinCostPath finds the minimum-cost path through the graph of
// possible match/literal choices of the block, from optimum node 0 to node
// blockLength, with the edge costs of c.pnState.costs; cacheEnd is the
// index of the match cache entry just after the block's last position. The
// path is walked backwards one node at a time; at each node the minimum
// cost to the end and the first literal or match of that path are saved.
// Then c.freqs and c.codes are set to match the path.
// port of deflate_find_min_cost_path
func (c *Compressor) findMinCostPath(blockLength uint32, cacheEnd int) {
	ns := c.pnState
	nodes := ns.optimumNodes[:]
	cache := ns.matchCache[:]
	slotFull := c.offsetSlotFull
	cur := int(blockLength)
	cp := cacheEnd

	nodes[cur].costToEnd = 0
	if useMinCostPathAsm && cur >= 1 && cur < len(nodes) && cp >= 0 && cp <= len(cache) {
		// The loop below in assembly, at most minCostPathMaxPositions
		// positions per call (the call is not preemptible); the AVX2
		// routine except within minCostPathAVX2Margin of the last node.
		for cur > 0 {
			stop := max(cur-minCostPathMaxPositions, 0)
			if c.minCostPathAVX2 && cur <= maxBlockLength-minCostPathAVX2Margin {
				cp = minCostPathAVX2(ns, slotFull, cur, cp, stop)
			} else {
				cp = minCostPathAsm(ns, slotFull, cur, cp, stop)
			}
			cur = stop
		}
	} else {
		c.findMinCostPathGo(cur, cp)
	}

	c.resetSymbolFrequencies()
	c.tallyItemList(blockLength)
	deflateMakeHuffmanCodes(&c.freqs, &c.codes)
}

// minCostPathMaxPositions bounds the work of one minCostPathAsm call (it is
// not preemptible): at most this many positions, each with at most
// MAX_MATCHES_PER_POS matches and DEFLATE_MAX_MATCH_LEN - 2 lengths. An
// estimate, measured once (T17.1): a call over 1024 positions of 256
// one-length matches each, the worst work per call, took 0.33 ms
// (minCostPathAVX2: 0.69 ms against 0.36 ms on an EPYC 9454P).
const minCostPathMaxPositions = 1024

// minCostPathAVX2Margin is how far below maxBlockLength cur must be for
// minCostPathAVX2: it loads the 8 nodes from a position's node plus a match
// length (at most cur - 1 + DEFLATE_MAX_MATCH_LEN + 7).
const minCostPathAVX2Margin = 264

// minCostPathSample is how many of the block's last positions
// minCostPathWantsAVX2 looks at.
const minCostPathSample = 128

// minCostPathWantsAVX2 reports whether minCostPathAVX2 should walk the block
// whose match cache ends at cacheEnd: it is the faster one unless the
// positions have few match lengths to consider (then minCostPathAsm's
// branches are cheap and well predicted, and it executes less; measured on
// Silesia x-ray). The estimate is the average over the block's last
// minCostPathSample positions: at least 2 lengths (the longest match's
// length - 2) per position that has matches. Not in C: it only selects
// between two routines with the same result.
func (c *Compressor) minCostPathWantsAVX2(blockLength uint32, cacheEnd int) bool {
	if !useMinCostPathAVX2 {
		return false
	}
	cache := c.pnState.matchCache[:]
	cp := cacheEnd
	positions, lengths := 0, 0
	for range min(int(blockLength), minCostPathSample) {
		cp--
		if n := int(cache[cp].length); n != 0 {
			positions++
			lengths += int(cache[cp-1].length) - (deflateMinMatchLen - 1)
			cp -= n
		}
	}
	return lengths >= 2*positions && positions != 0
}

// findMinCostPathGo is the backward pass of findMinCostPath from node cur
// (its costToEnd set) to node 0 with the match cache entries before cp: the
// Go reference of minCostPathAsm and its fallback. port of the loop of
// deflate_find_min_cost_path
func (c *Compressor) findMinCostPathGo(cur, cp int) {
	ns := c.pnState
	nodes := ns.optimumNodes[:]
	cache := ns.matchCache[:]
	costs := &ns.costs
	slotFull := c.offsetSlotFull
	for {
		cur--
		cp--

		numMatches := int(cache[cp].length)
		literal := uint32(cache[cp].offset)

		// It's always possible to choose a literal.
		bestCostToEnd := costs.literal[literal&0xFF] + nodes[cur+1].costToEnd
		item := (literal << optimumOffsetShift) | 1

		// Also consider matches if there are any.
		if numMatches != 0 {
			// Consider each length from the minimum
			// (DEFLATE_MIN_MATCH_LEN) to the length of the longest match
			// found at this position. For each length, consider only the
			// smallest offset for which that length is available (not
			// guaranteed to be optimal, as a larger offset can cost less
			// to code, but a very useful heuristic).
			// (C's cur_node + len is here[ln].)
			here := nodes[cur:]
			ln := uint32(deflateMinMatchLen)
			for m := cp - numMatches; m != cp; m++ {
				match := cache[m]
				offset := uint32(match.offset)
				offsetCost := costs.offsetSlot[slotFull[offset]&0x1F]
				matchLen := uint32(match.length)
				offsetItem := offset << optimumOffsetShift
				for {
					costToEnd := offsetCost + costs.length[ln] + here[ln].costToEnd
					if costToEnd < bestCostToEnd {
						bestCostToEnd = costToEnd
						item = offsetItem + ln // = ln | offsetItem (ln < 512)
					}
					ln++
					if ln > matchLen {
						break
					}
				}
			}
			cp -= numMatches
		}
		nodes[cur].costToEnd = bestCostToEnd
		nodes[cur].item = item
		if cur == 0 {
			break
		}
	}
}

// optimizeAndFlushBlock chooses the literals and matches of the block (the
// minimum-cost path through its graph of choices under a cost model) and
// outputs it. The true cost of each symbol is unknown until the Huffman
// codes are built, which depend on the chosen symbols, so several passes
// are made: the first with default costs (mixed with the previous block's
// costs when that seems appropriate), each later one with the costs of the
// previous pass's codes. Using only literals, and (for small blocks) the
// optimal path for the static codes, are considered as alternatives.
// cacheEnd is the match cache index just after the block's last position.
// It returns whether the only-literals strategy was used.
// port of deflate_optimize_and_flush_block
func (c *Compressor) optimizeAndFlushBlock(os *outputBitstream, block []byte, cacheEnd int,
	isFirstBlock, isFinalBlock bool) (usedOnlyLiterals bool) {
	ns := c.pnState
	blockLength := uint32(len(block))
	numPassesRemaining := c.pn.maxOptimPasses
	bestTrueCost := ^uint32(0)
	var trueCost uint32
	staticCost := ^uint32(0)
	var seq []deflateSequence
	c.minCostPathAVX2 = c.minCostPathWantsAVX2(blockLength, cacheEnd)

	// On some data, using only literals (no matches) ends up being better
	// than what the iterative optimization algorithm produces.
	c.chooseAllLiterals(block)
	onlyLitsCost := c.computeTrueCost()

	// Force the block to really end at the desired length, even if some
	// matches extend beyond it.
	for i := blockLength; i <= min(blockLength-1+deflateMaxMatchLen, uint32(len(ns.optimumNodes)-1)); i++ {
		ns.optimumNodes[i].costToEnd = 0x80000000
	}

	// Sometimes a static Huffman block ends up being cheapest, particularly
	// if the block is small. So, if the block is sufficiently small, find
	// the optimal static block solution and remember its cost.
	if blockLength <= c.pn.maxLenToOptimizeStaticBlock {
		// Save the costs temporarily.
		ns.costsSaved = ns.costs

		c.setCostsFromCodes(&c.staticCodes.lens)
		c.findMinCostPath(blockLength, cacheEnd)
		staticCost = ns.optimumNodes[0].costToEnd / bitCost
		staticCost += 7 // for the end-of-block symbol

		// Restore the costs.
		ns.costs = ns.costsSaved
	}

	// Initialize the costs with default costs.
	c.setInitialCosts(block, isFirstBlock)

	for {
		// Find the minimum-cost path for this pass; this also sets
		// c.freqs and c.codes to match the path.
		c.findMinCostPath(blockLength, cacheEnd)

		// Compute the exact cost of the block if the path were used (it
		// uses the actual Huffman codes, not the cost model).
		trueCost = c.computeTrueCost()

		// If the cost didn't improve much from the previous pass, then
		// doing more passes probably won't be helpful, so stop early.
		if trueCost+c.pn.minImprovementToContinue > bestTrueCost {
			break
		}

		bestTrueCost = trueCost

		// Save the cost model that gave bestTrueCost.
		ns.costsSaved = ns.costs

		// Update the cost model from the Huffman codes.
		c.setCostsFromCodes(&c.codes.lens)

		numPassesRemaining--
		if numPassesRemaining == 0 {
			break
		}
	}

	if min(onlyLitsCost, staticCost) < bestTrueCost {
		if onlyLitsCost < staticCost {
			// Using only literals ended up being best!
			c.chooseAllLiterals(block)
			c.setCostsFromCodes(&c.codes.lens)
			ns.onlyLitsSeq[0].litrunlenAndLength = blockLength
			seq = ns.onlyLitsSeq[:]
			usedOnlyLiterals = true
		} else {
			// Static block ended up being best!
			c.setCostsFromCodes(&c.staticCodes.lens)
			c.findMinCostPath(blockLength, cacheEnd)
		}
	} else if trueCost >= bestTrueCost+c.pn.minBitsToUseNonfinalPath {
		// The best solution was actually from a non-final optimization
		// pass, so recover and use the min-cost path from that pass.
		ns.costs = ns.costsSaved
		c.findMinCostPath(blockLength, cacheEnd)
		c.setCostsFromCodes(&c.codes.lens)
	}
	c.flushBlock(os, block, seq, isFinalBlock)
	return usedOnlyLiterals
}

// nearOptimalInitStats starts a block's statistics from scratch.
// port of deflate_near_optimal_init_stats
func (c *Compressor) nearOptimalInitStats() {
	c.splitStats.init()
	clear(c.pnState.newMatchLenFreqs[:])
	clear(c.pnState.matchLenFreqs[:])
}

// nearOptimalMergeStats merges the new observations and match length
// frequencies into the block's. port of deflate_near_optimal_merge_stats
func (c *Compressor) nearOptimalMergeStats() {
	ns := c.pnState
	c.splitStats.mergeNewObservations()
	for i := range ns.matchLenFreqs {
		ns.matchLenFreqs[i] += ns.newMatchLenFreqs[i]
		ns.newMatchLenFreqs[i] = 0
	}
}

// nearOptimalSaveStats saves the literal/match statistics of the block
// just flushed, so that adjustCosts can decide how much the next block
// differs from it. port of deflate_near_optimal_save_stats
func (c *Compressor) nearOptimalSaveStats() {
	ns := c.pnState
	ns.prevObservations = c.splitStats.observations
	ns.prevNumObservations = c.splitStats.numObservations
}

// nearOptimalClearOldStats clears the statistics of the block just
// flushed, leaving those of the beginning of the next block (the new
// observations and match length frequencies).
// port of deflate_near_optimal_clear_old_stats
func (c *Compressor) nearOptimalClearOldStats() {
	c.splitStats.observations = [numObservationTypes]uint32{}
	c.splitStats.numObservations = 0
	clear(c.pnState.matchLenFreqs[:])
}

// deflateCompressNearOptimal is the "near-optimal" DEFLATE compressor of
// levels 10..12. It caches the matches the binary trees matchfinder finds
// at (almost) every position of a block, then computes the block's
// representation as a minimum-cost path over the graph of match/literal
// choices with an iteratively refined cost model (optimizeAndFlushBlock).
// The result is not guaranteed optimal (block boundaries are chosen
// heuristically, not all matches are considered, and symbol costs are only
// known once the symbols are chosen). in is not empty.
// port of deflate_compress_near_optimal
func deflateCompressNearOptimal(c *Compressor, in []byte, os *outputBitstream) {
	ns := c.pnState
	inNext := 0
	inBlockBegin := inNext
	inEnd := len(in)
	inCurBase := inNext
	inNextSlide := inNext + min(inEnd-inNext, matchfinderWindowSize)
	maxLen := uint32(deflateMaxMatchLen)
	niceLen := min(c.niceMatchLength, maxLen)
	maxSearchDepth := c.maxSearchDepth
	cache := ns.matchCache[:]
	cachePtr := 0
	var nextHashes [2]uint32
	prevBlockUsedOnlyLiterals := false
	mf := &ns.btMf
	stats := &c.splitStats

	if !ns.mfClean { // not in C: clean means the tables are as init leaves them
		mf.init()
	}
	ns.mfClean = false
	// deviation from C: CompressChunk's history in[:c.histLen] is run
	// through the matchfinder (not output), so matches may reach into it.
	// The window is slid from position 0 as if C had parsed the history.
	if c.histLen > 0 {
		seq := loadLE32(in, 0)
		nextHashes[0] = lzHash(seq&0xFFFFFF, btMatchfinderHash3Order)
		nextHashes[1] = lzHash(seq, btMatchfinderHash4Order)
		for p := 0; p < c.histLen; p++ {
			maxLen, niceLen = adjustMaxAndNiceLen(maxLen, niceLen, inEnd-p)
			if maxLen >= btMatchfinderRequiredNbytes {
				mf.skipByte(in, inCurBase, p-inCurBase, niceLen, maxSearchDepth, &nextHashes)
			}
		}
		inNext = c.histLen
		inBlockBegin = inNext
	}
	c.nearOptimalInitStats()
	// C: in_block_begin == in (the first block's costs are computed from
	// scratch). deviation from C: a flag, as a range skipped below (the
	// first one or not) leaves no costs to start the next block from.
	firstBlock := true

	for {
		// Starting a new DEFLATE block
		inMaxBlockEnd := chooseMaxBlockEnd(inBlockBegin, inEnd, softMaxBlockLength)
		// deviation from C (SetSkipIncompressible, incompressible.go): an
		// incompressible run at the block start is output as stored blocks
		// without a search (only its last window is run through the
		// matchfinder, as the bytes of a long match are); one further on
		// ends the block where it starts. When the block split heuristic
		// rewound to here, the matches and statistics already gathered past
		// the block start are dropped (the run must cover them).
		if c.skipIncompressible {
			end := c.incompressibleEnd(in, inBlockBegin)
			if end != inBlockBegin && end >= inNext {
				c.writeStoredRange(os, in[inBlockBegin:end], end == inEnd && !c.nonFinal)
				if end == inEnd || os.overflow {
					break
				}
				// The positions before the run's last window are never
				// inserted: slide as C would have at in_next_slide (in_cur_base
				// moves by whole windows from there), once for one window,
				// by emptying the hash tables for more (as skipTo).
				// (Not before inNext: after a block split rewind, the
				// positions up to it are in the trees already.)
				p := max(inBlockBegin, inNext, end-matchfinderWindowSize)
				if p >= inNextSlide {
					k := (p - inNextSlide) / matchfinderWindowSize
					if k == 0 {
						mf.slideWindow()
					} else {
						mf.init()
					}
					inCurBase = inNextSlide + k*matchfinderWindowSize
					inNextSlide = inCurBase + min(inEnd-inCurBase, matchfinderWindowSize)
				}
				if skipPrimeHook != nil {
					skipPrimeHook(p, inNext, inCurBase, end)
				}
				seq := loadLE32(in, p)
				nextHashes[0] = lzHash(seq&0xFFFFFF, btMatchfinderHash3Order)
				nextHashes[1] = lzHash(seq, btMatchfinderHash4Order)
				// The last window, as the bytes of a long match.
				for ; p < end; p++ {
					if p == inNextSlide {
						mf.slideWindow()
						inCurBase = p
						inNextSlide = p + min(inEnd-p, matchfinderWindowSize)
					}
					mf.skipByte(in, inCurBase, p-inCurBase, niceLen, maxSearchDepth, &nextHashes)
				}
				inNext, inBlockBegin, cachePtr = end, end, 0
				c.nearOptimalInitStats()
				// C's blocks of such data would most likely leave statistics
				// so different from the next block's that its costs start
				// from the defaults (deflate_adjust_costs).
				firstBlock = true
				continue
			}
			if end == inBlockBegin {
				inMaxBlockEnd = c.incompressibleStart(in, inBlockBegin, inMaxBlockEnd)
			}
		}
		prevEndBlockCheck := -1 // C: NULL
		changeDetected := false
		nextObservation := inNext
		var minLen uint32

		// Use the minimum match length heuristic to improve the
		// literal/match statistics gathered during matchfinding (the
		// near-optimal parse itself does not respect min_len). If only
		// literals were best for the previous block, the heuristic is
		// probably still not aggressive enough: gather literal stats only.
		if prevBlockUsedOnlyLiterals {
			minLen = deflateMaxMatchLen + 1
		} else {
			minLen = calculateMinMatchLen(in[inBlockBegin:inMaxBlockEnd], maxSearchDepth)
		}

		// Find matches until we decide to end the block: (1) maximum block
		// length reached, (2) the match cache may overflow, (3) the block
		// split heuristic says to split now.
		for {
			// The positions of the block below in assembly while no window
			// slide and no max_len / nice_len change can happen within the
			// position and its skipped bytes (at most DEFLATE_MAX_MATCH_LEN -
			// 1 of them): in_next+257 < in_next_slide and in_end -
			// (in_next+257) >= DEFLATE_MAX_MATCH_LEN (and nice_len >= 3, which
			// every near-optimal level has). It returns after the first
			// position at which the block may end, or at limit, and the checks
			// below continue from there.
			if limit := min(inEnd-2*deflateMaxMatchLen+2, inNextSlide-deflateMaxMatchLen+1); useBtMatchLoopAsm &&
				inNext < limit && niceLen >= deflateMinMatchLen {
				st := btMatchLoopState{inNext: inNext, inCurBase: inCurBase,
					limit: min(limit, inNext+btMatchLoopMaxBytes), inBlockBegin: inBlockBegin,
					inMaxBlockEnd: inMaxBlockEnd, nextObservation: nextObservation, cachePtr: cachePtr,
					nextHash3: nextHashes[0], nextHash4: nextHashes[1], minLen: minLen, niceLen: niceLen,
					maxSearchDepth: maxSearchDepth}
				btMatchLoopAsm(ns, stats, in, &st)
				inNext, nextObservation, cachePtr = st.inNext, st.nextObservation, st.cachePtr
				nextHashes = [2]uint32{st.nextHash3, st.nextHash4}
			} else {
				remaining := inEnd - inNext

				// Slide the window forward if needed.
				if inNext == inNextSlide {
					mf.slideWindow()
					inCurBase = inNext
					inNextSlide = inNext + min(remaining, matchfinderWindowSize)
				}

				// Find matches with the current position using the binary tree
				// matchfinder and save them in the match cache.
				matches := cachePtr
				bestLen := uint32(0)
				maxLen, niceLen = adjustMaxAndNiceLen(maxLen, niceLen, remaining)
				if maxLen >= btMatchfinderRequiredNbytes {
					cachePtr += mf.getMatches(in, inCurBase, inNext-inCurBase, maxLen, niceLen, maxSearchDepth,
						&nextHashes, (*[maxMatchesPerPos]lzMatch)(cache[cachePtr:]))
					if cachePtr > matches {
						bestLen = uint32(cache[cachePtr-1].length)
					}
				}
				if inNext >= nextObservation {
					if bestLen >= minLen {
						stats.observeMatch(bestLen)
						nextObservation = inNext + int(bestLen)
						ns.newMatchLenFreqs[bestLen]++
					} else {
						stats.observeLiteral(in[inNext])
						nextObservation = inNext + 1
					}
				}

				cache[cachePtr] = lzMatch{uint16(cachePtr - matches), uint16(in[inNext])}
				inNext++
				cachePtr++

				// If there was a very long match found, don't cache any matches
				// for the bytes covered by that match. This avoids degenerate
				// behavior when compressing highly redundant data, where the
				// number of matches can be very large (it doesn't hurt the
				// ratio much: such data must be highly compressible anyway).
				if bestLen >= deflateMinMatchLen && bestLen >= niceLen {
					bestLen--
					for {
						remaining = inEnd - inNext
						if inNext == inNextSlide {
							mf.slideWindow()
							inCurBase = inNext
							inNextSlide = inNext + min(remaining, matchfinderWindowSize)
						}
						maxLen, niceLen = adjustMaxAndNiceLen(maxLen, niceLen, remaining)
						if maxLen >= btMatchfinderRequiredNbytes {
							mf.skipByte(in, inCurBase, inNext-inCurBase, niceLen, maxSearchDepth, &nextHashes)
						}
						cache[cachePtr] = lzMatch{0, uint16(in[inNext])}
						inNext++
						cachePtr++
						bestLen--
						if bestLen == 0 {
							break
						}
					}
				}
			}
			// Maximum block length or end of input reached?
			if inNext >= inMaxBlockEnd {
				break
			}
			// Match cache overflowed?
			if cachePtr >= matchCacheLength {
				break
			}
			// Not ready to try to end the block (again)?
			if !stats.readyToCheckBlock(inBlockBegin, inNext, inEnd) {
				continue
			}
			// Check if it would be worthwhile to end the block.
			if stats.doEndBlockCheck(uint32(inNext - inBlockBegin)) {
				changeDetected = true
				break
			}
			// Ending the block doesn't seem worthwhile here.
			c.nearOptimalMergeStats()
			prevEndBlockCheck = inNext
		}

		// All the matches for this block have been cached. Now choose the
		// precise end of the block and the sequence of items to output to
		// represent it, then flush the block.
		if changeDetected && prevEndBlockCheck >= 0 {
			// The block is being ended because a recent chunk of data
			// differs from the rest of the block. Rather than include the
			// differing chunk (as the greedy and lazy compressors do),
			// rewind to just before it and output a block that only goes
			// up to there; the next block starts with the work already done
			// on it (matches found, stats gathered).
			origCachePtr := cachePtr
			inBlockEnd := prevEndBlockCheck
			numBytesToRewind := inNext - inBlockEnd

			// Rewind the match cache.
			for {
				cachePtr--
				cachePtr -= int(cache[cachePtr].length)
				numBytesToRewind--
				if numBytesToRewind == 0 {
					break
				}
			}
			cacheLenRewound := origCachePtr - cachePtr

			// deviation from C: a chunk's first block is a first block
			// (costs are not carried over from an earlier call).
			prevBlockUsedOnlyLiterals = c.optimizeAndFlushBlock(os, in[inBlockBegin:inBlockEnd], cachePtr,
				firstBlock, false)
			firstBlock = false
			copy(cache, cache[cachePtr:origCachePtr])
			cachePtr = cacheLenRewound
			c.nearOptimalSaveStats()
			// Clear the stats for the just-flushed block, leaving just the
			// stats for the beginning of the next block.
			c.nearOptimalClearOldStats()
			inBlockBegin = inBlockEnd
		} else {
			// The block is being ended for a reason other than a differing
			// data chunk being detected: end it at the current position.
			c.nearOptimalMergeStats()
			// deviation from C: a chunk's first block is a first block
			// (costs are not carried over from an earlier call), and a
			// CompressChunk with final == false ends no block as final
			// (its last block may then be shorter than MIN_BLOCK_LENGTH).
			prevBlockUsedOnlyLiterals = c.optimizeAndFlushBlock(os, in[inBlockBegin:inNext], cachePtr,
				firstBlock, inNext == inEnd && !c.nonFinal)
			firstBlock = false
			cachePtr = 0
			c.nearOptimalSaveStats()
			c.nearOptimalInitStats()
			inBlockBegin = inNext
		}
		if inNext == inEnd || os.overflow {
			break
		}
	}
}
