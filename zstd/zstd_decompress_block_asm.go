//go:build (amd64 || arm64) && !appengine && !noasm && !purego && gc

// The Go side of the sequence fast loop's and the sequence-table
// builder's assembly, shared by amd64 and arm64.

package zstd

import "github.com/vahid-sohrabloo/fastcompress/internal/fse"

// seqAsmArgs is the state decodeExecSeqsAsm reads and advances
// (zstd_decompress_block_{amd64,arm64}.s read it at fixed offsets, checked by
// TestSeqAsmArgsLayout). ptr, op, oendW, litPtr, litEnd and prefixStart are
// offsets into src, out and lits, not pointers: the loop adds the bases on
// entry and subtracts them before returning, so the Go side never handles a
// pointer past the end of a buffer.
type seqAsmArgs struct {
	bitContainer uint64      // 0
	bitsConsumed uint64      // 8
	ptr          int         // 16: offset into src
	src          *byte       // 24
	stateLL      int         // 32
	stateML      int         // 40
	stateOf      int         // 48
	tableLL      *seqSymbol  // 56: C's dt + 1
	tableML      *seqSymbol  // 64
	tableOf      *seqSymbol  // 72
	rep          [repNum]int // 80: prevOffset
	out          *byte       // 104
	op           int         // 112
	oendW        int         // 120: oend - WILDCOPY_OVERLENGTH
	lits         *byte       // 128
	litPtr       int         // 136
	litEnd       int         // 144
	prefixStart  int         // 152
	nbSeq        int         // 160
	litLength    int         // 168: the pending sequence
	matchLength  int         // 176
	offset       int         // 184
	pending      int         // 192: 1 when the loop stopped on a sequence it decoded but did not execute
	ext          *byte       // 200: the extDict (&extDict[0]; nil when empty)
	extLen       int         // 208: len(extDict)
}

// sequencesFast runs the assembly fast loop while f.nbSeq > 1, executing
// with execSequence each sequence the loop decodes but hands back (one that
// takes execSequenceEnd, or the extDict path when the loop does not take
// it: always on arm64, see seqAsmExtDict). It does nothing when the
// assembly is off, or when f fails the loop's preconditions (asmOK).
func sequencesFast(st *seqState, f *seqFast, extDict []byte) dErr {
	if !useSeqDecAsm || !f.asmOK() {
		return 0
	}
	for f.nbSeq > 1 {
		sequence, pending := f.runAsm(st, extDict)
		if !pending {
			break
		}
		oneSeqSize, e := execSequence(f.out, f.op, f.oend, sequence, f.lits, &f.litPtr, f.litEnd, f.prefixStart, extDict)
		if e != 0 {
			return e
		}
		f.op += oneSeqSize
		f.nbSeq--
	}
	return 0
}

// sequencesFastSplit is sequencesFast for the first loop of
// decompressSequencesBodySplitLitBuffer (f.split, literals in f.out up to
// f.litEnd = dctx->litBufferEnd): it executes each handed-back sequence
// with execSequenceSplitLitBuffer, except the one whose literals cross
// f.litEnd, which it returns decoded but not executed, with brk true (C's
// break to the litExtraBuffer switch). Like sequencesFast, it does nothing
// when the assembly is off or f fails asmOK.
func sequencesFastSplit(st *seqState, f *seqFast, extDict []byte) (sequence seq, brk bool, e dErr) {
	if !useSeqDecAsm || !f.asmOK() {
		return seq{}, false, 0
	}
	for f.nbSeq > 1 {
		sequence, pending := f.runAsm(st, extDict)
		if !pending {
			break
		}
		if f.litPtr+sequence.litLength > f.litEnd {
			return sequence, true, 0
		}
		oneSeqSize, e := execSequenceSplitLitBuffer(f.out, f.op, f.oend, f.litPtr+sequence.litLength-wildcopyOverlength,
			sequence, &f.litPtr, f.litEnd, f.prefixStart, extDict)
		if e != 0 {
			return seq{}, false, e
		}
		f.op += oneSeqSize
		f.nbSeq--
	}
	return seq{}, false, 0
}

