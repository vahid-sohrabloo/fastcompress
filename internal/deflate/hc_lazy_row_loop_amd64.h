// The body of lazyRowLoopAsm (hc_matchfinder_amd64.s), included once for it
// and once, with HCBIAS defined and HCCUT the constant cutoff, for
// lazyRowLoopBiasAsm.

	MOVQ mf+8(FP), DI
	MOVQ freqs+16(FP), AX
	MOVQ AX, freqs-16(SP)
	MOVQ stats+24(FP), AX
	MOVQ AX, stats-24(SP)
	MOVQ in_base+32(FP), R9
	MOVQ in_len+40(FP), CX
	LEAQ (R9)(CX*1), DX
	MOVQ DX, inend-32(SP)
	MOVQ st+56(FP), AX
	MOVQ 0(AX), BX
	ADDQ R9, BX
	MOVQ 8(AX), R13
#ifdef HCBIAS
	MOVQ R13, CX
	NOTQ CX
	MOVQ CX, cutoff-128(SP)   // bias - 1 = -st.inCurBase - 1
#endif
	ADDQ R9, R13
	MOVQ 16(AX), CX
	ADDQ R9, CX
	MOVQ CX, blockbegin-56(SP)
	MOVQ 24(AX), CX
	ADDQ R9, CX
	MOVQ CX, blockend-40(SP)
	MOVQ 32(AX), CX
	ADDQ R9, CX
	MOVQ CX, recalc-64(SP)
	MOVQ pg+0(FP), DX
	LEAQ GSEQ_END(DX), CX
	MOVQ CX, seqend-48(SP)
	MOVL 48(AX), R11
	ANDL $0x7FFF, R11
	MOVL 52(AX), BP
	ANDL $0xFFFF, BP
	MOVL 56(AX), CX
	MOVL CX, minlen-76(SP)
	MOVL 60(AX), CX
	MOVL CX, maxlen-80(SP)
	MOVL 64(AX), CX
	MOVL CX, nicelen-84(SP)
	MOVL 68(AX), CX
	MOVL CX, depth-88(SP)
	MOVL 72(AX), CX
	MOVL CX, lazy2-92(SP)
	MOVQ 40(AX), R9
	LEAQ GSEQ_OFF(DX)(R9*8), R9

rstep:
	CMPQ BX, recalc-64(SP)
	JAE  rdone
	LADJUST(radj1)
	MOVL minlen-76(SP), R10
	DECL R10
	MOVL depth-88(SP), R12
	LRSEARCH(t1ns, t1sl, t1c4, t1l4, t1a4, t1hv, t1nb, t1l5, t1n5, t1a5, t1cd, t1e8, t1e1, t1d24, t1d16, t1d8, t1dd, t1ed, t1an, t1rl, t1ot)
	CMPL R10, minlen-76(SP)
	JB   rlit
	MOVQ BX, AX
	SUBQ R8, AX
	CMPL R10, $3
	JNE  rhave
	CMPQ AX, $8192
	JA   rlit

rhave:
	MOVL R10, curlen-96(SP)
	MOVQ AX, curoff-104(SP)
	INCQ BX

rhloop:
	MOVL curlen-96(SP), R10
	CMPL R10, nicelen-84(SP)
	JAE  rnice
	LADJUST(radj2)
	MOVL curlen-96(SP), R10
	DECL R10
	MOVL depth-88(SP), R12
	SHRL $1, R12
	LRSEARCH(t2ns, t2sl, t2c4, t2l4, t2a4, t2hv, t2nb, t2l5, t2n5, t2a5, t2cd, t2e8, t2e1, t2d24, t2d16, t2d8, t2dd, t2ed, t2an, t2rl, t2ot)
	MOVQ BX, AX
	SUBQ R8, AX
	INCQ BX
	LBETTER(2, rnot1)
	MOVL R10, curlen-96(SP)
	MOVQ AX, curoff-104(SP)
	LLIT(-2)
	JMP  rhloop

rnot1:
	CMPL lazy2-92(SP), $0
	JEQ  rnolazy2
	LADJUST(radj3)
	MOVL curlen-96(SP), R10
	DECL R10
	MOVL depth-88(SP), R12
	SHRL $2, R12
	LRSEARCH(t3ns, t3sl, t3c4, t3l4, t3a4, t3hv, t3nb, t3l5, t3n5, t3a5, t3cd, t3e8, t3e1, t3d24, t3d16, t3d8, t3dd, t3ed, t3an, t3rl, t3ot)
	MOVQ BX, AX
	SUBQ R8, AX
	INCQ BX
	LBETTER(6, rnot2)
	MOVL R10, curlen-96(SP)
	MOVQ AX, curoff-104(SP)
	LLIT(-3)
	LLIT(-2)
	JMP  rhloop

rnot2:
	MOVL curlen-96(SP), R10
	MOVQ curoff-104(SP), AX
	LMATCH
	CMPL R10, $3
	JBE  rend
	LEAL -3(R10), R12
	LRSKIP(rsk1, rrs1, rp11, rsl1, rns1, rdn1)
	JMP  rend

rnolazy2:
	MOVL curlen-96(SP), R10
	MOVQ curoff-104(SP), AX
	LMATCH
	LEAL -2(R10), R12
	LRSKIP(rsk2, rrs2, rp12, rsl2, rns2, rdn2)
	JMP  rend

rnice:
	MOVQ curoff-104(SP), AX
	LMATCH
	LEAL -1(R10), R12
	LRSKIP(rsk3, rrs3, rp13, rsl3, rns3, rdn3)
	JMP  rend

rlit:
	LLIT(0)
	INCQ BX

rend:
	CMPQ BX, blockend-40(SP)
	JAE  rdone
	CMPQ R9, seqend-48(SP)
	JAE  rdone
#ifdef HCBIAS
	JMP  rstep                // no block split: no statistics
#endif
	MOVQ stats-24(SP), CX
	CMPL OBS_NUM(CX), $512
	JB   rstep
	MOVQ BX, CX
	SUBQ blockbegin-56(SP), CX
	CMPQ CX, $5000
	JLT  rstep
	MOVQ inend-32(SP), CX
	SUBQ BX, CX
	CMPQ CX, $5000
	JLT  rstep

rdone:
	MOVQ st+56(FP), AX
	MOVQ pg+0(FP), DX
	LEAQ GSEQ_OFF(DX), DX
	SUBQ DX, R9
	SHRQ $3, R9
	MOVQ R9, 40(AX)
	MOVQ in_base+32(FP), R9
	SUBQ R9, BX
	MOVQ BX, 0(AX)
	SUBQ R9, R13
	MOVQ R13, 8(AX)
	MOVL R11, 48(AX)
	MOVL BP, 52(AX)
	MOVL maxlen-80(SP), CX
	MOVL CX, 60(AX)
	MOVL nicelen-84(SP), CX
	MOVL CX, 64(AX)
	RET
