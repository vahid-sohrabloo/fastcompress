// Old-versus-new tests of the Huffman code builder and the dynamic header
// code: the faster huffman.go / flush_block.go functions must give exactly
// what the step-for-step ports of huffman_ref_test.go give, on random
// frequency tables of every alphabet size, random codeword length arrays
// and random blocks. FASTCOMPRESS_HUFF_EQUIV=k runs k times as many cases.

package deflate

import (
	"bytes"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
)

// equivN scales a case count: n/10 with -short, n*FASTCOMPRESS_HUFF_EQUIV
// if set.
func equivN(t testing.TB, n int) int {
	if s := os.Getenv("FASTCOMPRESS_HUFF_EQUIV"); s != "" {
		k, err := strconv.Atoi(s)
		if err != nil || k < 1 {
			t.Fatalf("FASTCOMPRESS_HUFF_EQUIV=%q", s)
		}
		return n * k
	}
	if testing.Short() {
		return max(n/10, 1)
	}
	return n
}

// genEquivFreqs draws n frequencies (n >= 2; for n == 2 not both 0):
// genFreqs' distributions, plus the shapes of small blocks and the edge
// cases of the builder (no / one / two used symbols, all equal, huge).
func genEquivFreqs(r *rand.Rand, n int) []uint32 {
	f := make([]uint32, n)
	switch r.IntN(10) {
	case 0, 1:
		return genFreqs(r, n)
	case 2: // a small block: a few used symbols, small counts
		used := 1 + r.IntN(n)
		top := uint32(1) << r.IntN(12)
		for range used {
			f[r.IntN(n)] = 1 + r.Uint32N(top)
		}
	case 3: // all equal
		v := []uint32{1, 2, 7, 1 << 20, 1<<22 - 1, 1 << 22, 1 << 31, ^uint32(0)}[r.IntN(8)]
		for i := range f {
			f[i] = v
		}
	case 4: // one used symbol (often 0, 1 or the last)
		s := []int{0, 1, n - 1, r.IntN(n)}[r.IntN(4)]
		f[s] = 1 + r.Uint32N([]uint32{1, 100, 1 << 31}[r.IntN(3)])
	case 5: // two used symbols
		f[r.IntN(n)] = 1 + r.Uint32N(1<<uint(r.IntN(32)))
		f[r.IntN(n)] = 1 + r.Uint32N(1<<uint(r.IntN(32)))
	case 6: // none used
	case 7: // huge: packed values and sums wrap
		for i := range f {
			if r.IntN(3) != 0 {
				f[i] = ^uint32(0) - r.Uint32N(1<<uint(r.IntN(32)))
			}
		}
	case 8: // clustered: a window of used symbols, rare others
		lo := r.IntN(n)
		hi := lo + r.IntN(n-lo) + 1
		for i := lo; i < hi; i++ {
			if r.IntN(4) != 0 {
				f[i] = 1 + r.Uint32N(64)
			}
		}
		for range r.IntN(4) {
			f[r.IntN(n)] = 1 + r.Uint32N(1000)
		}
	default: // ties at the counter boundary (freq around numSyms - 1)
		for i := range f {
			if r.IntN(2) == 0 {
				f[i] = uint32(max(0, n-3+r.IntN(5)))
			}
		}
	}
	if n == 2 && f[0] == 0 && f[1] == 0 {
		f[r.IntN(2)] = 1
	}
	return f
}

// equivAlphabets are the (numSyms, maxCodewordLen) pairs the builder is
// called with (288 / 32 / 19) and DEFLATE's used sizes (286 / 30).
var equivAlphabets = [][2]uint32{
	{deflateNumLitlenSyms, maxLitlenCodewordLen},
	{286, maxLitlenCodewordLen},
	{deflateNumOffsetSyms, maxOffsetCodewordLen},
	{30, maxOffsetCodewordLen},
	{deflateNumPrecodeSyms, maxPreCodewordLen},
}

