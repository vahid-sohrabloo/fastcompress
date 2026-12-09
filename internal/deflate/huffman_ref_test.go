// The Huffman code builder and dynamic header code of before the small-block
// speed-ups (huffman.go and flush_block.go as of the libdeflate port, C's
// algorithms written out step for step), kept as the reference that the
// faster versions are compared with (huffman_equiv_test.go).

package deflate

import "math"

func refSortSymbols(numSyms uint32, freqs []uint32, lens []uint8, symout []uint32) uint32 {
	// C: GET_NUM_COUNTERS(num_syms) == num_syms counters, memset to 0.
	var counters [deflateMaxNumSyms]uint32
	numCounters := numSyms

	// Not C's loops, the same result: C counts every symbol (the zero
	// frequencies into counters[0]) and then walks all of them again to
	// place the nonzero ones. Small blocks use few of the 288 litlen
	// symbols, and the increments of counters[0] form a store-to-load
	// chain while the placement branch mispredicts; so the used symbols
	// are first collected without branches (and the lengths of all
	// symbols cleared: genCodewords sets those of the used ones, as does
	// deflateMakeHuffmanCode's special case), and only they are counted
	// and placed.
	var used [deflateMaxNumSyms]uint16
	numUsedSyms := uint32(0)
	for sym := uint32(0); sym < numSyms; sym++ {
		used[numUsedSyms] = uint16(sym)
		numUsedSyms += b2u(freqs[sym] != 0)
		lens[sym] = 0
	}
	counters[0] = numSyms - numUsedSyms
	maxCounter := uint32(0)
	for _, sym := range used[:numUsedSyms] {
		ci := min(freqs[sym], numCounters-1)
		counters[ci]++
		maxCounter = max(maxCounter, ci)
	}

	// Make the counters cumulative, ignoring the zero-th, which counted
	// symbols with zero frequency. (Only up to the last nonzero one: the
	// placement reads no other, and if that is not the last counter the
	// heap sort below has nothing to sort.)
	sum := uint32(0)
	for i := uint32(1); i <= maxCounter; i++ {
		count := counters[i]
		counters[i] = sum
		sum += count
	}

	// Sort the nonzero-frequency symbols using the counters.
	for _, sym := range used[:numUsedSyms] {
		freq := freqs[sym]
		ci := min(freq, numCounters-1)
		symout[counters[ci]] = uint32(sym) | freq<<numSymbolBits
		counters[ci]++
	}

	// Sort the symbols counted in the last counter.
	if maxCounter == numCounters-1 {
		heapSort(symout[counters[numCounters-2]:],
			counters[numCounters-1]-counters[numCounters-2])
	}

	return numUsedSyms
}

func refBuildTree(a []uint32, symCount uint32) {
	lastIdx := symCount - 1

	// Index of the next lowest frequency leaf that still needs a parent.
	i := uint32(0)

	// Index of the next lowest frequency non-leaf that still needs a
	// parent, or 'e' if there is currently no such node.
	b := uint32(0)

	// Index of the next spot for a non-leaf (will overwrite a leaf).
	e := uint32(0)

	for {
		var newFreq uint32

		// Select the next two lowest frequency nodes among the leaves
		// a[i] and non-leaves a[b], and create a new node a[e] to be
		// their parent, with the sum of their frequencies. Usually the
		// next two lowest frequency nodes are of the same type (leaf or
		// non-leaf), so check those cases first.
		if i+1 <= lastIdx &&
			(b == e || (a[i+1]&freqMask) <= (a[b]&freqMask)) {
			// Two leaves
			newFreq = (a[i] & freqMask) + (a[i+1] & freqMask)
			i += 2
		} else if b+2 <= e &&
			(i > lastIdx ||
				(a[b+1]&freqMask) < (a[i]&freqMask)) {
			// Two non-leaves
			newFreq = (a[b] & freqMask) + (a[b+1] & freqMask)
			a[b] = (e << numSymbolBits) | (a[b] & symbolMask)
			a[b+1] = (e << numSymbolBits) | (a[b+1] & symbolMask)
			b += 2
		} else {
			// One leaf and one non-leaf
			newFreq = (a[i] & freqMask) + (a[b] & freqMask)
			a[b] = (e << numSymbolBits) | (a[b] & symbolMask)
			i++
			b++
		}
		a[e] = newFreq | (a[e] & symbolMask)

		// A binary tree with 'n' leaves has 'n - 1' non-leaves, so the
		// tree is complete once we've created 'n - 1' non-leaves.
		e++
		if e >= lastIdx {
			break
		}
	}
}

