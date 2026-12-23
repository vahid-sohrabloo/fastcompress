// The body of f5LoopAsm and f6LoopAsm (compress_fast5_amd64.s), included
// after their TEXT line with F5SKIPLOG (skipLog), F5INSSTEP (insertStep)
// and F5ENDMAX (endMax) defined, and F5DEEP for level 6.

	MOVQ short+0(FP), R9
	MOVQ long+8(FP), DI
	MOVQ in_base+32(FP), R12
	MOVQ in_len+40(FP), R14
	ADDQ R12, R14
	MOVQ st+56(FP), AX
	MOVQ ST_S(AX), BX
	ADDQ R12, BX
	MOVQ ST_EMIT(AX), R8
	ADDQ R12, R8
	MOVQ seqs+24(FP), CX
	MOVQ ST_SEQ(AX), DX
	LEAQ (CX)(DX*8), DX
	MOVQ DX, seqp-32(SP)
	ADDQ $(8192*8), CX
	MOVQ CX, seqend-16(SP)
	MOVQ ST_SLIMIT(AX), CX
	ADDQ R12, CX
	MOVQ CX, slimit-8(SP)
	MOVL ST_BASE(AX), R13
	MOVQ ST_BEGIN(AX), CX
	ADDQ R12, CX
	MOVQ CX, begin-24(SP)
	CMPQ ST_MODE(AX), $0
	JNE  aftermatch

search:
	// The buckets of s, and the update of both.
	MOVQ (BX), SI             // cv
	MOVQ SI, CX
	F5HASHL(CX)
	MOVQ BX, R15
	SUBQ R12, R15
	ADDL R13, R15             // base + s
	MOVL (DI)(CX*8), AX       // lb[0]
	MOVL 4(DI)(CX*8), R10     // lb[1]
	MOVL R15, (DI)(CX*8)
	MOVL AX, 4(DI)(CX*8)
	MOVQ SI, CX
	F5HASHS(CX)
	MOVL (R9)(CX*4), DX       // sc
	MOVL R15, (R9)(CX*4)
	CALL f5Cand<>(SB)         // lb[0]
	TESTQ R15, R15
	JZ    tryshort            // lb[0] not valid: lb[1] is not tried
	TESTL CX, CX
	JZ    try1
	// lb[0] matches: the longer with lb[1] (lb[0] on a tie).
	MOVQ  R15, DX
	MOVL  R10, AX
	MOVL  CX, R10
	CALL  f5Cand<>(SB)        // lb[1]
	CMPL  CX, R10
	JLS   found
	MOVL  CX, R10
	MOVQ  R15, DX
	JMP   found

try1:
	MOVL  R10, AX
	CALL  f5Cand<>(SB)        // lb[1]
	TESTL CX, CX
	JZ    tryshort
	MOVL  CX, R10
	MOVQ  R15, DX
	JMP   found

tryshort:
	MOVL  DX, AX
	CALL  f5Cand<>(SB)        // sc
	TESTL CX, CX
	JNZ   foundshort
	// s += 1 + (s-nextEmit)>>skipLog
	MOVQ BX, AX
	SUBQ R8, AX
	SHRQ $F5SKIPLOG, AX
	LEAQ 1(BX)(AX*1), BX
	CMPQ BX, slimit-8(SP)
	JHI  segdone              // s > sLimit
	JMP  search

foundshort:
	MOVL CX, R10
	MOVQ R15, DX
#ifndef F5DEEP
	JMP lazy

found:
	// A match in the long table at level 5: no lazy step.
	JMP endcheck
#else

found:
#endif

lazy:
	// The next position: a longer match there wins (l < f5LazyMax).
	CMPL R10, $8
	JAE  endcheck
	INCQ BX                   // s1
	MOVQ (BX), SI             // cv1
	MOVQ SI, CX
	F5HASHL(CX)
	MOVQ BX, R15
	SUBQ R12, R15
	ADDL R13, R15             // base + s1
	MOVL (DI)(CX*8), AX       // b[0]
#ifdef F5DEEP
	MOVL 4(DI)(CX*8), R11
	MOVL R11, lb1-40(SP)      // b[1]