// checkMakeCodeEquiv builds the code of freqs with deflateMakeHuffmanCode
// and refMakeHuffmanCode, into lens and codewords buffers (longer than
// numSyms) holding the same random bytes, and compares all of both.
func checkMakeCodeEquiv(t testing.TB, r *rand.Rand, numSyms, maxLen uint32, freqs []uint32) {
	t.Helper()
	extra := r.IntN(9)
	lensNew := make([]uint8, int(numSyms)+extra)
	cwNew := make([]uint32, int(numSyms)+extra)
	for i := range lensNew {
		lensNew[i] = uint8(r.Uint32())
		cwNew[i] = r.Uint32()
	}
	lensRef := slices.Clone(lensNew)
	cwRef := slices.Clone(cwNew)
	deflateMakeHuffmanCode(numSyms, maxLen, freqs, lensNew, cwNew)
	refMakeHuffmanCode(numSyms, maxLen, freqs, lensRef, cwRef)
	if !slices.Equal(lensNew, lensRef) {
		t.Fatalf("n %d max %d freqs %v: lens\n new %v\n ref %v", numSyms, maxLen, freqs, lensNew, lensRef)
	}
	if !slices.Equal(cwNew, cwRef) {
		t.Fatalf("n %d max %d freqs %v: codewords\n new %v\n ref %v", numSyms, maxLen, freqs, cwNew, cwRef)
	}
}

// TestHuffmanEquivMakeCode: deflateMakeHuffmanCode against the old builder
// on random frequency tables of every alphabet size, of every size 2..288
// at the litlen limit, and on every one- and two-symbol table of the
// precode.
func TestHuffmanEquivMakeCode(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	n := equivN(t, 20000)
	for _, al := range equivAlphabets {
		for range n {
			checkMakeCodeEquiv(t, r, al[0], al[1], genEquivFreqs(r, int(al[0])))
		}
	}
	for range n / 4 {
		numSyms := 2 + r.IntN(deflateMaxNumSyms-1)
		checkMakeCodeEquiv(t, r, uint32(numSyms), maxLitlenCodewordLen, genEquivFreqs(r, numSyms))
	}
	for a := range deflateNumPrecodeSyms {
		for b := range deflateNumPrecodeSyms {
			f := make([]uint32, deflateNumPrecodeSyms)
			f[a] = 1 + uint32(b)
			f[b] += 3
			checkMakeCodeEquiv(t, r, deflateNumPrecodeSyms, maxPreCodewordLen, f)
		}
	}
}

// genEquivLens draws numLens codeword lengths (0..15) followed by garbage
// (lens may be longer than numLens).
func genEquivLens(r *rand.Rand, numLens, size int) []uint8 {
	lens := make([]uint8, size)
	for i := range lens {
		lens[i] = uint8(r.Uint32())
	}
	val := func() uint8 {
		if r.IntN(2) == 0 {
			return 0
		}
		return uint8(1 + r.IntN(15))
	}
	switch r.IntN(6) {
	case 0: // independent
		for i := range numLens {
			lens[i] = uint8(r.IntN(16))
		}
	case 1: // runs of random lengths
		for i := 0; i < numLens; {
			v, k := val(), 1+r.IntN([]int{4, 12, 150}[r.IntN(3)])
			for ; k > 0 && i < numLens; k-- {
				lens[i] = v
				i++
			}
		}
	case 2: // mostly zero
		for i := range numLens {
			lens[i] = 0
			if r.IntN(10) == 0 {
				lens[i] = uint8(1 + r.IntN(15))
			}
		}
	case 3: // one value
		v := val()
		for i := range numLens {
			lens[i] = v
		}
	case 4: // two values, short runs
		a, b := val(), val()
		for i := range numLens {
			lens[i] = a
			if r.IntN(3) == 0 {
				a, b = b, a
			}
		}
	default: // a real code's lengths, offset lengths moved down as in
		// precomputeHuffmanHeader
		var codes deflateCodes
		f := deflateFreqs{}
		copy(f.litlen[:], genEquivFreqs(r, deflateNumLitlenSyms))
		copy(f.offset[:], genEquivFreqs(r, deflateNumOffsetSyms))
		deflateMakeHuffmanCodes(&f, &codes)
		nl := min(numLens, 257+r.IntN(32))
		copy(lens[:nl], codes.lens[:nl])
		k := copy(lens[nl:numLens], codes.lens[lensOffsetStart:])
		clear(lens[nl+k : numLens])
	}
	return lens
}