func refComputeLengthCounts(a []uint32, rootIdx uint32, lenCounts *[deflateMaxCodewordLen + 1]uint32,
	maxCodewordLen uint32) {
	for ln := uint32(0); ln <= maxCodewordLen; ln++ {
		lenCounts[ln] = 0
	}
	lenCounts[1] = 2

	// Set the root node's depth to 0.
	a[rootIdx] &= symbolMask

	for node := int(rootIdx) - 1; node >= 0; node-- {
		// Calculate the depth of this node.
		parent := a[node] >> numSymbolBits
		parentDepth := a[parent] >> numSymbolBits
		depth := parentDepth + 1

		// Set the depth of this node so that it is available when its
		// children (if any) are processed.
		a[node] = (a[node] & symbolMask) | (depth << numSymbolBits)

		// If needed, decrease the length to meet the length-limited
		// constraint.
		if depth >= maxCodewordLen {
			depth = maxCodewordLen
			for {
				depth--
				if lenCounts[depth] != 0 {
					break
				}
			}
		}

		// Account for the fact that we have a non-leaf node at the
		// current depth.
		lenCounts[depth]--
		lenCounts[depth+1] += 2
	}
}

func refGenCodewords(a []uint32, lens []uint8, lenCounts *[deflateMaxCodewordLen + 1]uint32,
	maxCodewordLen, numSyms uint32) {
	var nextCodewords [deflateMaxCodewordLen + 1]uint32

	// Assign codeword lengths to the symbols.
	i := 0
	for ln := maxCodewordLen; ln >= 1; ln-- {
		for count := lenCounts[ln]; count != 0; count-- {
			lens[a[i]&symbolMask] = uint8(ln)
			i++
		}
	}

	// Generate the codewords themselves: the lexicographically first
	// codeword of each length, then assign codewords in symbol order. This
	// produces a canonical code.
	nextCodewords[0] = 0
	nextCodewords[1] = 0
	for ln := uint32(2); ln <= maxCodewordLen; ln++ {
		nextCodewords[ln] = (nextCodewords[ln-1] + lenCounts[ln-1]) << 1
	}

	for sym := uint32(0); sym < numSyms; sym++ {
		// DEFLATE requires bit-reversed codewords.
		l := lens[sym]
		a[sym] = reverseCodeword(nextCodewords[l], l)
		nextCodewords[l]++
	}
}

func refMakeHuffmanCode(numSyms, maxCodewordLen uint32, freqs []uint32, lens []uint8, codewords []uint32) {
	a := codewords

	// Sort the symbols primarily by frequency and secondarily by symbol
	// value; 'a' shares storage with the codewords.
	numUsedSyms := refSortSymbols(numSyms, freqs, lens, a)

	// A complete Huffman code must contain at least 2 codewords; see the
	// long comment in C for why libdeflate always sends 2.
	if numUsedSyms < 2 {
		sym := uint32(0)
		if numUsedSyms != 0 {
			sym = a[0] & symbolMask
		}
		nonzeroIdx := sym
		if sym == 0 {
			nonzeroIdx = 1
		}
		codewords[0] = 0
		lens[0] = 1
		codewords[nonzeroIdx] = 1
		lens[nonzeroIdx] = 1
		return
	}

	// Build the stripped-down Huffman tree in 'a', then extract length
	// counts from it and generate the final codewords.
	refBuildTree(a, numUsedSyms)

	var lenCounts [deflateMaxCodewordLen + 1]uint32
	refComputeLengthCounts(a, numUsedSyms-2, &lenCounts, maxCodewordLen)
	refGenCodewords(a, lens, &lenCounts, maxCodewordLen, numSyms)
}

