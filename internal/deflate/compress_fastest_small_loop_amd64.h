// The body of fsLoopAsm, fsLoop6Asm and f2LoopAsm
// (compress_fastest_small_amd64.s), included once per search: FSHASH(r) sets
// r to the table index of the low bytes of r (4 or 6 of them), FSSKIPLOG is
// the shift of the skip after a miss, and FS_L2 selects the insertions of
// deflateCompressFast2 after a match (begin-32(SP) is then &in[begin], the
// start of the last match).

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
#ifdef FS_L2
	MOVQ ST_BEGIN(AX), CX
	ADDQ R12, CX
	MOVQ CX, begin-32(SP)
#endif
	CMPQ ST_MODE(AX), $0
	JNE  aftermatch
	MOVQ (BX), SI             // cv

search:
	// The probe at s.
	MOVQ SI, AX
	FSHASH(AX)
	MOVQ BX, CX
	SUBQ R12, CX              // s
	MOVL (DI)(AX*4), DX
	LEAL (R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)      // tbl[h] = base + s
	SUBL R13, DX              // rel (zero-extended)
	MOVQ CX, R11
	SUBQ DX, R11
	DECQ R11
	CMPQ R11, $0x8000
	JAE  miss1                // !fsValid(s, rel)
	CMPL (R12)(DX*1), SI
	JNE  miss1
	JMP  found

miss1:
	// The probe at s+1.
	MOVQ SI, AX
	SHRQ $8, AX
	FSHASH(AX)
	INCQ CX                   // s1
	MOVL (DI)(AX*4), DX
	LEAL (R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)
	SUBL R13, DX
	MOVQ CX, R11
	SUBQ DX, R11
	DECQ R11
	CMPQ R11, $0x8000
	JAE  miss2
	MOVQ SI, R11
	SHRQ $8, R11
	CMPL (R12)(DX*1), R11
	JNE  miss2
	INCQ BX                   // s = s1
	JMP  found

miss2:
	// s += 2 + (s-nextEmit)>>FSSKIPLOG
	MOVQ BX, AX
	SUBQ R8, AX
	SHRQ $FSSKIPLOG, AX
	LEAQ 2(BX)(AX*1), BX
	CMPQ BX, slimit-8(SP)
	JHI  segdone              // s > sLimit
	MOVQ (BX), SI
	JMP  search

found:
	// A match of 4 bytes at s (BX) and t (DX, a position).
	LEAQ (R12)(DX*1), DX      // &in[t]
	MOVQ R14, R11
	SUBQ BX, R11
	CMPQ R11, $258
	JLE  maxok
	MOVL $258, R11            // maxLen = min(258, len(in)-s)

maxok:
	MOVQ   4(DX), AX
	XORQ   4(BX), AX
	JZ     ext12
	TZCNTQ AX, AX
	SHRL   $3, AX
	LEAL   4(AX), SI          // l
	JMP    back

ext12:
	// lzExtend(in, s, t, 12, maxLen)
	MOVL $12, SI
	LEAQ -32(R11), AX
	CMPQ SI, AX
	JG   extw                 // end - n < 4 words
	MOVQ 12(DX), AX
	XORQ 12(BX), AX
	JNZ  extd0
	MOVQ 20(DX), AX
	XORQ 20(BX), AX
	JNZ  extd8
	MOVQ 28(DX), AX
	XORQ 28(BX), AX
	JNZ  extd16
	MOVQ 36(DX), AX
	XORQ 36(BX), AX
	JNZ  extd24
	MOVL $44, SI

extw:
	LEAQ 8(SI), AX
	CMPQ AX, R11
	JG   extb
	MOVQ (DX)(SI*1), AX
	XORQ (BX)(SI*1), AX
	JNZ  extd0
	ADDQ $8, SI
	JMP  extw

extb:
	CMPQ    SI, R11
	JGE     back
	MOVBLZX (DX)(SI*1), AX
	CMPB    AX, (BX)(SI*1)
	JNE     back
	INCQ    SI
	JMP     extb

extd24:
	ADDQ $8, SI

extd16:
	ADDQ $8, SI

