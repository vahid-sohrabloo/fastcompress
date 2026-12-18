// Not a port: ready-made Huffman codes for small level 1 inputs
// (SetHuffmanTable, SetAdaptiveHuffman). libdeflate counts the symbols of
// every block and builds codes for it, which on a few KiB takes about as
// long as the match search. A HuffmanTable holds codes made earlier, from
// samples or from this compressor's recent blocks, with their block header
// already encoded, so that a block only needs the search and the output of
// its sequences.
//
// Every symbol has a codeword in a table, so a table can code any block, if
// not well. finishFastestSmall therefore falls back to codes of the block's
// own (finishBlock, which also considers a static and a stored block) when
//
//   - the block is shorter than huffMinBlock: the table's header would be a
//     large part of the output, and a static block is often smaller;
//   - matches cover less than 1/huffMinMatchedDiv of the block: it hardly
//     compresses, and would most likely fail the next checks;
//   - the output does not fit in the buffer, or is larger than the block.
//     The size is only known once written, so unless the longest codewords
//     would fit too it is written to a scratch buffer first;
//   - the output is larger than 1 + 1/huffSlackDiv times what the table's
//     training data would have taken for as many literals and matches. The
//     output is then dropped.
//
// A block that looks incompressible (fsIncompressible) is stored before any of
// this.

package deflate

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

const (
	// The shortest block coded with a table.
	huffMinBlock = 512
	// See above.
	huffSlackDiv      = 8
	huffMinMatchedDiv = 16
	// The adaptive table is used while it costs, on average over the
	// blocks that got their own codes, at most this much more than those
	// codes (in 1/256).
	huffMaxLoss = 26
	// Training counts are scaled to this sum, so that an unseen symbol
	// (counted once) is rare even after one small block. The adaptive sums
	// settle at 8 times this (see decay), which must be below the 1 << 22
	// that deflateMakeHuffmanCode can take.
	huffTrainTotal = 1 << 18
	// Of a training sample only this much is used: always one block, as it has
	// fewer than fastSeqStoreLength matches (of at least 4 bytes) before its
	// end.
	huffTrainMax = 4 * fastSeqStoreLength
	// The adaptive table is renewed after this many blocks.
	huffRenewBlocks = 32
	// After the n-th rejected table in a row 2^(n-1) blocks, the rejecting
	// one included, at most 1 << huffMaxBackoffLog, get codes of their own
	// before the next table is made.
	huffMaxBackoffLog = 6
	// Cost averages are in 1/256 bit.
	huffCostShift = 8
	// Room for a block of smallInputMax literals of the longest codeword (a
	// match, of at least 4 bytes, takes less) with its header.
	huffScratch = smallInputMax*maxLitlenCodewordLen/8 + 512
	// Longest match output: length codeword, extra bits, offset codeword,
	// extra bits.
	huffMaxMatchBits = maxLitlenCodewordLen + deflateMaxExtraLengthBits + maxOffsetCodewordLen + deflateMaxExtraOffsetBits

	// Symbols that may occur (the last ones of both codes are reserved).
	huffLitlenSyms = 286
	huffOffsetSyms = 30
)

// ErrBadHuffmanTable is returned by ParseHuffmanTable for invalid data.
var ErrBadHuffmanTable = errors.New("deflate: invalid Huffman table")

// The encoded form: huffMagic, litCost and matchCost (big endian uint32),
// then the codeword lengths, 4 bits each (the first of two in the low bits).
const (
	huffMagic       = "FHT\x01"
	huffEncodedSize = len(huffMagic) + 8 + (huffLitlenSyms+huffOffsetSyms)/2
	huffMaxCost     = huffMaxMatchBits << huffCostShift
)

// ErrNoTrainingData is returned by TrainHuffmanTable when no sample is long
// enough to learn from.
var ErrNoTrainingData = errors.New("deflate: no usable training samples")