func refComputePrecodeItems(lens []uint8, numLens uint32, precodeFreqs *[deflateNumPrecodeSyms]uint32,
	precodeItems []uint32) uint32 {
	*precodeFreqs = [deflateNumPrecodeSyms]uint32{}

	itemptr := uint32(0)
	runStart := uint32(0)
	for {
		// Find the next run of codeword lengths.

		// ln = the length being repeated
		ln := lens[runStart]

		// Extend the run.
		runEnd := runStart
		for {
			runEnd++
			if runEnd == numLens || ln != lens[runEnd] {
				break
			}
		}

		if ln == 0 {
			// Run of zeroes.

			// Symbol 18: RLE 11 to 138 zeroes at a time.
			for (runEnd - runStart) >= 11 {
				extraBits := min((runEnd-runStart)-11, 0x7F)
				precodeFreqs[18]++
				precodeItems[itemptr] = 18 | (extraBits << 5)
				itemptr++
				runStart += 11 + extraBits
			}

			// Symbol 17: RLE 3 to 10 zeroes at a time.
			if (runEnd - runStart) >= 3 {
				extraBits := min((runEnd-runStart)-3, 0x7)
				precodeFreqs[17]++
				precodeItems[itemptr] = 17 | (extraBits << 5)
				itemptr++
				runStart += 3 + extraBits
			}
		} else {
			// A run of nonzero lengths.

			// Symbol 16: RLE 3 to 6 of the previous length.
			if (runEnd - runStart) >= 4 {
				precodeFreqs[ln]++
				precodeItems[itemptr] = uint32(ln)
				itemptr++
				runStart++
				for {
					extraBits := min((runEnd-runStart)-3, 0x3)
					precodeFreqs[16]++
					precodeItems[itemptr] = 16 | (extraBits << 5)
					itemptr++
					runStart += 3 + extraBits
					if (runEnd - runStart) < 3 {
						break
					}
				}
			}
		}

		// Output any remaining lengths without RLE.
		for runStart != runEnd {
			precodeFreqs[ln]++
			precodeItems[itemptr] = uint32(ln)
			itemptr++
			runStart++
		}
		if runStart == numLens {
			break
		}
	}

	return itemptr
}

func (c *Compressor) refPrecomputeHuffmanHeader() {
	p := &c.o.precode

	// Compute how many litlen and offset symbols are needed.
	for p.numLitlenSyms = deflateNumLitlenSyms; p.numLitlenSyms > 257; p.numLitlenSyms-- {
		if c.codes.lens[p.numLitlenSyms-1] != 0 {
			break
		}
	}

	for p.numOffsetSyms = deflateNumOffsetSyms; p.numOffsetSyms > 1; p.numOffsetSyms-- {
		if c.codes.lens[lensOffsetStart+p.numOffsetSyms-1] != 0 {
			break
		}
	}

	// If we're not using the full set of literal/length codeword lengths,
	// then temporarily move the offset codeword lengths over so that the
	// literal/length and offset codeword lengths are contiguous.
	// (copy has memmove semantics.)
	nl, no := p.numLitlenSyms, p.numOffsetSyms
	if nl != deflateNumLitlenSyms {
		copy(c.codes.lens[nl:nl+no], c.codes.lens[lensOffsetStart:lensOffsetStart+no])
	}

	// Compute the "items" (RLE / literal tokens and extra bits) with which
	// the codeword lengths in the larger code will be output.
	p.numItems = refComputePrecodeItems(c.codes.lens[:], nl+no, &p.freqs, p.items[:])

	// Build the precode.
	refMakeHuffmanCode(deflateNumPrecodeSyms, maxPreCodewordLen,
		p.freqs[:], p.lens[:], p.codewords[:])

	// Count how many precode lengths we actually need to output.
	for p.numExplicitLens = deflateNumPrecodeSyms; p.numExplicitLens > 4; p.numExplicitLens-- {
		if p.lens[deflatePrecodeLensPermutation[p.numExplicitLens-1]] != 0 {
			break
		}
	}

	// Restore the offset codeword lengths if needed.
	if nl != deflateNumLitlenSyms {
		copy(c.codes.lens[lensOffsetStart:lensOffsetStart+no], c.codes.lens[nl:nl+no])
	}
}

