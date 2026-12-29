// The body of greedyLoopAsm (hc_matchfinder_arm64.s) and its variants. With
// HCBIAS defined the run is biased (matchfinder_bias.go): the cutoff is
// constant, and no block split statistics are gathered (nor tested). HCCALL
// calls the search of the variant; OBSLIT, OBSMATCH, SKSLIDE, SKSTORE3 and
// SKHASH3 are the parts of LLIT, LMATCH and LSKIP that a variant can leave
// out.

	MOVD  pg+0(FP), R0
	MOVD  freqs+8(FP), R22
	MOVD  stats+16(FP), R23
	MOVD  in_base+24(FP), R3
	MOVD  in_len+32(FP), R13
	ADD   R3, R13, R25           // in_end
	MOVD  st+48(FP), R12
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
	ADD   $GSEQ_OFF, R0, R24
	ADD   R13<<3, R24, R24       // seq
	MOVD  $GSEQ_END, R13
	ADD   R0, R13, R13
	MOVD  R13, L_SEQEND(RSP)
	MOVWU 40(R12), R6
	ANDW  $0x7FFF, R6, R6        // next_hashes[0] (masked: hcSearch's entry condition)
	MOVWU 44(R12), R7
	ANDW  $0xFFFF, R7, R7        // next_hashes[1]
	MOVWU 48(R12), R13
	MOVD  R13, L_MINLEN(RSP)
	MOVD  $258, R15              // max_len
	MOVWU 52(R12), R16           // nice_len
	MOVWU 56(R12), R13
	MOVD  R13, L_DEPTH(RSP)
	MOVW  $0x1E35A7BD, R17
	ADD   $NEXT_OFF, R0, R20
	ADD   $HASH4_OFF, R0, R21

gstep:
	LADJUST(gadj)
	MOVD L_MINLEN(RSP), R5
	SUBW $1, R5, R5              // best_len = min_len - 1
	MOVD L_DEPTH(RSP), R4
	HCCALL
	MOVD L_MINLEN(RSP), R13
	CMPW R13, R5
	BLO  glit                    // length < min_len
	SUB  R8, R1, R12             // offset
	CMPW $3, R5
	BNE  gmatch
	CMP  $4096, R12
	BHI  glit                    // length == DEFLATE_MIN_MATCH_LEN && offset > 4096

gmatch:
	LMATCH
	ADD  $1, R1, R1
	SUBW $1, R5, R4
	LSKIP(gsk, gsl, gns, gdn)
	MOVD L_SEQEND(RSP), R13
	CMP  R13, R24
	BHS  gdone                   // (only a match advances seq)
	JMP  gend

glit:
	LLIT(0)
	ADD  $1, R1, R1

gend:
	CMP   R26, R1
	BHS   gdone
#ifdef HCBIAS
	JMP   gstep                  // no block split: no statistics
#endif
	// ready_to_check_block(&c->split_stats, in_block_begin, in_next, in_end)
	MOVWU OBS_NUM(R23), R13
	CMPW  $512, R13
	BLO   gstep
	MOVD  L_BLOCKBEGIN(RSP), R13
	SUB   R13, R1, R13
	CMP   $5000, R13
	BLT   gstep
	SUB   R1, R25, R13
	CMP   $5000, R13
	BLT   gstep

gdone:
	MOVD in_base+24(FP), R3
	MOVD st+48(FP), R12
	SUB  R3, R1, R1
	MOVD R1, 0(R12)
	SUB  R3, R2, R2
	MOVD R2, 8(R12)
	ADD  $GSEQ_OFF, R0, R13
	SUB  R13, R24, R24
	LSR  $3, R24, R24
	MOVD R24, 32(R12)
	MOVW R6, 40(R12)
	MOVW R7, 44(R12)
	RET
