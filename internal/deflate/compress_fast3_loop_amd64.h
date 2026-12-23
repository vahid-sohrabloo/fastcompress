// The body of f3LoopAsm and f4LoopAsm (compress_fast3_amd64.s), included
// once per search: F3LHASH(r) sets r to the table index of the low bytes of
// r (6 or 5 of them), F3LSKIPLOG is the shift of the skip after a miss, and
// F3L_LAZY selects the lazy step of deflateCompressFast4 (lazyt-32(SP) and
// lazyl-40(SP) then hold the match at s while s+1 is probed).

	MOVQ tbl+0(FP), DI
	MOVQ freqs+8(FP), R9
	MOVQ seqs+16(FP), R10
	MOVQ in_base+24(FP), R12
	MOVQ in_len+32(FP), R14
	ADDQ R12, R14
	MOVQ st+48(FP), AX
	MOVQ ST_S(AX), BX
	ADDQ R12, BX
	MOVQ ST_EMIT(AX), R8
	ADDQ R12, R8
	MOVQ ST_SEQ(AX), CX
	LEAQ (R10)(CX*8), R10
	MOVQ seqs+16(FP), CX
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
	// The probes at s and at s+1.
	F3LPROBE
	TESTL R15, R15
	JNZ   match
	INCQ  BX
	F3LPROBE
	TESTL R15, R15
	JNZ   match               // s = s1
	DECQ  BX
	// s += 2 + (s-nextEmit)>>F3LSKIPLOG
	MOVQ BX, AX
	SUBQ R8, AX
	SHRQ $F3LSKIPLOG, AX
	LEAQ 2(BX)(AX*1), BX
	CMPQ BX, slimit-8(SP)
	JHI  segdone              // s > sLimit
	JMP  search

match:
#ifdef F3L_LAZY
	// Lazy matching: if l < f4LazyMax and s < sLimit, a longer match at
	// s+1 wins.
	CMPL R15, $32
	JAE  lazydone
	CMPQ BX, slimit-8(SP)
	JAE  lazydone
	MOVQ DX, lazyt-32(SP)
	MOVL R15, lazyl-40(SP)
	INCQ BX
	F3LPROBE
	CMPL R15, lazyl-40(SP)
	JA   lazydone             // s = s+1, the match there
	DECQ BX
	MOVQ lazyt-32(SP), DX
	MOVL lazyl-40(SP), R15

lazydone:
#endif
	MOVL R15, SI              // l

back:
	// Backwards over the literals not output yet.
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
	JMP     back

backdone:
	// The sequence: literal run s - nextEmit, length l, offset s - t.
	MOVQ BX, AX
	SUBQ DX, AX               // offset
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
	MOVQ    st+48(FP), AX
	ADDQ    SI, ST_MATCHED(AX)
	INCL    FREQ_OFF(R9)(R15*4)
	LEAQ    ·deflateLengthSlot(SB), R11
	MOVBLZX (R11)(SI*1), R11
	INCL    FREQ_LEN(R9)(R11*4)

litloop:
	// The literals [nextEmit, s).
	CMPQ    R8, BX
	JAE     litdone
	MOVBLZX (R8), AX
	INCL    (R9)(AX*4)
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
	JAE  segdone              // s >= sLimit
	// Insert one of each f3InsertStep (= f4InsertStep) positions the match covers, from its
	// third: for i := begin + 2; i < s-8; i += f3InsertStep.
	MOVQ begin-24(SP), DX
	ADDQ $2, DX               // &in[i]
	LEAQ -8(BX), R15          // &in[s-8]
	MOVQ DX, CX
	SUBQ R12, CX
	ADDL R13, CX              // base + i

insloop:
	CMPQ DX, R15
	JAE  insdone
	MOVQ (DX), AX
	F3LHASH(AX)
	MOVL (DI)(AX*8), R11
	MOVL R11, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	ADDQ $9, DX
	ADDL $9, CX
	JMP  insloop

insdone:
	// Insert s-2, and look for a match at s.
	MOVQ -2(BX), AX
	F3LHASH(AX)
	MOVQ BX, CX
	SUBQ R12, CX
	LEAL -2(R13)(CX*1), CX    // base + s - 2
	MOVL (DI)(AX*8), R11
	MOVL R11, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	F3LPROBE
	TESTL R15, R15
	JNZ   match
	INCQ  BX
	JMP   search

storefull:
	MOVQ $1, CX
	JMP  ret

segdone:
	XORL CX, CX

ret:
	MOVQ st+48(FP), AX
	MOVQ CX, ST_RET(AX)
	MOVQ begin-24(SP), CX
	SUBQ R12, CX
	MOVQ CX, ST_BEGIN(AX)
	SUBQ R12, BX
	MOVQ BX, ST_S(AX)
	SUBQ R12, R8
	MOVQ R8, ST_EMIT(AX)
	SUBQ seqs+16(FP), R10
	SHRQ $3, R10
	MOVQ R10, ST_SEQ(AX)
	RET
