// The body of lazyLoopAsm (hc_matchfinder_amd64.s), included once for it
// and once, with HCBIAS defined and HCCUT the constant cutoff, for
// lazyLoopBiasAsm.

	MOVQ pg+0(FP), DI
	MOVQ freqs+8(FP), AX
	MOVQ AX, freqs-16(SP)
	MOVQ stats+16(FP), AX
	MOVQ AX, stats-24(SP)
	MOVQ in_base+24(FP), R9
	MOVQ in_len+32(FP), CX
	LEAQ (R9)(CX*1), DX
	MOVQ DX, inend-32(SP)
	MOVQ st+48(FP), AX
	MOVQ 0(AX), BX
	ADDQ R9, BX
	MOVQ 8(AX), R13
#ifdef HCBIAS
	MOVQ R13, CX
	NOTQ CX
	MOVQ CX, cutoff-120(SP)   // bias - 1 = -st.inCurBase - 1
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
	LEAQ GSEQ_END(DI), CX
	MOVQ CX, seqend-48(SP)
	MOVL 48(AX), R11
	ANDL $0x7FFF, R11         // next_hashes[0] (masked: HCSEARCH's entry condition)
	MOVL 52(AX), BP
	ANDL $0xFFFF, BP          // next_hashes[1]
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
	LEAQ GSEQ_OFF(DI)(R9*8), R9 // seqp (R9 across positions)

lstep:
	CMPQ BX, recalc-64(SP)
	JAE  ldone                // time to recalculate min_len (in Go)
	LADJUST(ladj1)
	MOVL minlen-76(SP), R10
	DECL R10                  // best_len = min_len - 1
	MOVL depth-88(SP), R12
	LSEARCH(s1ns, s1sl, s1c4, s1l4, s1hv, s1nb, s1l5, s1n5, s1cd, s1e8, s1e1, s1d24, s1d16, s1d8, s1dd, s1ed, s1rl, s1ot)
	CMPL R10, minlen-76(SP)
	JB   llit                 // cur_len < min_len
	MOVQ BX, AX
	SUBQ R8, AX               // cur_offset
	CMPL R10, $3
	JNE  lhave
	CMPQ AX, $8192
	JA   llit                 // cur_len == DEFLATE_MIN_MATCH_LEN && cur_offset > 8192

lhave:
	MOVL R10, curlen-96(SP)
	MOVQ AX, curoff-104(SP)
	INCQ BX

lhloop:
	// have_cur_match: the current match (curlen, curoff) is at in_next - 1.
	MOVL curlen-96(SP), R10
	CMPL R10, nicelen-84(SP)
	JAE  lnice                // very long: choose it immediately
	LADJUST(ladj2)
	MOVL curlen-96(SP), R10
	DECL R10
	MOVL depth-88(SP), R12
	SHRL $1, R12              // max_search_depth >> 1
	LSEARCH(s2ns, s2sl, s2c4, s2l4, s2hv, s2nb, s2l5, s2n5, s2cd, s2e8, s2e1, s2d24, s2d16, s2d8, s2dd, s2ed, s2rl, s2ot)
	MOVQ BX, AX
	SUBQ R8, AX               // next_offset
	INCQ BX
	LBETTER(2, lnot1)
	MOVL R10, curlen-96(SP)   // the next match becomes the current one
	MOVQ AX, curoff-104(SP)
	LLIT(-2)                  // a better match at the next position
	JMP  lhloop

lnot1:
	CMPL lazy2-92(SP), $0
	JEQ  lnolazy2
	LADJUST(ladj3)
	MOVL curlen-96(SP), R10
	DECL R10
	MOVL depth-88(SP), R12
	SHRL $2, R12              // max_search_depth >> 2
	LSEARCH(s3ns, s3sl, s3c4, s3l4, s3hv, s3nb, s3l5, s3n5, s3cd, s3e8, s3e1, s3d24, s3d16, s3d8, s3dd, s3ed, s3rl, s3ot)
	MOVQ BX, AX
	SUBQ R8, AX
	INCQ BX
	LBETTER(6, lnot2)
	MOVL R10, curlen-96(SP)
	MOVQ AX, curoff-104(SP)
	LLIT(-3)                  // a much better match two positions ahead
	LLIT(-2)
	JMP  lhloop

lnot2:
	MOVL curlen-96(SP), R10
	MOVQ curoff-104(SP), AX
	LMATCH
	CMPL R10, $3
	JBE  lend
	LEAL -3(R10), R12
	LSKIP(lsk1, lrs1, lp11, lsl1, lns1, ldn1)
	JMP  lend

lnolazy2:
	MOVL curlen-96(SP), R10
	MOVQ curoff-104(SP), AX
	LMATCH
	LEAL -2(R10), R12
	LSKIP(lsk2, lrs2, lp12, lsl2, lns2, ldn2)
	JMP  lend

lnice:
	MOVQ curoff-104(SP), AX
	LMATCH
	LEAL -1(R10), R12
	LSKIP(lsk3, lrs3, lp13, lsl3, lns3, ldn3)
	JMP  lend

llit:
	LLIT(0)
	INCQ BX

lend:
	CMPQ BX, blockend-40(SP)
	JAE  ldone
	CMPQ R9, seqend-48(SP)
	JAE  ldone
#ifdef HCBIAS
	JMP  lstep                // no block split: no statistics
#endif
	// ready_to_check_block(&c->split_stats, in_block_begin, in_next, in_end)
	MOVQ stats-24(SP), CX
	CMPL OBS_NUM(CX), $512
	JB   lstep
	MOVQ BX, CX
	SUBQ blockbegin-56(SP), CX
	CMPQ CX, $5000
	JLT  lstep
	MOVQ inend-32(SP), CX
	SUBQ BX, CX
	CMPQ CX, $5000
	JLT  lstep

ldone:
	MOVQ st+48(FP), AX
	LEAQ GSEQ_OFF(DI), DX
	SUBQ DX, R9
	SHRQ $3, R9
	MOVQ R9, 40(AX)           // st.seq (R9 is stored only here)
	MOVQ in_base+24(FP), R9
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