// HuffmanTable is a pair of Huffman codes in which every symbol has a
// codeword. The zero value is an empty table.
type HuffmanTable struct {
	codes deflateCodes
	full  deflateLengthCodes

	// Average cost of a literal and of a match (extra bits included) of the
	// training data.
	litCost, matchCost uint32
	// Longest literal codeword; 0 for an empty table.
	maxLitLen uint32

	// The encoded header of a final block that starts at a byte boundary;
	// bit 0 is BFINAL.
	header    [320]byte
	headerLen int
	tailBits  uint64
	tailCount uint
}

// huffState is the Compressor's state for tables.
type huffState struct {
	huffLearnt
	adaptive bool
	// huffLearnt at the start of a call that may not fit in dst, restored if
	// it does not: a call that returns 0 leaves the state as it was.
	saved huffLearnt

	scratch [huffScratch]byte
}

// huffLearnt is what huffState learns from the blocks it outputs.
type huffLearnt struct {
	table HuffmanTable // a copy of the one set, or the adaptive one
	use   bool         // whether blocks are coded with table

	freqs    deflateFreqs // decaying sum of the blocks learnt from
	left     int          // blocks until table is renewed, or made again after a rejection
	rejected uint         // tables rejected in a row
	loss     int          // moving average, see huffMaxLoss
}

// build makes t from the symbol counts, using c (whose codes and header
// state it overwrites).
func (t *HuffmanTable) build(c *Compressor, freqs *deflateFreqs) {
	f := *freqs
	for i := range huffLitlenSyms {
		f.litlen[i]++
	}
	for i := range huffOffsetSyms {
		f.offset[i]++
	}
	deflateMakeHuffmanCodes(&f, &c.codes)
	t.init(c)

	var lits, litBits, matches, matchBits uint64
	for i, n := range f.litlen[:huffLitlenSyms] {
		l := uint64(t.codes.lens[i])
		if i < deflateEndOfBlock {
			lits += uint64(n)
			litBits += uint64(n) * l
		} else if i >= deflateFirstLenSym {
			matches += uint64(n)
			matchBits += uint64(n) * (l + uint64(deflateExtraLengthBits[i-deflateFirstLenSym]))
		}
	}
	var offs, offBits uint64
	for i, n := range f.offset[:huffOffsetSyms] {
		offs += uint64(n)
		offBits += uint64(n) * uint64(t.codes.lens[lensOffsetStart+i]+deflateExtraOffsetBits[i])
	}
	t.litCost = uint32(litBits << huffCostShift / lits)
	t.matchCost = uint32(matchBits<<huffCostShift/matches + offBits<<huffCostShift/offs)
}

// init sets everything but the costs from c.codes.
func (t *HuffmanTable) init(c *Compressor) {
	t.codes = c.codes // first: precomputeHuffmanHeader uses the lens as scratch
	c.precomputeHuffmanHeader()
	c.computeFullLenCodewords(&t.codes)
	t.full = c.o.length
	t.maxLitLen = 0
	for _, l := range t.codes.lens[:deflateEndOfBlock] {
		t.maxLitLen = max(t.maxLitLen, uint32(l))
	}
	var w outputBitstream
	w.init(t.header[:])
	c.writeDynamicHeader(&w, true)
	t.headerLen, t.tailBits, t.tailCount = w.next, w.bitbuf, w.bitcount
}

// countSequences adds the symbols of block, split into seqs, to c.freqs
// (without the end-of-block symbol).
func (c *Compressor) countSequences(block []byte, seqs []deflateSequence) {
	litlen := &c.freqs.litlen
	for i := range seqs {
		sq := &seqs[i]
		n := sq.litrunlenAndLength & seqLitrunlenMask
		lits := block[:n]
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
		l := sq.litrunlenAndLength >> seqLengthShift
		if l == 0 {
			break // the last one
		}
		litlen[deflateFirstLenSym+uint32(deflateLengthSlot[l])]++
		c.freqs.offset[sq.offsetSlot&31]++
		block = block[n+l:]
	}
}