// checkPrecodeItemsEquiv compares deflateComputePrecodeItems with the old
// version: the count, the frequencies (both start as garbage) and the items
// (in buffers of itemsLen entries holding the same garbage; the new version
// may store past the count, see there).
func checkPrecodeItemsEquiv(t testing.TB, r *rand.Rand, lens []uint8, numLens uint32, itemsLen int) {
	t.Helper()
	var freqsNew, freqsRef [deflateNumPrecodeSyms]uint32
	for i := range freqsNew {
		freqsNew[i] = r.Uint32()
	}
	freqsRef = freqsNew
	itemsNew := make([]uint32, itemsLen)
	for i := range itemsNew {
		itemsNew[i] = r.Uint32()
	}
	itemsRef := slices.Clone(itemsNew)
	lensCopy := slices.Clone(lens)
	nNew := deflateComputePrecodeItems(lens, numLens, &freqsNew, itemsNew)
	nRef := refComputePrecodeItems(lens, numLens, &freqsRef, itemsRef)
	if !bytes.Equal(lens, lensCopy) {
		t.Fatalf("lens modified")
	}
	if nNew != nRef || freqsNew != freqsRef || !slices.Equal(itemsNew[:nNew], itemsRef[:nRef]) {
		t.Fatalf("numLens %d lens %v:\n new %d %v %v\n ref %d %v %v", numLens, lens[:numLens],
			nNew, freqsNew, itemsNew[:nNew], nRef, freqsRef, itemsRef[:nRef])
	}
}

// TestHuffmanEquivPrecodeItems: deflateComputePrecodeItems against the old
// version for every numLens 1..320 and random ones, with lens exactly
// numLens long or longer (the 8-byte compares near the end), and items
// buffers exactly numLens long (no room for the 3-item stores near the end)
// or longer.
func TestHuffmanEquivPrecodeItems(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	n := equivN(t, 100000)
	const maxLens = deflateNumLitlenSyms + deflateNumOffsetSyms
	for i := range n {
		numLens := 1 + i%maxLens
		if i >= 4*maxLens {
			numLens = 1 + r.IntN(maxLens)
		}
		size := []int{numLens, numLens + r.IntN(9), maxLens, numLens + 8 + r.IntN(16)}[r.IntN(4)]
		lens := genEquivLens(r, numLens, size)
		itemsLen := []int{numLens, numLens + r.IntN(3), maxLens}[r.IntN(3)]
		checkPrecodeItemsEquiv(t, r, lens, uint32(numLens), itemsLen)
	}
}

// equivPair draws the frequencies of a block (litlen and offset).
func equivPair(r *rand.Rand) deflateFreqs {
	var f deflateFreqs
	copy(f.litlen[:], genEquivFreqs(r, deflateNumLitlenSyms))
	copy(f.offset[:], genEquivFreqs(r, deflateNumOffsetSyms))
	if r.IntN(4) != 0 {
		f.litlen[deflateEndOfBlock] = max(f.litlen[deflateEndOfBlock], 1) // as deflate_finish_block
	}
	return f
}

