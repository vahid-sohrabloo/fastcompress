// The body of decodeExecSeqsAsm and decodeExecSeqsSplitAsm
// (zstd_decompress_block_amd64.s, which has their BOUNDS and includes this
// in each TEXT symbol; labels are local to each symbol). With SEQ_SPLIT
// defined it adds ZSTD_execSequenceSplitLitBuffer's oMatchEnd > oend_w
// hand-back. Separate entries keep decodeExecSeqsAsm's loop exactly as it
// was: a run-time switch in the shared loop cost 1 to 2% on blocks that
// never split. With SEQ_TAIL defined (decodeExecSeqsTailAsm) the loop runs
// to the end of the bitstream, with reloads that stop at src[0]; the other
// entries stop at ptr < 16 and reload without that check. On entry AX is
// the argument a; the including TEXT supplies the pending and exit labels
// (SEQ_PENDING, SEQ_EXIT). No a+0(FP) here: go vet's asmdecl does not read
// #included files, so every FP reference stays in the .s, where it checks
// them.

	MOVQ ARGS_BC(AX), R8
	MOVQ ARGS_CONSUMED(AX), R9
	MOVQ ARGS_SRC(AX), CX
	MOVQ ARGS_PTR(AX), R10
	ADDQ CX, R10
#ifndef SEQ_TAIL
	LEAQ 16(CX), CX
#endif
	MOVQ CX, SRCLIMIT(SP)

	MOVQ ARGS_TLL(AX), CX
	MOVQ CX, TLL(SP)
	MOVQ ARGS_STLL(AX), DX
	MOVQ DX, STLL(SP)
	MOVQ (CX)(DX*8), R13
	MOVQ ARGS_TML(AX), CX
	MOVQ CX, TML(SP)
	MOVQ ARGS_STML(AX), DX
	MOVQ DX, STML(SP)
	MOVQ (CX)(DX*8), R14
	MOVQ ARGS_TOF(AX), CX
	MOVQ CX, TOF(SP)
	MOVQ ARGS_STOF(AX), DX
	MOVQ DX, STOF(SP)
	MOVQ (CX)(DX*8), R15

	MOVQ ARGS_REP+0(AX), BX
	MOVQ ARGS_REP+8(AX), CX
	MOVQ CX, REP1(SP)
	MOVQ ARGS_REP+16(AX), CX
	MOVQ CX, REP2(SP)

	MOVQ ARGS_OUT(AX), CX
	MOVQ ARGS_OP(AX), R11
	ADDQ CX, R11
	MOVQ ARGS_OENDW(AX), DX
	ADDQ CX, DX
	MOVQ DX, OENDW(SP)
	MOVQ ARGS_PREFIX(AX), DX
	ADDQ CX, DX
	MOVQ DX, PREFIX(SP)
	MOVQ ARGS_LITS(AX), CX
	MOVQ ARGS_LITPTR(AX), R12
	ADDQ CX, R12
	MOVQ ARGS_LITEND(AX), DX
	ADDQ CX, DX
	MOVQ DX, LITEND(SP)
	MOVQ ARGS_NBSEQ(AX), DX
	MOVQ DX, NBSEQ(SP)
	MOVQ ARGS_EXTLEN(AX), DX
	MOVQ DX, EXTLEN(SP)
	ADDQ ARGS_EXT(AX), DX
	MOVQ DX, EXTEND(SP)      // dictEnd (0 with no extDict: EXTLEN 0 is never used)
	MOVQ $0, ARGS_PENDING(AX)

loop:
	// for ; nbSeq > 1; nbSeq-- (the last sequence is Go's), while ptr >= 16
	// (not with SEQ_TAIL).
	CMPQ NBSEQ(SP), $1
	JLE  exit
#ifndef SEQ_TAIL
	CMPQ R10, SRCLIMIT(SP)
	JCS  exit