// useNext reports whether the next block is to be tried with the table; its
// symbols then need not be counted during the search.
func (h *huffState) useNext() bool {
	return h != nil && h.use && (!h.adaptive || h.left > 0)
}

// finishFastestSmall outputs a block of deflateCompressFastestSmall: seqs,
// whose matches cover matched bytes, with the table of h if there is one
// (h may be nil) and it suits the block, else with codes of its own. lits are
// the literals after the last match, not in seqs yet; counted is whether
// c.freqs has the other symbols. A block that looks incompressible is stored.
func (c *Compressor) finishFastestSmall(h *huffState, os *outputBitstream, block, lits []byte, seqs []deflateSequence,
	matched int, counted, final bool) {
	if fsIncompressible(block, matched) {
		c.writeStoredRange(os, block, final)
		return
	}
	seqs[len(seqs)-1].litrunlenAndLength += uint32(len(lits))
	if counted {
		for _, b := range lits {
			c.freqs.litlen[b]++
		}
	}
	if h != nil && (len(block) < huffMinBlock || matched < len(block)/huffMinMatchedDiv) {
		h = nil
	}
	if h != nil && !counted {
		suits, done := h.table.writeBlock(c, os, block, seqs, matched, final)
		if done {
			h.left, h.rejected = h.left-1, 0
			return
		}
		if suits {
			h = nil // only dst is too small: nothing to learn from that
		} else {
			h.reject()
		}
	}
	if !counted {
		c.countSequences(block, seqs)
	}
	c.finishBlock(os, block, seqs, final)
	if h != nil && h.adaptive && !os.overflow {
		h.learn(c)
	}
}

// reject records that the table did not suit a block.
func (h *huffState) reject() {
	if h.adaptive {
		h.use = false
		h.left = 1 << h.rejected
		h.rejected = min(h.rejected+1, huffMaxBackoffLog)
	}
}

// learn adds the block just output with codes of its own (c.freqs, c.codes)
// to what the adaptive table is made from, and makes it when it is due.
func (h *huffState) learn(c *Compressor) {
	if h.table.maxLitLen != 0 { // made before
		own, table := c.freqs.cost(&c.codes), c.freqs.cost(&h.table.codes)
		loss := (int(table) - int(own)) * 256 / int(own)
		h.loss += (loss - h.loss) / 4
	}
	h.freqs.decay()
	h.freqs.add(&c.freqs)
	if !h.use && h.left > 1 {
		h.left--
		return
	}
	h.table.build(c, &h.freqs)
	if h.loss > huffMaxLoss {
		h.reject()
		h.left++ // this block is done already
		return
	}
	h.use = true
	h.left = huffRenewBlocks
}

// cost returns the size in bits of the symbols f with codes, without the
// extra bits' share, which does not depend on them.
func (f *deflateFreqs) cost(codes *deflateCodes) uint64 {
	n := uint64(0)
	for i, k := range f.litlen[:huffLitlenSyms] {
		n += uint64(k) * uint64(codes.lens[i])
	}
	for i, k := range f.offset[:huffOffsetSyms] {
		n += uint64(k) * uint64(codes.lens[lensOffsetStart+i])
	}
	return n
}

// add adds g to f, its literals and lengths, and its offsets, scaled to
// huffTrainTotal.
func (f *deflateFreqs) add(g *deflateFreqs) {
	addScaled(f.litlen[:], g.litlen[:])
	addScaled(f.offset[:], g.offset[:])
}

func addScaled(f, g []uint32) {
	sum := uint64(0)
	for _, n := range g {
		sum += uint64(n)
	}
	if sum == 0 {
		return
	}
	scale := huffTrainTotal << 16 / sum
	for i, n := range g {
		f[i] += uint32(uint64(n) * scale >> 16)
	}
}

// decay takes an eighth off f, so that old blocks fade out.
func (f *deflateFreqs) decay() {
	for i := range f.litlen {
		f.litlen[i] -= f.litlen[i] / 8
	}
	for i := range f.offset {
		f.offset[i] -= f.offset[i] / 8
	}
}

