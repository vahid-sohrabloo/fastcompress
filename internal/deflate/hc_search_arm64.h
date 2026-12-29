// The body of hcSearch (hc_matchfinder_arm64.s) and its variants: without
// HC3ON there is no hash3 (hc_nohash3.go: best_len >= 3 then, and R6 is left
// alone); with HCBIAS defined the run is biased (matchfinder_bias.go): the
// cutoff is an input (R3) and the window never slides. With HCROWS defined
// the chains are rows of links (hc_rows.go): R20 is &rowTab, and R19 points to
// the next link of the walk from the insertion on.

	SUB  R2, R1, R13             // cur_pos
#ifndef HCBIAS
	CMP  $0x8000, R13
	BNE  noslide
	// the slide: each int16 x becomes x - 0x8000 saturated (C:
	// vqsubq_s16), computed as umin(x, 0x8000) | 0x8000 on the bits
	MOVD  $0x8000, R14
	VDUP  R14, V5.H8
	MOVD  R0, R14
	MOVD  $HCSLIDEN, R19

slide:
	VLD1  (R14), [V0.H8, V1.H8, V2.H8, V3.H8]
	VUMIN V5.H8, V0.H8, V0.H8
	VUMIN V5.H8, V1.H8, V1.H8
	VUMIN V5.H8, V2.H8, V2.H8
	VUMIN V5.H8, V3.H8, V3.H8
	VORR  V5.B16, V0.B16, V0.B16
	VORR  V5.B16, V1.B16, V1.B16
	VORR  V5.B16, V2.B16, V2.B16
	VORR  V5.B16, V3.B16, V3.B16
	VST1.P [V0.H8, V1.H8, V2.H8, V3.H8], 64(R14)
	SUBS  $1, R19, R19
	BNE   slide
	ADD   $0x8000, R2, R2
	MOVD  ZR, R13

noslide:
	SUBW  $0x8000, R13, R3
	SXTH  R3, R3                 // cutoff
#endif
	MOVD  R1, R8                 // best_matchptr
	CMPW  $5, R15
	BLO   out                    // max_len < 5
#ifdef HC3ON
	MOVH  (R0)(R6<<1), R12       // cur_node3
#endif
	MOVH  (R21)(R7<<1), R10      // cur_node4
#ifdef HC3ON
	MOVH  R13, (R0)(R6<<1)       // hash3Tab[hash3] = cur_pos
#endif
	MOVH  R13, (R21)(R7<<1)      // hash4Tab[hash4] = cur_pos
#ifdef HCROWS
	ANDW  $0x7FFF, R10, R19
	ADD   R19<<3, R20, R19       // the row of cur_node4, the walk's first
	MOVD  (R19), R14
	LSL   $16, R14, R14
	BFXIL $0, R10, $16, R14
	ANDW  $0x7FFF, R13, R11
	MOVD  R14, (R20)(R11<<3)     // rowTab[cur_pos & 0x7FFF]
#else
	ANDW  $0x7FFF, R13, R14
	MOVH  R10, (R20)(R14<<1)     // nextTab[cur_pos & 0x7FFF] = cur_node4
#endif
	MOVWU 1(R1), R14
#ifdef HC3ON
	ANDW  $0xFFFFFF, R14, R6
	MULW  R17, R6, R6
	LSRW  $17, R6, R6            // next_hashes[0]
#endif
	MULW  R17, R14, R7
	LSRW  $16, R7, R7            // next_hashes[1]
#ifdef HC3ON
	ADD   R6<<1, R0, R14
	PRFM  (R14), PSTL1KEEP
#endif
	ADD   R7<<1, R21, R14
	PRFM  (R14), PSTL1KEEP
	CMPW  $4, R5
	BHS   have4
#ifdef HC3ON
	CMP   R3, R12
	BLE   out                    // cur_node3 <= cutoff
#endif
	MOVWU (R1), R9               // seq4
#ifdef HC3ON
	CMPW  $3, R5
	BHS   check4
	MOVWU (R2)(R12), R14
	EORW  R9, R14, R14
	ANDW  $0xFFFFFF, R14, R14
	CBNZW R14, check4
	MOVD  $3, R5
	ADD   R2, R12, R8

check4:
#endif
	CMP   R3, R10
	BLE   out                    // cur_node4 <= cutoff
	PCALIGN $32

loop4:
	SXTH  R10, R11
	ADD   R2, R11, R11           // matchptr
	MOVWU (R11), R14
	CMPW  R9, R14
	BEQ   candidate
	HCNEXT(loop4, out, nx4)

have4:
	CMP   R3, R10
	BLE   out
	CMPW  R16, R5
	BHS   out                    // best_len >= nice_len
	MOVWU (R1), R9

newBest:
	ADD   R5, R1, R14
	MOVWU -3(R14), R12           // the 4 bytes ending at strptr+best_len
	PCALIGN $32

loop5:
	SXTH  R10, R11
	ADD   R2, R11, R11           // matchptr
	ADD   R5, R11, R14
	MOVWU -3(R14), R14
	CMPW  R12, R14
	BNE   next5
	MOVWU (R11), R14
	CMPW  R9, R14
	BEQ   candidate

next5:
	HCNEXT(loop5, out, nx5)

candidate:
	// R13 = lz_extend(strptr, matchptr, 4, max_len)
	MOVD $4, R13

ext8:
	ADD   $8, R13, R14
	CMPW  R15, R14
	BHI   ext1
	MOVD  (R11)(R13), R14
	MOVD  (R1)(R13), HCTMP
	EOR   HCTMP, R14, R14
	CBNZ  R14, extDiff
	ADD   $8, R13, R13
	JMP   ext8

ext1:
	CMPW  R15, R13
	BHS   extended
	MOVBU (R11)(R13), R14
	MOVBU (R1)(R13), HCTMP
	CMPW  R14, HCTMP
	BNE   extended
	ADD   $1, R13, R13
	JMP   ext1

extDiff:
	RBIT  R14, R14
	CLZ   R14, R14
	ADD   R14>>3, R13, R13

extended:
	CMPW  R5, R13
	BLS   next5                  // not longer
	MOVD  R13, R5                // the new longest match
	MOVD  R11, R8
	CMPW  R16, R5
	BHS   out                    // best_len >= nice_len
	HCNEXT(newBest, out, nxb)

out:
	RET
