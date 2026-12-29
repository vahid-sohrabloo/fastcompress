// The body of lazyLoopAsm (hc_matchfinder_arm64.s) and of its biased variant
// (HCBIAS, see hc_greedy_loop_arm64.h), and of both on hcRowMatchfinder
// (HCROWS: R0 is then mf, an argument after pg, so the arguments after it
// are LARGS bytes further).

#ifdef HCROWS
#define LARGS 8
	MOVD  mf+8(FP), R0
#else
#define LARGS 0
	MOVD  pg+0(FP), R0
#endif
	MOVD  pg+0(FP), R19
	MOVD  freqs+8+LARGS(FP), R22
	MOVD  stats+16+LARGS(FP), R23
	MOVD  in_base+24+LARGS(FP), R3
	MOVD  in_len+32+LARGS(FP), R13
	ADD   R3, R13, R25           // in_end
	MOVD  st+48+LARGS(FP), R12
	MOVD  0(R12), R1
	ADD   R3, R1, R1
	MOVD  8(R12), R2
	ADD   R3, R2, R2
#ifdef HCBIAS
	MOVD  8(R12), R13
	MVN   R13, R13
	MOVD  R13, L_CUT(RSP)        // bias - 1 = -st.inCurBase - 1
#endif
	MOVD  16(R12), R13
	ADD   R3, R13, R13
	MOVD  R13, L_BLOCKBEGIN(RSP)
	MOVD  24(R12), R26
	ADD   R3, R26, R26           // in_max_block_end
	MOVD  32(R12), R13
	ADD   R3, R13, R13
	MOVD  R13, L_RECALC(RSP)
	MOVD  40(R12), R13
	ADD   $GSEQ_OFF, R19, R24
	ADD   R13<<3, R24, R24       // seq
	MOVD  $GSEQ_END, R13
	ADD   R19, R13, R13
	MOVD  R13, L_SEQEND(RSP)
	MOVWU 48(R12), R6
	ANDW  $0x7FFF, R6, R6        // next_hashes[0] (masked: hcSearch's entry condition)
	MOVWU 52(R12), R7
	ANDW  $0xFFFF, R7, R7        // next_hashes[1]
	MOVWU 56(R12), R13
	MOVD  R13, L_MINLEN(RSP)
	MOVWU 60(R12), R15           // max_len
	MOVWU 64(R12), R16           // nice_len
	MOVWU 68(R12), R13
	MOVD  R13, L_DEPTH(RSP)
	MOVWU 72(R12), R13
	MOVD  R13, L_LAZY2(RSP)
	MOVW  $0x1E35A7BD, R17
	ADD   $NEXT_OFF, R0, R20
	ADD   $HASH4_OFF, R0, R21

lstep:
	MOVD L_RECALC(RSP), R13
	CMP  R13, R1
	BHS  ldone                   // time to recalculate min_len (in Go)
	LADJUST(ladj1)
	MOVD L_MINLEN(RSP), R5
	SUBW $1, R5, R5              // best_len = min_len - 1
	MOVD L_DEPTH(RSP), R4
	HCCALL
	MOVD L_MINLEN(RSP), R13
	CMPW R13, R5
	BLO  llit                    // cur_len < min_len
	SUB  R8, R1, R12             // cur_offset
	CMPW $3, R5
	BNE  lhave
	CMP  $8192, R12
	BHI  llit                    // cur_len == DEFLATE_MIN_MATCH_LEN && cur_offset > 8192

lhave:
	MOVD R5, L_CURLEN(RSP)
	MOVD R12, L_CUROFF(RSP)
	ADD  $1, R1, R1

lhloop:
	// have_cur_match: the current match (curlen, curoff) is at in_next - 1.
	MOVD L_CURLEN(RSP), R5
	CMPW R16, R5
	BHS  lnice                   // very long: choose it immediately
	LADJUST(ladj2)
	MOVD L_CURLEN(RSP), R5
	SUBW $1, R5, R5
	MOVD L_DEPTH(RSP), R4
	LSRW $1, R4, R4              // max_search_depth >> 1
	HCCALL
	SUB  R8, R1, R12             // next_offset
	ADD  $1, R1, R1
	LBETTER(2, lnot1)
	MOVD R5, L_CURLEN(RSP)            // the next match becomes the current one
	MOVD R12, L_CUROFF(RSP)
	LLIT(-2)                     // a better match at the next position
	JMP  lhloop

lnot1:
	MOVD L_LAZY2(RSP), R13
	CBZ  R13, lnolazy2
	LADJUST(ladj3)
	MOVD L_CURLEN(RSP), R5
	SUBW $1, R5, R5
	MOVD L_DEPTH(RSP), R4
	LSRW $2, R4, R4              // max_search_depth >> 2
	HCCALL
	SUB  R8, R1, R12
	ADD  $1, R1, R1
	LBETTER(6, lnot2)
	MOVD R5, L_CURLEN(RSP)
	MOVD R12, L_CUROFF(RSP)
	LLIT(-3)                     // a much better match two positions ahead
	LLIT(-2)
	JMP  lhloop

lnot2:
	MOVD L_CURLEN(RSP), R5
	MOVD L_CUROFF(RSP), R12
	LMATCH
	CMPW $3, R5
	BLS  lend
	SUBW $3, R5, R4
	LSKIP(lsk1, lsl1, lns1, ldn1)
	JMP  lend

lnolazy2:
	MOVD L_CURLEN(RSP), R5
	MOVD L_CUROFF(RSP), R12
	LMATCH
	SUBW $2, R5, R4
	LSKIP(lsk2, lsl2, lns2, ldn2)
	JMP  lend

lnice:
	MOVD L_CUROFF(RSP), R12
	LMATCH
	SUBW $1, R5, R4
	LSKIP(lsk3, lsl3, lns3, ldn3)
	JMP  lend

llit:
	LLIT(0)
	ADD  $1, R1, R1

lend:
	CMP   R26, R1
	BHS   ldone
	MOVD  L_SEQEND(RSP), R13
	CMP   R13, R24
	BHS   ldone
#ifdef HCBIAS
	JMP   lstep                  // no block split: no statistics
#endif
	// ready_to_check_block(&c->split_stats, in_block_begin, in_next, in_end)
	MOVWU OBS_NUM(R23), R13
	CMPW  $512, R13
	BLO   lstep
	MOVD  L_BLOCKBEGIN(RSP), R13
	SUB   R13, R1, R13
	CMP   $5000, R13
	BLT   lstep
	SUB   R1, R25, R13
	CMP   $5000, R13
	BLT   lstep

ldone:
	MOVD in_base+24+LARGS(FP), R3
	MOVD st+48+LARGS(FP), R12
	SUB  R3, R1, R1
	MOVD R1, 0(R12)
	SUB  R3, R2, R2
	MOVD R2, 8(R12)
	MOVD pg+0(FP), R13
	ADD  $GSEQ_OFF, R13, R13
	SUB  R13, R24, R24
	LSR  $3, R24, R24
	MOVD R24, 40(R12)
	MOVW R6, 48(R12)
	MOVW R7, 52(R12)
	MOVW R15, 60(R12)
	MOVW R16, 64(R12)
	RET
#undef LARGS