// writeBlock outputs the block with t and reports done, or leaves os as it was
// if t does not suit the block or (suits is then true) the output does not fit.
// The input has at most smallInputMax bytes, so os.out is never one that grows.
func (t *HuffmanTable) writeBlock(c *Compressor, os *outputBitstream, block []byte, seqs []deflateSequence,
	matched int, final bool) (suits, done bool) {
	lits, matches := uint64(len(block)-matched), uint64(len(seqs)-1)
	// Bits before the block, header, literals, matches, end of block, and
	// the word the last flush stores.
	bound := (7+lits*uint64(t.maxLitLen)+matches*huffMaxMatchBits+maxLitlenCodewordLen)/8 + uint64(t.headerLen) + 2 + wordBytes
	w := *os
	scratch := bound > uint64(len(os.out)-os.next)
	if scratch {
		w.out, w.next = c.huff.scratch[:], 0
	}
	w.setFastEnd()
	start := uint64(w.next)*8 + uint64(w.bitcount)
	t.writeHeader(&w, final)
	if useWriteSequencesAsm {
		r := w.regs()
		writeSequencesAsm(&r, w.out, &t.codes, &t.full, block, &seqs[0])
		w.setRegs(r)
	} else {
		c.o.length = t.full
		c.writeSequences(&w, &t.codes, block, seqs)
	}
	w.addBits(t.codes.codewords.litlen[deflateEndOfBlock], uint(t.codes.lens[deflateEndOfBlock]))
	w.flushBits()

	size := uint64(w.next)*8 + uint64(w.bitcount) - start
	want := uint64(t.headerLen)*8 + (lits*uint64(t.litCost)+matches*uint64(t.matchCost))>>huffCostShift
	if size > want+want/huffSlackDiv || size > uint64(len(block))*8 {
		return false, false
	}
	if scratch {
		if w.next+int(w.bitcount+7)/8 > len(os.out)-os.next {
			return true, false
		}
		copy(os.out[os.next:], w.out[:w.next])
		os.next += w.next
		os.bitbuf, os.bitcount = w.bitbuf, w.bitcount
		return true, true
	}
	*os = w
	return true, true
}

// writeHeader outputs the block header. w has room for it and more.
func (t *HuffmanTable) writeHeader(w *outputBitstream, final bool) {
	first := t.header[0]
	if !final {
		first &^= 1
	}
	if w.bitcount == 0 {
		copy(w.out[w.next:], t.header[:t.headerLen])
		w.out[w.next] = first
		w.next += t.headerLen
		w.bitbuf, w.bitcount = t.tailBits, t.tailCount
		return
	}
	w.addBits(uint32(first), 8)
	w.flushBits()
	for _, b := range t.header[1:t.headerLen] {
		w.addBits(uint32(b), 8)
		w.flushBits()
	}
	w.addBits(uint32(t.tailBits), t.tailCount)
	w.flushBits()
}

// TrainHuffmanTable makes a table for data like samples, each of which
// counts the same however long it is. Samples are compressed as the inputs
// will be, of a longer one only the first huffTrainMax bytes. Ones that are
// too short to be coded with a table or hardly compress are skipped.
func TrainHuffmanTable(samples [][]byte) (*HuffmanTable, error) {
	c, err := NewCompressor(1)
	if err != nil {
		return nil, err
	}
	c.SetSmallInputTuning(true)
	dst := make([]byte, c.CompressBound(huffTrainMax))
	var sum [huffLitlenSyms + huffOffsetSyms]uint64
	used := uint64(0)
	for _, s := range samples {
		s = s[:min(len(s), huffTrainMax)]
		if len(s) < huffMinBlock || c.Compress(dst, s) > len(s)-len(s)/huffMinMatchedDiv {
			continue
		}
		var f deflateFreqs
		f.add(&c.freqs)
		for i := range huffLitlenSyms {
			sum[i] += uint64(f.litlen[i])
		}
		for i := range huffOffsetSyms {
			sum[huffLitlenSyms+i] += uint64(f.offset[i])
		}
		used++
	}
	if used == 0 {
		return nil, ErrNoTrainingData
	}
	var f deflateFreqs
	for i := range huffLitlenSyms {
		f.litlen[i] = uint32(sum[i] / used)
	}
	for i := range huffOffsetSyms {
		f.offset[i] = uint32(sum[huffLitlenSyms+i] / used)
	}
	t := new(HuffmanTable)
	t.build(c, &f)
	return t, nil
}