// asmOK reports whether f meets the preconditions the loops' BOUNDS rely
// on (zstd_decompress_block_{amd64,arm64}.s, both entries): out holds oend, lits
// holds WILDCOPY_OVERLENGTH bytes past litEnd (every literal buffer
// placement that reaches decompressSequencesBody leaves them, see
// execSequence; so does the split layout, lits = out with litEnd =
// litBufferEnd = expectedWriteSize - WILDCOPY_OVERLENGTH),
// op <= oend, 0 <= litPtr <= litEnd and 0 <= prefixStart <= op. op only grows
// and every executed sequence keeps op <= oend and litPtr <= litEnd, so
// checking them once per block is enough.
func (f *seqFast) asmOK() bool {
	return len(f.out) != 0 && f.oend <= len(f.out) && f.litEnd+wildcopyOverlength <= len(f.lits) &&
		f.op <= f.oend && 0 <= f.litPtr && f.litPtr <= f.litEnd && 0 <= f.prefixStart && f.prefixStart <= f.op
}

// runAsm runs the assembly loops once from st and f (decodeExecSeqsSplitAsm
// with f.split, else decodeExecSeqsAsm and then, near the bitstream's start,
// decodeExecSeqsTailAsm), with the block's extDict, and
// stores the state it leaves back into them. It returns the sequence the
// loop stopped on, if any (pending). Preconditions: sequencesFast's, or
// sequencesFastSplit's.
func (f *seqFast) runAsm(st *seqState, extDict []byte) (seq, bool) {
	src, ptr, container, consumed := st.dStream.Raw()
	// Filled in place, and the repeat offsets one word at a time (here and
	// back): a 16-byte load of words just stored separately stalls the CPU,
	// which building the block elsewhere and copying it would also do.
	var a seqAsmArgs
	a.bitContainer = container
	a.bitsConsumed = uint64(consumed)
	a.ptr = ptr
	a.src = &src[0]
	a.stateLL = st.stateLL.state
	a.stateML = st.stateML.state
	a.stateOf = st.stateOffb.state
	a.tableLL = &st.stateLL.table[0]
	a.tableML = &st.stateML.table[0]
	a.tableOf = &st.stateOffb.table[0]
	a.out = &f.out[0]
	a.op = f.op
	a.oendW = f.oend - wildcopyOverlength
	a.lits = &f.lits[0]
	a.litPtr = f.litPtr
	a.litEnd = f.litEnd
	a.prefixStart = f.prefixStart
	a.nbSeq = f.nbSeq
	a.extLen = len(extDict)
	a.rep[0], a.rep[1], a.rep[2] = st.prevOffset[0], st.prevOffset[1], st.prevOffset[2]
	if len(extDict) > 0 {
		a.ext = &extDict[0]
	}
	if f.split {
		decodeExecSeqsSplitAsm(&a)
	} else {
		if a.ptr >= 16 {
			decodeExecSeqsAsm(&a)
		}
		// The tail loop takes what is left within 16 bytes of the
		// bitstream's start. It reloads 8 bytes, so it needs that many.
		if a.pending == 0 && a.nbSeq > 1 && a.ptr < 16 && len(src) >= 8 {
			decodeExecSeqsTailAsm(&a)
		}
	}
	st.dStream.SetRaw(src, a.ptr, a.bitContainer, uint32(a.bitsConsumed))
	st.stateLL.state, st.stateML.state, st.stateOffb.state = a.stateLL, a.stateML, a.stateOf
	st.prevOffset[0], st.prevOffset[1], st.prevOffset[2] = a.rep[0], a.rep[1], a.rep[2]
	f.op, f.litPtr, f.nbSeq = a.op, a.litPtr, a.nbSeq
	return seq{litLength: a.litLength, matchLength: a.matchLength, offset: a.offset}, a.pending != 0
}

// buildFSETableFast builds the table with buildFSETableAsm, and reports
// whether it did. It does nothing when the assembly is off or the
// arguments break its preconditions: fse.MinTableLog <= tableLog <=
// maxFSELog, 1 <= maxSV1 <= maxSeq+1, and norm, baseValue and nbAdd with
// maxSV1 entries, dt with 1+(1<<tableLog) cells.
func buildFSETableFast(dt []seqSymbol, norm []int16, maxSV1 uint, baseValue []uint32, nbAdd []uint8, tableLog uint, wksp *buildFSETableWksp) bool {
	if !useFSETableAsm || tableLog < fse.MinTableLog || tableLog > maxFSELog || maxSV1 == 0 || maxSV1 > maxSeq+1 ||
		uint(len(norm)) < maxSV1 || uint(len(baseValue)) < maxSV1 || uint(len(nbAdd)) < maxSV1 || uint(len(dt)) < 1+1<<tableLog {
		return false
	}
	return buildFSETableAsm(&dt[0], &norm[0], maxSV1, &baseValue[0], &nbAdd[0], tableLog, wksp)
}
