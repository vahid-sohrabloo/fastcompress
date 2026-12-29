// The body of fsLoopAsm, fsLoop6Asm and f2LoopAsm
// (compress_fastest_small_arm64.s), included once per search: FSHASH(x, r)
// sets r to the table index of the low bytes of x (4 or 6 of them), FSSKIPLOG
// is the shift of the skip after a miss, and FS_L2 selects the insertions of
// deflateCompressFast2 after a match.

	MOVD  tbl+0(FP), R0
	MOVD  freqs+8(FP), R1
	MOVD  seqs+16(FP), R2
	MOVD  in_base+24(FP), R3
	MOVD  in_len+32(FP), R4
	MOVD  st+48(FP), R24
	MOVD  $(8192*8), R11
	ADD   R2, R11, R11           // &seqs[fastSeqStoreLength]
	MOVD  ST_S(R24), R6
	MOVD  ST_EMIT(R24), R7
	MOVD  ST_SEQ(R24), R12
	ADD   R12<<3, R2, R2
	MOVD  ST_MATCHED(R24), R22
	MOVD  ST_SLIMIT(R24), R9
	MOVWU ST_BASE(R24), R5
	MOVWU ST_COUNT(R24), R21
	MOVD  ST_BEGIN(R24), R23
	MOVD  $·deflateOffsetSlot(SB), R19
	MOVD  $·deflateLengthSlot(SB), R20
	MOVD  ST_MODE(R24), R12
	CBNZ  R12, aftermatch
	MOVD  (R3)(R6), R8           // cv
	PCALIGN $32

search:
	// The probe at s.
	FSHASH(R8, R12)
	MOVWU (R0)(R12<<2), R13
	ADDW  R6, R5, R14
	MOVW  R14, (R0)(R12<<2)      // tbl[h] = base + s
	SUBW  R5, R13, R13           // rel (zero-extended)
	SUB   R13, R6, R15
	SUB   $1, R15, R15
	CMP   $0x8000, R15
	BHS   miss1                  // !fsValid(s, rel)
	MOVWU (R3)(R13), R17
	CMPW  R8, R17
	BEQ   found

miss1:
	// The probe at s+1.
	LSR   $8, R8, R15
	FSHASH(R15, R12)
	MOVWU (R0)(R12<<2), R13
	ADDW  $1, R14, R14
	MOVW  R14, (R0)(R12<<2)
	SUBW  R5, R13, R13
	SUB   R13, R6, R17           // s1 - rel - 1
	CMP   $0x8000, R17
	BHS   miss2
	MOVWU (R3)(R13), R17
	CMPW  R15, R17
	BEQ   found1

miss2:
	// s += 2 + (s-nextEmit)>>FSSKIPLOG
	SUB   R7, R6, R12
	ADD   R12>>FSSKIPLOG, R6, R6
	ADD   $2, R6, R6
	CMP   R9, R6
	BGT   segdone                // s > sLimit
	MOVD  (R3)(R6), R8
	JMP   search

found1:
	ADD   $1, R6, R6             // s = s1

found:
	// A match of 4 bytes at s (R6) and t (R13).
	SUB   R6, R4, R15
	MOVD  $258, R17
	CMP   R17, R15
	CSEL  LT, R15, R17, R15      // maxLen = min(258, len(in)-s)
	ADD   R3, R13, R12           // &in[t]
	ADD   R3, R6, R14            // &in[s]
	MOVD  4(R12), R17
	MOVD  4(R14), R25
	EOR   R25, R17, R17
	CBZ   R17, ext12
	RBIT  R17, R17
	CLZ   R17, R17
	LSR   $3, R17, R17
	ADD   $4, R17, R8            // l
	JMP   back

ext12:
	// lzExtend(in, s, t, 12, maxLen)
	MOVD  $12, R8

extw:
	ADD   $8, R8, R17
	CMP   R15, R17
	BGT   extb
	MOVD  (R12)(R8), R17
	MOVD  (R14)(R8), R25
	EOR   R25, R17, R17
	CBNZ  R17, extd
	ADD   $8, R8, R8
	JMP   extw

extb:
	CMP   R15, R8
	BGE   back
	MOVBU (R12)(R8), R17
	MOVBU (R14)(R8), R25
	CMPW  R17, R25
	BNE   back
	ADD   $1, R8, R8
	JMP   extb

extd:
	RBIT  R17, R17
	CLZ   R17, R17
	ADD   R17>>3, R8, R8

back:
	// Backwards over the literals not output yet.
	CBZ   R13, backdone          // t == 0
	CMP   R7, R6
	BLE   backdone               // s <= nextEmit
	CMP   $258, R8
	BGE   backdone
	MOVBU -1(R12), R17
	MOVBU -1(R14), R25
	CMPW  R17, R25
	BNE   backdone
	SUB   $1, R12, R12
	SUB   $1, R14, R14
	SUB   $1, R13, R13
	SUB   $1, R6, R6
	ADD   $1, R8, R8
	JMP   back