// SetHuffmanTable makes level 1 code inputs of at most smallInputMax bytes
// without history with t, as described above; nil or an empty table turns
// tables off.
func (c *Compressor) SetHuffmanTable(t *HuffmanTable) {
	c.huff = nil
	if t != nil && t.maxLitLen != 0 && c.pf != nil {
		c.huff = &huffState{huffLearnt: huffLearnt{table: *t, use: true}}
		c.allocFastestSmall()
	}
}

// SetAdaptiveHuffman turns on or off a table made, and renewed every
// huffRenewBlocks blocks, from the inputs of this Compressor.
func (c *Compressor) SetAdaptiveHuffman(on bool) {
	c.huff = nil
	if on && c.pf != nil {
		c.huff = &huffState{adaptive: true}
		c.allocFastestSmall()
	}
}

// symLens calls f for the codeword length of every symbol in use.
func (codes *deflateCodes) symLens(f func(i int, l *uint8)) {
	for i := range huffLitlenSyms {
		f(i, &codes.lens[i])
	}
	for i := range huffOffsetSyms {
		f(huffLitlenSyms+i, &codes.lens[lensOffsetStart+i])
	}
}

// Append appends the encoded form of t to b.
func (t *HuffmanTable) Append(b []byte) []byte {
	b = append(b, huffMagic...)
	b = binary.BigEndian.AppendUint32(b, t.litCost)
	b = binary.BigEndian.AppendUint32(b, t.matchCost)
	t.codes.symLens(func(i int, l *uint8) {
		if i%2 == 0 {
			b = append(b, *l)
		} else {
			b[len(b)-1] |= *l << 4
		}
	})
	return b
}

// ParseHuffmanTable decodes the result of Append.
func ParseHuffmanTable(b []byte) (*HuffmanTable, error) {
	if len(b) != huffEncodedSize || string(b[:len(huffMagic)]) != huffMagic {
		return nil, ErrBadHuffmanTable
	}
	b = b[len(huffMagic):]
	t := &HuffmanTable{litCost: binary.BigEndian.Uint32(b), matchCost: binary.BigEndian.Uint32(b[4:])}
	b = b[8:]
	c := new(Compressor)
	c.codes.symLens(func(i int, l *uint8) { *l = b[i/2] >> (i % 2 * 4) & 15 })
	if t.litCost > huffMaxCost || t.matchCost > huffMaxCost ||
		!canonicalCode(c.codes.codewords.litlen[:huffLitlenSyms], c.codes.lens[:], maxLitlenCodewordLen) ||
		!canonicalCode(c.codes.codewords.offset[:huffOffsetSyms], c.codes.lens[lensOffsetStart:], maxOffsetCodewordLen) {
		return nil, ErrBadHuffmanTable
	}
	t.init(c)
	return t, nil
}

// canonicalCode sets the codewords of the code with the given lengths, and
// reports whether it is complete and all lengths are in 1..maxLen.
func canonicalCode(codewords []uint32, lens []uint8, maxLen uint8) bool {
	lens = lens[:len(codewords)]
	next := uint32(0)
	for l := uint8(1); l <= maxLen; l++ {
		next <<= 1
		for i := range codewords {
			if lens[i] == l {
				if next>>l != 0 {
					return false // too many codewords
				}
				codewords[i] = uint32(bits.Reverse16(uint16(next)) >> (16 - l))
				next++
			}
		}
	}
	for _, l := range lens {
		if l == 0 || l > maxLen {
			return false
		}
	}
	return next == 1<<maxLen
}