// checkHeaderEquiv builds the codes of f with deflateMakeHuffmanCodes (in
// cNew) and the old builder (in cRef), then compares: the codes,
// precomputeHuffmanHeader (all of c.o.precode, the items up to their
// count, and c.codes after it), computeFullLenCodewords on the dynamic and
// the static codes (all of c.o.length), and the dynamic header written by
// writeDynamicHeader (all of the buffer, including the bytes past the end
// that the whole-word flushes set, and the bit writer state)
// after start bytes and bitcount pending bits, into a buffer with slack
// bytes after what the header needs.
func checkHeaderEquiv(t testing.TB, r *rand.Rand, cNew, cRef *Compressor, f *deflateFreqs) {
	t.Helper()
	deflateMakeHuffmanCodes(f, &cNew.codes)
	refMakeHuffmanCode(deflateNumLitlenSyms, maxLitlenCodewordLen, f.litlen[:],
		cRef.codes.lens[:lensOffsetStart], cRef.codes.codewords.litlen[:])
	refMakeHuffmanCode(deflateNumOffsetSyms, maxOffsetCodewordLen, f.offset[:],
		cRef.codes.lens[lensOffsetStart:], cRef.codes.codewords.offset[:])
	if cNew.codes != cRef.codes {
		t.Fatalf("freqs %v: codes differ", *f)
	}

	cNew.precomputeHuffmanHeader()
	cRef.refPrecomputeHuffmanHeader()
	pn, pr := &cNew.o.precode, &cRef.o.precode
	if cNew.codes != cRef.codes || pn.freqs != pr.freqs || pn.codewords != pr.codewords || pn.lens != pr.lens ||
		pn.numLitlenSyms != pr.numLitlenSyms || pn.numOffsetSyms != pr.numOffsetSyms ||
		pn.numExplicitLens != pr.numExplicitLens || pn.numItems != pr.numItems ||
		!slices.Equal(pn.items[:pn.numItems], pr.items[:pr.numItems]) {
		t.Fatalf("freqs %v: precomputed header differs:\n new %+v\n ref %+v", *f, *pn, *pr)
	}

	for _, static := range []bool{false, true} {
		codesNew, codesRef := &cNew.codes, &cRef.codes
		if static {
			codesNew, codesRef = &cNew.staticCodes, &cRef.staticCodes
		}
		cNew.computeFullLenCodewords(codesNew)
		cRef.refComputeFullLenCodewords(codesRef)
		if cNew.o.length != cRef.o.length {
			t.Fatalf("freqs %v static %v: full length codewords differ:\n new %v\n ref %v", *f, static,
				cNew.o.length, cRef.o.length)
		}
	}

	start, bitcount, final := r.IntN(20), uint(r.IntN(8)), r.IntN(2) == 0
	bitbuf := r.Uint64() & (1<<bitcount - 1)
	write := func(c *Compressor, out []byte, ref bool) outputBitstream {
		w := outputBitstream{bitbuf: bitbuf, bitcount: bitcount, next: start, out: out}
		w.setFastEnd()
		if ref {
			c.refWriteDynamicHeader(&w, final)
		} else {
			c.writeDynamicHeader(&w, final)
		}
		return w
	}
	// At most 17 + 19*3 bits, then 14 per item.
	need := write(cRef, make([]byte, start+(74+14*int(pr.numItems))/8+16), true).next
	outLen := need + r.IntN(10)
	garbage := make([]byte, outLen)
	for i := range garbage {
		garbage[i] = byte(r.Uint32())
	}
	outNew, outRef := slices.Clone(garbage), slices.Clone(garbage)
	wn, wr := write(cNew, outNew, false), write(cRef, outRef, true)
	if wn.next != wr.next || wn.bitcount != wr.bitcount || wn.bitbuf != wr.bitbuf ||
		!bytes.Equal(outNew, outRef) {
		t.Fatalf("freqs %v: header differs (start %d bitcount %d len %d):\n new %d %d %#x %x\n ref %d %d %#x %x",
			*f, start, bitcount, outLen, wn.next, wn.bitcount, wn.bitbuf, outNew[:wn.next],
			wr.next, wr.bitcount, wr.bitbuf, outRef[:wr.next])
	}
}

// TestHuffmanEquivHeader: checkHeaderEquiv on random block frequencies.
func TestHuffmanEquivHeader(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	cNew, cRef := mustCompressor(t, 6), mustCompressor(t, 6)
	for range equivN(t, 20000) {
		f := equivPair(r)
		checkHeaderEquiv(t, r, cNew, cRef, &f)
	}
}