func (c *Compressor) refComputeFullLenCodewords(codes *deflateCodes) {
	for ln := uint32(deflateMinMatchLen); ln <= deflateMaxMatchLen; ln++ {
		slot := uint32(deflateLengthSlot[ln])
		litlenSym := deflateFirstLenSym + slot
		extraBits := ln - deflateLengthSlotBase[slot]

		c.o.length.codewords[ln] = codes.codewords.litlen[litlenSym] |
			(extraBits << codes.lens[litlenSym])
		c.o.length.lens[ln] = codes.lens[litlenSym] + deflateExtraLengthBits[slot]
	}
}

func (c *Compressor) refWriteDynamicHeader(w *outputBitstream, isFinalBlock bool) {
	pc := &c.o.precode
	numExplicitLens := pc.numExplicitLens
	numPrecodeItems := pc.numItems

	w.addBits(b2u(isFinalBlock), 1)
	w.addBits(deflateBlocktypeDynamicHuffman, 2)
	w.addBits(pc.numLitlenSyms-257, 5)
	w.addBits(pc.numOffsetSyms-1, 5)
	w.addBits(numExplicitLens-4, 4)

	// Output the lengths of the codewords in the precode. A 64-bit
	// bitbuffer is just one bit too small to hold the maximum number of
	// precode lens, so to minimize flushes one len is merged with the
	// previous fields.
	precodeSym := deflatePrecodeLensPermutation[0]
	w.addBits(uint32(pc.lens[precodeSym]), 3)
	w.flushBits()
	for i := uint32(1); i < numExplicitLens; i++ { // num_explicit_lens >= 4
		precodeSym = deflatePrecodeLensPermutation[i]
		w.addBits(uint32(pc.lens[precodeSym]), 3)
	}
	w.flushBits()

	// Output the lengths of the codewords in the litlen and offset codes,
	// encoded by the precode.
	for i := uint32(0); i < numPrecodeItems; i++ { // num_items >= 1
		precodeItem := pc.items[i]
		precodeSym := precodeItem & 0x1F
		w.addBits(pc.codewords[precodeSym], uint(pc.lens[precodeSym]))
		w.addBits(precodeItem>>5, uint(deflateExtraPrecodeBits[precodeSym]))
		w.flushBits()
	}
}