extd8:
	ADDQ $8, SI

extd0:
	TZCNTQ AX, AX
	SHRQ   $3, AX
	ADDQ   AX, SI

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
	CMPL    ST_COUNT(AX), $0
	JEQ     nocount
	INCL    FREQ_OFF(R9)(R15*4)
	LEAQ    ·deflateLengthSlot(SB), R11
	MOVBLZX (R11)(SI*1), R11
	INCL    FREQ_LEN(R9)(R11*4)

litloop:
	// The literals [nextEmit, s).
	CMPQ    R8, BX
	JAE     nocount
	MOVBLZX (R8), AX
	INCL    (R9)(AX*4)
	INCQ    R8
	JMP     litloop

nocount:
#ifdef FS_L2
	MOVQ BX, begin-32(SP)     // begin = s
#endif
	ADDQ SI, BX               // s += l
	MOVQ BX, R8               // nextEmit = s
	CMPQ R10, seqend-16(SP)
	JB   aftermatch
	CMPQ BX, R14
	JB   storefull            // seq >= fastSeqStoreLength && s < len(in)

aftermatch:
	CMPQ BX, slimit-8(SP)
	JAE  segdone              // s >= sLimit
#ifdef FS_L2
	// Insert three of each seven positions the match covers, from its
	// third: for i := begin + 2; i < s-8; i += 7.
	MOVQ begin-32(SP), DX
	ADDQ $2, DX               // &in[i]
	LEAQ -8(BX), R15          // &in[s-8]
	MOVQ DX, CX
	SUBQ R12, CX
	ADDL R13, CX              // base + i

insloop:
	CMPQ DX, R15
	JAE  insdone
	MOVQ (DX), SI             // x
	MOVQ SI, AX
	FSHASH(AX)
	MOVL CX, (DI)(AX*4)
	SHRQ $16, SI
	FSHASH(SI)
	LEAL 2(CX), R11
	MOVL R11, (DI)(SI*4)
	MOVQ 4(DX), AX
	FSHASH(AX)
	LEAL 4(CX), R11
	MOVL R11, (DI)(AX*4)
	ADDQ $7, DX
	ADDL $7, CX
	JMP  insloop

insdone:
	// Insert s-2, and look for a match at s.
	MOVQ BX, CX
	SUBQ R12, CX              // s
	MOVQ -2(BX), SI           // x
	MOVQ SI, AX
	FSHASH(AX)
	LEAL -2(R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)
#else
	// Insert s-2 and s-1, and look for a match at s.
	MOVQ BX, CX
	SUBQ R12, CX              // s
	MOVQ -2(BX), SI           // x
	MOVQ SI, AX
	FSHASH(AX)
	LEAL -2(R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)
	MOVQ SI, AX
	SHRQ $8, AX
	FSHASH(AX)
	LEAL -1(R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)
#endif
	SHRQ $16, SI              // cv = x >> 16
	MOVQ SI, AX
	FSHASH(AX)
	MOVL (DI)(AX*4), DX
	LEAL (R13)(CX*1), R11
	MOVL R11, (DI)(AX*4)
	SUBL R13, DX
	MOVQ CX, R11
	SUBQ DX, R11
	DECQ R11
	CMPQ R11, $0x8000
	JAE  postmiss
	CMPL (R12)(DX*1), SI
	JEQ  found

postmiss:
	INCQ BX
	MOVQ (BX), SI
	JMP  search

storefull:
	MOVQ $1, CX
	JMP  ret

segdone:
	XORL CX, CX

ret:
	MOVQ st+48(FP), AX
	MOVQ CX, ST_RET(AX)
#ifdef FS_L2
	MOVQ begin-32(SP), CX
	SUBQ R12, CX
	MOVQ CX, ST_BEGIN(AX)
#endif
	SUBQ R12, BX
	MOVQ BX, ST_S(AX)
	SUBQ R12, R8
	MOVQ R8, ST_EMIT(AX)
	SUBQ seqs+16(FP), R10
	SHRQ $3, R10
	MOVQ R10, ST_SEQ(AX)
	RET