backdone:
	// The sequence: literal run s - nextEmit, length l, offset s - t.
	SUB   R13, R6, R12           // offset
	SUB   R7, R6, R15            // literal run
	ORRW  R8<<23, R15, R15
	MOVW  R15, (R2)
	MOVH  R12, 4(R2)
	// deflateGetOffsetSlot(offset)
	MOVW  $256, R15
	SUBW  R12, R15, R15
	LSRW  $29, R15, R15          // n
	SUBW  $1, R12, R17
	LSRW  R15, R17, R17
	MOVBU (R19)(R17), R17
	ADDW  R15<<1, R17, R17       // offsetSlot
	MOVH  R17, 6(R2)
	ADD   $8, R2, R2
	MOVW  ZR, (R2)               // seqs[seq].litrunlenAndLength = 0
	ADD   R8, R22, R22           // matched += l
	CBZW  R21, nocount
	ADD   $FREQ_OFF, R1, R15
	MOVWU (R15)(R17<<2), R25
	ADDW  $1, R25, R25
	MOVW  R25, (R15)(R17<<2)
	MOVBU (R20)(R8), R17
	ADD   $FREQ_LEN, R1, R15
	MOVWU (R15)(R17<<2), R25
	ADDW  $1, R25, R25
	MOVW  R25, (R15)(R17<<2)
	// The literals [nextEmit, s), up to &in[s] (R14).
	ADD   R3, R7, R12
	CMP   R14, R12
	BHS   nocount

litloop:
	MOVBU.P 1(R12), R15
	MOVWU (R1)(R15<<2), R17
	ADDW  $1, R17, R17
	MOVW  R17, (R1)(R15<<2)
	CMP   R14, R12
	BLO   litloop

nocount:
#ifdef FS_L2
	MOVD  R6, R23                // begin = s
#endif
	ADD   R8, R6, R6             // s += l
	MOVD  R6, R7                 // nextEmit = s
	CMP   R11, R2
	BLO   aftermatch
	CMP   R4, R6
	BLT   storefull              // seq >= fastSeqStoreLength && s < len(in)

aftermatch:
	CMP   R9, R6
	BGE   segdone                // s >= sLimit
#ifdef FS_L2
	// Insert three of each seven positions the match covers, from its
	// third: for i := begin + 2; i < s-8; i += 7.
	ADD   $2, R23, R12           // i
	SUB   $8, R6, R13
	CMP   R13, R12
	BGE   insdone
	ADDW  R12, R5, R14           // base + i
	ADD   R3, R12, R15           // &in[i]

insloop:
	MOVD  (R15), R17             // x
	FSHASH(R17, R25)
	MOVW  R14, (R0)(R25<<2)
	LSR   $16, R17, R17
	FSHASH(R17, R25)
	ADDW  $2, R14, R26
	MOVW  R26, (R0)(R25<<2)
	MOVD  4(R15), R17
	FSHASH(R17, R25)
	ADDW  $4, R14, R26
	MOVW  R26, (R0)(R25<<2)
	ADD   $7, R12, R12
	ADD   $7, R15, R15
	ADDW  $7, R14, R14
	CMP   R13, R12
	BLT   insloop

insdone:
#endif
	// Insert s-2 (and s-1 at level 1), and look for a match at s.
	ADD   R3, R6, R15
	MOVD  -2(R15), R17           // x
	ADDW  R6, R5, R14            // base + s
	FSHASH(R17, R12)
	SUBW  $2, R14, R25
	MOVW  R25, (R0)(R12<<2)
#ifndef FS_L2
	LSR   $8, R17, R15
	FSHASH(R15, R12)
	SUBW  $1, R14, R25
	MOVW  R25, (R0)(R12<<2)
#endif
	LSR   $16, R17, R8           // cv = x >> 16
	FSHASH(R8, R12)
	MOVWU (R0)(R12<<2), R13
	MOVW  R14, (R0)(R12<<2)
	SUBW  R5, R13, R13
	SUB   R13, R6, R15
	SUB   $1, R15, R15
	CMP   $0x8000, R15
	BHS   postmiss
	MOVWU (R3)(R13), R17
	CMPW  R8, R17
	BEQ   found

postmiss:
	ADD   $1, R6, R6
	MOVD  (R3)(R6), R8
	JMP   search

storefull:
	MOVD  $1, R12
	JMP   ret

segdone:
	MOVD  ZR, R12

ret:
	MOVD  R12, ST_RET(R24)
#ifdef FS_L2
	MOVD  R23, ST_BEGIN(R24)
#endif
	MOVD  R6, ST_S(R24)
	MOVD  R7, ST_EMIT(R24)
	MOVD  R22, ST_MATCHED(R24)
	MOVD  seqs+16(FP), R12
	SUB   R12, R2, R2
	LSR   $3, R2, R2
	MOVD  R2, ST_SEQ(R24)
	RET