#endif
	MOVL R15, (DI)(CX*8)
	MOVL AX, 4(DI)(CX*8)
	CALL f5Cand<>(SB)         // b[0]
	TESTQ R15, R15
	JZ    lazyshort           // b[0] not valid: b[1] is not tried
	CMPL  CX, R10
	JLS   lazy1
	MOVL  CX, R10
	MOVQ  R15, DX
#ifdef F5DEEP
	MOVL lb1-40(SP), AX
	CALL f5Cand<>(SB)         // b[1]
	CMPL CX, R10
	JLS  endcheck             // s = s1
	MOVL CX, R10
	MOVQ R15, DX
#endif
	JMP endcheck              // s = s1

lazy1:
#ifdef F5DEEP
	MOVL lb1-40(SP), AX
	CALL f5Cand<>(SB)         // b[1]
	CMPL CX, R10
	JLS  lazyshort
	MOVL CX, R10
	MOVQ R15, DX
	JMP  endcheck             // s = s1
#endif

lazyshort:
	// s == s1 not taken: the short table.
	MOVQ SI, CX
	F5HASHS(CX)
	MOVQ BX, R15
	SUBQ R12, R15
	ADDL R13, R15             // base + s1
	MOVL (R9)(CX*4), AX
	MOVL R15, (R9)(CX*4)
	CALL f5Cand<>(SB)
	CMPL CX, R10
	JLS  lazylost
	MOVL CX, R10
	MOVQ R15, DX
	JMP  endcheck             // s = s1

lazylost:
	DECQ BX                   // s

endcheck:
	// The end of the match e = s + l (l < endMax, e <= sLimit): a longer
	// one 2 bytes later, from the entries of the long bucket of e moved
	// back by l0 - 2.
	CMPL R10, $F5ENDMAX
	JAE  back
	LEAQ (BX)(R10*1), R11     // &in[e]
	CMPQ R11, slimit-8(SP)
	JHI  back
	MOVQ (R11), CX
	F5HASHL(CX)
	MOVL (DI)(CX*8), AX       // b[0]
	MOVL 4(DI)(CX*8), CX
	MOVL CX, lb1-40(SP)       // b[1]
	SUBQ R12, R11
	MOVQ R11, e-48(SP)
	MOVQ R10, l0-56(SP)
	SUBL R13, AX              // r
	SUBQ AX, R11
	DECQ R11
	CMPQ R11, $0x8000
	JAE  back                 // !fsValid(e, r)
	LEAQ -2(R10), CX          // l0 - 2
	CMPQ AX, CX
	JLT  back                 // r < l0 - 2
	SUBQ CX, AX               // t2
	ADDL R13, AX              // (as a table entry)
	ADDQ $2, BX               // s2
	MOVQ (BX), SI             // cv2
	CALL f5Cand<>(SB)         // (valid: s2 - t2 = e - r)
	CMPL CX, R10
	JLS  endcheck1
	MOVL CX, R10
	MOVQ R15, DX

endcheck1:
	MOVL lb1-40(SP), AX
	SUBL R13, AX              // r
	MOVQ e-48(SP), CX
	SUBQ AX, CX
	DECQ CX
	CMPQ CX, $0x8000
	JAE  endcheck2            // !fsValid(e, r)
	MOVQ l0-56(SP), CX
	SUBQ $2, CX               // l0 - 2
	CMPQ AX, CX
	JLT  endcheck2            // r < l0 - 2
	SUBQ CX, AX               // t2
	ADDL R13, AX
	CALL f5Cand<>(SB)
	CMPL CX, R10
	JLS  endcheck2
	MOVL CX, R10
	MOVQ R15, DX

endcheck2:
	CMPQ R10, l0-56(SP)
	JNE  back                 // s = s2
	SUBQ $2, BX

back:
	// Backwards over the literals not output yet.
	MOVL R10, SI              // l

back1:
	CMPQ    DX, R12
	JEQ     backdone          // t == 0
	CMPQ    BX, R8
	JLS     backdone          // s <= nextEmit
	CMPL    SI, $258
	JAE     backdone
	MOVBLZX -1(DX), AX
	CMPB    AX, -1(BX)
	JNE     backdone
	DECQ    DX
	DECQ    BX
	INCL    SI
	JMP     back1