func (c *Compressor) refFlushBlock(os *outputBitstream, block []byte, sequences []deflateSequence,
	isFinalBlock bool) {
	// All the output bitstream state is kept in a local copy (C: locals
	// bitbuf, bitcount, out_next, out_fast_end) and stored back at the end.
	w := *os
	w.setFastEnd()
	blockLength := uint32(len(block))

	// The cost for each block type, in bits. Start with the cost of the
	// block header which is 3 bits.
	dynamicCost := uint32(3)
	staticCost := uint32(3)
	uncompressedCost := uint32(3)

	// Precompute the precode items and build the precode.
	c.refPrecomputeHuffmanHeader()
	pc := &c.o.precode

	// Account for the cost of encoding dynamic Huffman codes.
	dynamicCost += 5 + 5 + 4 + (3 * pc.numExplicitLens)
	for sym := range deflateNumPrecodeSyms {
		extra := uint32(deflateExtraPrecodeBits[sym])
		dynamicCost += pc.freqs[sym] * (extra + uint32(pc.lens[sym]))
	}

	// Account for the cost of encoding literals.
	sym := 0
	for ; sym < 144; sym++ {
		dynamicCost += c.freqs.litlen[sym] * uint32(c.codes.lens[sym])
		staticCost += c.freqs.litlen[sym] * 8
	}
	for ; sym < 256; sym++ {
		dynamicCost += c.freqs.litlen[sym] * uint32(c.codes.lens[sym])
		staticCost += c.freqs.litlen[sym] * 9
	}

	// Account for the cost of encoding the end-of-block symbol.
	dynamicCost += uint32(c.codes.lens[deflateEndOfBlock])
	staticCost += 7

	// Account for the cost of encoding lengths.
	for sym = deflateFirstLenSym; sym < deflateFirstLenSym+len(deflateExtraLengthBits); sym++ {
		extra := uint32(deflateExtraLengthBits[sym-deflateFirstLenSym])
		dynamicCost += c.freqs.litlen[sym] * (extra + uint32(c.codes.lens[sym]))
		staticCost += c.freqs.litlen[sym] * (extra + uint32(c.staticCodes.lens[sym]))
	}

	// Account for the cost of encoding offsets.
	for sym = 0; sym < len(deflateExtraOffsetBits); sym++ {
		extra := uint32(deflateExtraOffsetBits[sym])
		dynamicCost += c.freqs.offset[sym] * (extra + uint32(c.codes.lens[lensOffsetStart+sym]))
		staticCost += c.freqs.offset[sym] * (extra + 5)
	}

	// Compute the cost of using uncompressed blocks: alignment, LEN/NLEN,
	// 40 bits per extra block of at most UINT16_MAX bytes, and the data.
	bitcount := uint32(w.bitcount)
	uncompressedCost += (-(bitcount + 3) & 7) + 32 +
		(40 * ((blockLength+math.MaxUint16-1)/math.MaxUint16 - 1)) +
		(8 * blockLength)

	// Choose and output the cheapest type of block. If there is a tie,
	// prefer uncompressed, then static, then dynamic.
	bestCost := min(dynamicCost, min(staticCost, uncompressedCost))

	// If the block isn't going to fit, then stop early.
	if int64((bitcount+bestCost+7)/8) > int64(len(w.out)-w.next) {
		os.overflow = true
		return
	}
	// Else, now we know that the block fits, so no further bounds checks
	// on the output buffer are required until the next block.

	if bestCost == uncompressedCost {
		c.writeUncompressedBlocks(&w, block, isFinalBlock)
		*os = w
		return
	}

	var codes *deflateCodes
	if bestCost == staticCost {
		// Static Huffman block
		codes = &c.staticCodes
		w.addBits(b2u(isFinalBlock), 1)
		w.addBits(deflateBlocktypeStaticHuffman, 2)
		w.flushBits()
	} else {
		// Dynamic Huffman block
		codes = &c.codes
		c.refWriteDynamicHeader(&w, isFinalBlock)
	}

	// Output the literals and matches for a dynamic or static block.
	c.refComputeFullLenCodewords(codes)
	if sequences == nil {
		c.writeOptimumPath(&w, codes, blockLength)
	} else if useWriteSequencesAsm {
		// writeSequences in assembly, for the whole sequence list.
		r := w.regs()
		writeSequencesAsm(&r, w.out, codes, &c.o.length, block, &sequences[0])
		w.setRegs(r)
	} else {
		c.writeSequences(&w, codes, block, sequences)
	}

	// Output the end-of-block symbol.
	w.addBits(codes.codewords.litlen[deflateEndOfBlock], uint(codes.lens[deflateEndOfBlock]))
	w.flushBits()
	*os = w
}