// checkFlushBlockEquiv flushes a random block of n bytes (wsGen) with
// flushBlock and with the old version (refFlushBlock: the old cost
// computation, header and full length codewords) after start bytes and
// bitcount pending bits, into a buffer the block fits in with 0..9 bytes
// to spare, or (tooSmall) one byte too short for it, and compares all of
// the buffer (as the C differential tests do) and the bit writer state.
func checkFlushBlockEquiv(t testing.TB, r *rand.Rand, cNew, cRef *Compressor, n int, tooSmall bool) {
	t.Helper()
	block, toks := wsGen(r, n)
	final := r.IntN(2) == 0
	var seqs [2][]deflateSequence
	var codes [2]deflateCodes
	for k, c := range []*Compressor{cNew, cRef} {
		s := make([]deflateSequence, len(toks)+1)
		c.beginSequences(&s[0])
		i, pos := 0, 0
		for _, tk := range toks {
			if tk.length == 0 {
				c.chooseLiteral(uint32(block[pos]), &s[i])
				pos++
			} else {
				i = c.chooseMatch(tk.length, tk.offset, s, i)
				pos += int(tk.length)
			}
		}
		seqs[k] = s[:i+1]
		c.freqs.litlen[deflateEndOfBlock]++
		deflateMakeHuffmanCodes(&c.freqs, &c.codes)
		codes[k] = c.codes
	}
	start, bitcount := r.IntN(20), uint(r.IntN(8))
	bitbuf := r.Uint64() & (1<<bitcount - 1)
	flush := func(c *Compressor, out []byte, ref bool) outputBitstream {
		os := outputBitstream{bitbuf: bitbuf, bitcount: bitcount, next: start, out: out}
		// (The header precomputation leaves a copy of the offset lengths
		// in c.codes.lens, as in C: each flush starts from the built codes.)
		if ref {
			c.codes = codes[1]
			c.refFlushBlock(&os, block, seqs[1], final)
		} else {
			c.codes = codes[0]
			c.flushBlock(&os, block, seqs[0], final)
		}
		return os
	}
	big := flush(cRef, make([]byte, start+2*n+1024), true)
	if big.overflow {
		t.Fatalf("overflow with a big buffer")
	}
	outLen := big.next + int((big.bitcount+7)/8) + r.IntN(10)
	if tooSmall {
		outLen = big.next + int((big.bitcount+7)/8) - 1
	}
	garbage := make([]byte, outLen)
	for i := range garbage {
		garbage[i] = byte(r.Uint32())
	}
	outNew, outRef := slices.Clone(garbage), slices.Clone(garbage)
	wn, wr := flush(cNew, outNew, false), flush(cRef, outRef, true)
	if wn.next != wr.next || wn.bitcount != wr.bitcount || wn.bitbuf != wr.bitbuf || wn.overflow != wr.overflow ||
		!bytes.Equal(outNew, outRef) {
		t.Fatalf("block %d bytes (start %d bitcount %d len %d): flush differs:\n new %d %d %#x %v\n ref %d %d %#x %v",
			n, start, bitcount, outLen, wn.next, wn.bitcount, wn.bitbuf, wn.overflow,
			wr.next, wr.bitcount, wr.bitbuf, wr.overflow)
	}
}

// TestHuffmanEquivFlushBlock: checkFlushBlockEquiv on random blocks of
// 1..4096 bytes (dynamic, static and uncompressed blocks are all chosen) and
// some up to MAX_BLOCK_LENGTH.
func TestHuffmanEquivFlushBlock(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	cNew, cRef := mustCompressor(t, 6), mustCompressor(t, 6)
	n := equivN(t, 4000)
	for i := range n {
		size := 1 + r.IntN([]int{64, 512, 4096}[r.IntN(3)])
		if i%200 == 199 {
			size = 1 + r.IntN(maxBlockLength)
		}
		checkFlushBlockEquiv(t, r, cNew, cRef, size, i%7 == 0)
	}
}