#endif

	// decodeSequence, from the three cells.
	MOVQ R13, SI
	SHRQ $32, SI         // litLength = llDInfo.baseValue
	MOVQ R14, DI
	SHRQ $32, DI         // matchLength = mlDInfo.baseValue
	BYTE_OF(R15, 16, CX) // ofBits
	CMPQ CX, $1
	JHI  ofLong
	JCS  ofRepeat

	// ofBits == 1: offset = ofBase + ll0 + ReadBitsFast(1).
	MOVQ R15, AX
	SHRQ $32, AX
	CMPQ AX, $1
	JNE  exit            // TABLE INVARIANT broken: nothing consumed yet
	SHLXQ R9, R8, AX
	SHRQ  $63, AX
	INCQ  R9
	XORL  DX, DX
	TESTQ SI, SI
	SETEQ DL             // ll0
	LEAQ  1(AX)(DX*1), DX
	CMPQ  DX, $2
	JEQ   ofRep2
	JHI   ofRep0Minus1
	// offset 1: temp = prevOffset[1].
	MOVQ REP1(SP), DX
	CMPQ DX, $1
	SBBQ $0, DX          // temp -= !temp
	MOVQ BX, REP1(SP)
	MOVQ DX, BX
	JMP  ofDone

ofRep2:
	// offset 2: temp = prevOffset[2].
	MOVQ REP2(SP), DX
	CMPQ DX, $1
	SBBQ $0, DX
	MOVQ REP1(SP), AX
	MOVQ AX, REP2(SP)
	MOVQ BX, REP1(SP)
	MOVQ DX, BX
	JMP  ofDone

ofRep0Minus1:
	// offset 3: temp = prevOffset[0] - 1.
	LEAQ -1(BX), DX
	CMPQ DX, $1
	SBBQ $0, DX
	MOVQ REP1(SP), AX
	MOVQ AX, REP2(SP)
	MOVQ BX, REP1(SP)
	MOVQ DX, BX
	JMP  ofDone

ofRepeat:
	// ofBits == 0: offset = prevOffset[ll0], and prevOffset[1] =
	// prevOffset[!ll0].
	MOVQ  BX, DX
	TESTQ SI, SI
	JNE   ofDone
	MOVQ  REP1(SP), DX
	MOVQ  BX, REP1(SP)
	MOVQ  DX, BX
	JMP   ofDone

ofLong:
	// ofBits > 1: offset = ofBase + ReadBitsFast(ofBits).
	READ_BITS_FAST(CX, AX, BP)
	MOVQ R15, DX
	SHRQ $32, DX
	ADDQ AX, DX
	MOVQ REP1(SP), AX
	MOVQ AX, REP2(SP)
	MOVQ BX, REP1(SP)
	MOVQ DX, BX

ofDone:
	BYTE_OF(R14, 16, CX)     // mlBits
	TESTQ   CX, CX
	JEQ     mlDone
	READ_BITS_FAST(CX, AX, BP)
	ADDQ    AX, DI

mlDone:
	// if totalBits >= STREAM_ACCUMULATOR_MIN_64 - (LLFSELog+MLFSELog+OffFSELog)
	BYTE_OF(R13, 16, AX)     // llBits
	BYTE_OF(R15, 16, BP)
	ADDQ    CX, BP
	ADDQ    AX, BP
	CMPQ    BP, $31
	JCS     reload1Done
#ifdef SEQ_TAIL
	RELOAD_TAIL(reload1Done, reload1Clamp)
#else
	RELOAD(reload1Done)
#endif

reload1Done:
	TESTQ AX, AX
	JEQ   llDone
	READ_BITS_FAST(AX, CX, BP)
	ADDQ  CX, SI

llDone:
	UPDATE_STATE(R13, TLL, STLL)
	UPDATE_STATE(R14, TML, STML)
	UPDATE_STATE(R15, TOF, STOF)
#ifdef SEQ_TAIL
	RELOAD_TAIL(reload2Done, reload2Clamp)
#else
	RELOAD(reload2Done)