backdone:
	// The sequence: literal run s - nextEmit, length l, offset s - t.
	MOVQ seqp-32(SP), R10
	MOVQ BX, AX
	SUBQ DX, AX               // offset
	MOVQ freqs+16(FP), DX
	MOVQ BX, R11
	SUBQ R8, R11              // literal run
	MOVL SI, R15
	SHLL $23, R15
	ORL  R11, R15
	MOVL R15, (R10)
	MOVW AX, 4(R10)
	// deflateGetOffsetSlot(offset)
	MOVL    $256, CX
	SUBL    AX, CX
	SHRL    $29, CX           // n
	LEAL    -1(AX), R15
	SHRL    CX, R15
	LEAQ    ·deflateOffsetSlot(SB), R11
	MOVBLZX (R11)(R15*1), R15
	LEAL    (R15)(CX*2), R15  // offsetSlot
	MOVW    R15, 6(R10)
	ADDQ    $8, R10
	MOVL    $0, (R10)         // seqs[seq].litrunlenAndLength = 0
	MOVQ    R10, seqp-32(SP)
	MOVQ    st+56(FP), AX
	ADDQ    SI, ST_MATCHED(AX)
	INCL    FREQ_OFF(DX)(R15*4)
	LEAQ    ·deflateLengthSlot(SB), R11
	MOVBLZX (R11)(SI*1), R11
	INCL    FREQ_LEN(DX)(R11*4)

litloop:
	// The literals [nextEmit, s).
	CMPQ    R8, BX
	JAE     litdone
	MOVBLZX (R8), AX
	INCL    (DX)(AX*4)
	INCQ    R8
	JMP     litloop

litdone:
	MOVQ BX, begin-24(SP)     // begin = s
	ADDQ SI, BX               // s += l
	MOVQ BX, R8               // nextEmit = s
	CMPQ R10, seqend-16(SP)
	JB   aftermatch
	CMPQ BX, R14
	JB   storefull            // seq >= fastSeqStoreLength && s < len(in)

aftermatch:
	CMPQ BX, slimit-8(SP)
	JHI  segdone              // s > sLimit
	// Insert one of each insertStep positions the match covers, from its
	// second, into the long table and the next one into the short table:
	// for i := begin + 1; i < s-2; i += insertStep.
	MOVQ begin-24(SP), DX
	INCQ DX                   // &in[i]
	LEAQ -2(BX), SI           // &in[s-2]
	MOVQ DX, CX
	SUBQ R12, CX
	ADDL R13, CX              // base + i

insloop:
	CMPQ DX, SI
	JAE  insdone
	MOVQ (DX), AX
	MOVQ AX, R11
	F5HASHL(AX)
	MOVL (DI)(AX*8), R15
	MOVL R15, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	SHRQ $8, R11
	F5HASHS(R11)
	LEAL 1(CX), R15
	MOVL R15, (R9)(R11*4)
	ADDQ $F5INSSTEP, DX
	ADDL $F5INSSTEP, CX
	JMP  insloop

insdone:
	// Then s-1 into both, and search from s.
	MOVQ -1(BX), AX
	MOVQ AX, R11
	F5HASHL(AX)
	MOVQ BX, CX
	SUBQ R12, CX
	LEAL -1(R13)(CX*1), CX    // base + s - 1
	MOVL (DI)(AX*8), R15
	MOVL R15, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	F5HASHS(R11)
	MOVL CX, (R9)(R11*4)
	JMP  search

storefull:
	MOVQ $1, CX
	JMP  ret

segdone:
	XORL CX, CX

ret:
	MOVQ st+56(FP), AX
	MOVQ CX, ST_RET(AX)
	MOVQ begin-24(SP), CX
	SUBQ R12, CX
	MOVQ CX, ST_BEGIN(AX)
	SUBQ R12, BX
	MOVQ BX, ST_S(AX)
	SUBQ R12, R8
	MOVQ R8, ST_EMIT(AX)
	MOVQ seqp-32(SP), R10
	SUBQ seqs+24(FP), R10
	SHRQ $3, R10
	MOVQ R10, ST_SEQ(AX)
	RET