#endif

reload2Done:
	// execSequence: hand back the sequences for its slow paths.
	LEAQ (R11)(SI*1), AX // oLitEnd
	LEAQ (R12)(SI*1), BP // iLitEnd
	CMPQ BP, LITEND(SP)
	JHI  pending
	LEAQ (AX)(DI*1), CX  // oMatchEnd
	CMPQ CX, OENDW(SP)
	JHI  pending
#ifdef SEQ_SPLIT
	// ZSTD_execSequenceSplitLitBuffer: oMatchEnd > oend_w, where the
	// caller passes oend_w = litPtr + litLength - WILDCOPY_OVERLENGTH.
	SUBQ $32, BP
	CMPQ CX, BP
	JHI  pending
#endif
	MOVQ CX, OMEND(SP)
	MOVQ AX, CX
	SUBQ PREFIX(SP), CX
	CMPQ DX, CX          // uint(offset) > uint(oLitEnd - prefixStart)
	JHI  extPath
	CMPQ DX, $16
	JCS  shortOffset

	// Copy literals: copy16, then wildcopy(op+16, litPtr+16, litLength-16).
	MOVOU (R12), X0
	MOVOU X0, (R11)
	CMPQ  SI, $16
	JLS   litDone
	MOVOU 16(R12), X0
	MOVOU X0, 16(R11)
	CMPQ  SI, $32
	JLS   litDone
	LEAQ  32(R11), CX
	LEAQ  32(R12), BP

litLoop:
	MOVOU (BP), X0
	MOVOU X0, (CX)
	MOVOU 16(BP), X0
	MOVOU X0, 16(CX)
	ADDQ  $32, CX
	ADDQ  $32, BP
	CMPQ  CX, AX
	JCS   litLoop

litDone:
	MOVQ AX, R11         // op = oLitEnd
	ADDQ SI, R12         // litPtr = iLitEnd

	// Copy match.
	MOVQ R11, AX
	SUBQ DX, AX          // match = oLitEnd - offset

matchWild:
	// offset >= WILDCOPY_VECLEN: wildcopy(op, match, matchLength, noOverlap).
	MOVOU (AX), X0
	MOVOU X0, (R11)
	CMPQ  DI, $16
	JLS   seqDone
	LEAQ  16(R11), CX
	ADDQ  $16, AX
	MOVQ  OMEND(SP), BP

matchLoop:
	MOVOU (AX), X0
	MOVOU X0, (CX)
	MOVOU 16(AX), X0
	MOVOU X0, 16(CX)
	ADDQ  $32, CX
	ADDQ  $32, AX
	CMPQ  CX, BP
	JCS   matchLoop
	JMP   seqDone

matchCopy:
	// Copy match (after the extDict part of a match).
	MOVQ R11, AX
	SUBQ DX, AX          // match = oLitEnd - offset
	CMPQ DX, $16
	JCC  matchWild

matchShort:
	// overlapCopy8(out, op, match, offset).
	CMPQ DX, $8
	JCC  matchCopy8
	MOVB (AX), CL        // offset < 8: four bytes one by one,
	MOVB CL, (R11)
	MOVB 1(AX), CL
	MOVB CL, 1(R11)
	MOVB 2(AX), CL
	MOVB CL, 2(R11)
	MOVB 3(AX), CL
	MOVB CL, 3(R11)
	MOVQ DX, CX
	SHLQ $3, CX
	MOVQ $0x0404040401020100, BP // dec32table
	SHRXQ CX, BP, BP
	MOVBQZX BP, BP
	ADDQ BP, AX          // match += dec32table[offset]
	MOVL (AX), BP        // ZSTD_copy4
	MOVL BP, 4(R11)
	MOVQ $0x0B0A090807080808, BP // dec64table
	SHRXQ CX, BP, BP
	MOVBQZX BP, BP
	SUBQ BP, AX          // match -= dec64table[offset]
	JMP  matchShortRest

shortOffset:
	// offset < 16. A load that follows a store it overlaps only in part
	// waits for that store to retire, which costs more than the rest of
	// the sequence on integer columns (litLength 1, matchLength 7, offset
	// 8: the match's copy8 reads the literal just stored and 7 bytes of
	// the previous match). So with 8 <= offset and litLength <= offset
	// (one copy16 of literals), the 8 bytes at match are loaded before the
	// literals are stored, and those among them that the literals' copy16
	// then overwrites (from byte offset - litLength on) are taken from
	// the literals: the value ZSTD_copy8 reads after the literals' store.
	CMPQ   DX, $8
	JCS    shortLit
	CMPQ   DX, SI
	JCS    shortLit
	MOVQ   AX, CX
	SUBQ   DX, CX        // match
	MOVQ   (CX), BP
	MOVOU  (R12), X0
	MOVOU  X0, (R11)
	MOVQ   AX, R11       // op = oLitEnd
	ADDQ   SI, R12       // litPtr = iLitEnd
	MOVQ   CX, AX
	SUBQ   SI, DX        // k = offset - litLength: bytes of the match below the literals
	SHLQ   $2, DX
	MOVQ   X0, CX        // the first 8 literal bytes stored
	SHLXQ  DX, CX, CX    // << 8k in two shifts of 4k < 64: zero when k >= 8
	SHLXQ  DX, CX, CX
	ADDQ   DX, DX
	BZHIQ  DX, BP, BP    // the first k bytes (all when k >= 8)
	ORQ    CX, BP
	MOVQ   BP, (R11)     // ZSTD_copy8
	JMP    matchShortRest

shortLit:
	// Copy literals as above, then the match with offset < 16.
	MOVOU (R12), X0
	MOVOU X0, (R11)
	CMPQ  SI, $16
	JLS   shortLitDone
	MOVOU 16(R12), X0
	MOVOU X0, 16(R11)
	CMPQ  SI, $32
	JLS   shortLitDone
	LEAQ  32(R11), CX
	LEAQ  32(R12), BP

shortLitLoop:
	MOVOU (BP), X0
	MOVOU X0, (CX)
	MOVOU 16(BP), X0
	MOVOU X0, 16(CX)
	ADDQ  $32, CX
	ADDQ  $32, BP
	CMPQ  CX, AX
	JCS   shortLitLoop

shortLitDone:
	MOVQ AX, R11         // op = oLitEnd
	ADDQ SI, R12         // litPtr = iLitEnd
	SUBQ DX, AX          // match = oLitEnd - offset
	JMP  matchShort

matchCopy8:
	MOVQ (AX), CX        // ZSTD_copy8
	MOVQ CX, (R11)

matchShortRest:
	// op += 8, match += 8; now op - match is in 8..15, so wildcopy(op,
	// match, matchLength-8, overlapSrcBeforeDst) is its COPY8 loop.
	ADDQ $8, AX
	LEAQ 8(R11), CX
	CMPQ DI, $8
	JLS  seqDone
	MOVQ OMEND(SP), BP

copy8Loop:
	MOVQ (AX), DX
	MOVQ DX, (CX)
	ADDQ $8, CX
	ADDQ $8, AX
	CMPQ CX, BP
	JCS  copy8Loop

seqDone:
	MOVQ OMEND(SP), R11      // op += sequenceLength
	DECQ NBSEQ(SP)
	JMP  loop

#ifdef SEQ_TAIL
reload1Clamp:
	RELOAD_CLAMP(reload1Done)

reload2Clamp:
	RELOAD_CLAMP(reload2Done)
#endif

extPath:
	// execSequence's "offset beyond prefix" branch: the match starts
	// d = offset - (oLitEnd - prefixStart) >= 1 bytes before prefixStart,
	// at match = dictEnd - d in the extDict. Handed back when d >
	// len(extDict) (C: corruption_detected; also every such offset with no
	// extDict), and when the extDict overlaps [op, oMatchEnd + 32), the
	// bytes the sequence may write: else the extDict reads give the same
	// bytes before or after any write, as C's order (literals, then
	// ZSTD_memmove) has them.
	MOVQ DX, BP
	SUBQ CX, BP          // d
	CMPQ BP, EXTLEN(SP)
	JHI  pending
	MOVQ EXTEND(SP), CX
	SUBQ BP, CX          // match
	MOVQ BP, EXTD(SP)
	MOVQ CX, EXTSRC(SP)
	CMPQ EXTEND(SP), R11
	JLS  extLits         // dictEnd <= op
	MOVQ OMEND(SP), BP
	ADDQ $32, BP
	CMPQ CX, BP
	JCS  pending         // match < oMatchEnd + 32

extLits:
	// The literals, as at the copy above.
	MOVOU (R12), X0
	MOVOU X0, (R11)
	CMPQ  SI, $16
	JLS   extLitDone
	MOVOU 16(R12), X0
	MOVOU X0, 16(R11)
	CMPQ  SI, $32
	JLS   extLitDone
	LEAQ  32(R11), CX
	LEAQ  32(R12), BP

extLitLoop:
	MOVOU (BP), X0
	MOVOU X0, (CX)
	MOVOU 16(BP), X0
	MOVOU X0, 16(CX)
	ADDQ  $32, CX
	ADDQ  $32, BP
	CMPQ  CX, AX
	JCS   extLitLoop

extLitDone:
	MOVQ AX, R11         // op = oLitEnd
	ADDQ SI, R12         // litPtr = iLitEnd

	// ZSTD_memmove(op, match, n), n = min(d, matchLength) >= 1 (matchLength
	// >= MINMATCH): exactly n bytes read and written (no overlap, see
	// above), in 16-byte steps and a last step that ends at n, or for n <
	// 16 two overlapping 8-, 4- or 1-byte steps (and a middle byte for 3).
	MOVQ    DX, EXTOFF(SP)
	MOVQ    EXTSRC(SP), CX
	MOVQ    EXTD(SP), SI
	CMPQ    DI, SI
	CMOVQCS DI, SI       // n
	MOVQ    R11, AX
	CMPQ    SI, $16
	JCS     extShort

extLoop:
	MOVOU (CX), X0
	MOVOU X0, (AX)
	ADDQ  $16, CX
	ADDQ  $16, AX
	SUBQ  $16, SI
	CMPQ  SI, $16
	JCC   extLoop
	TESTQ SI, SI
	JEQ   extCopied
	MOVOU -16(CX)(SI*1), X0
	MOVOU X0, -16(AX)(SI*1)
	JMP   extCopied

extShort:
	CMPQ SI, $8
	JCS  extShort4
	MOVQ (CX), DX
	MOVQ DX, (AX)
	MOVQ -8(CX)(SI*1), DX
	MOVQ DX, -8(AX)(SI*1)
	JMP  extCopied

extShort4:
	CMPQ SI, $4
	JCS  extShort1
	MOVL (CX), DX
	MOVL DX, (AX)
	MOVL -4(CX)(SI*1), DX
	MOVL DX, -4(AX)(SI*1)
	JMP  extCopied

extShort1:
	MOVB (CX), DX
	MOVB DX, (AX)
	MOVB -1(CX)(SI*1), DX
	MOVB DX, -1(AX)(SI*1)
	CMPQ SI, $3
	JCS  extCopied
	MOVB 1(CX), DX
	MOVB DX, 1(AX)

extCopied:
	MOVQ EXTOFF(SP), DX
	MOVQ EXTD(SP), CX
	CMPQ DI, CX
	JLS  seqDone         // matchLength <= d: the match was all in the extDict
	// C: span extDict & currentPrefixSegment: op += d, matchLength -= d,
	// match = prefixStart, which is op - offset: the copy above goes on.
	ADDQ CX, R11
	SUBQ CX, DI
	JMP  matchCopy

