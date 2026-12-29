// The body of f5LoopAsm and f6LoopAsm (compress_fast5_arm64.s), included
// after their TEXT line with F5SKIPLOG (skipLog), F5INSSTEP (insertStep)
// and F5ENDMAX (endMax) defined, and F5DEEP for level 6.

	MOVD  short+0(FP), R19
	MOVD  long+8(FP), R0
	MOVD  freqs+16(FP), R1
	MOVD  seqs+24(FP), R2
	MOVD  in_base+32(FP), R3
	MOVD  in_len+40(FP), R4
	MOVD  st+56(FP), R24
	MOVD  $(8192*8), R12
	ADD   R2, R12, R12
	MOVD  R12, 8(RSP)            // &seqs[fastSeqStoreLength]
	MOVD  ST_S(R24), R6
	MOVD  ST_EMIT(R24), R7
	MOVD  ST_SEQ(R24), R12
	ADD   R12<<3, R2, R2
	MOVD  ST_MATCHED(R24), R22
	MOVD  ST_SLIMIT(R24), R9
	MOVWU ST_BASE(R24), R5
	MOVD  ST_BEGIN(R24), R23
	MOVD  $-3523014627193167104, R10 // f5HashMulL << 8
	MOVW  $-1640531535, R20      // fsHashMul4 as an int32
	MOVD  ST_MODE(R24), R12
	CBNZ  R12, aftermatch
	PCALIGN $32

search:
	// The buckets of s, and the update of both.
	MOVD  (R3)(R6), R17          // cv
	F5LONG(R11)
	F5SHORT(R14)
	ADDW  R6, R5, R15            // base + s
	LDPW  (R11), (R12, R26)      // lb[0], lb[1]
	STPW  (R15, R12), (R11)
	MOVWU (R19)(R14<<2), R13     // sc
	MOVW  R15, (R19)(R14<<2)
	BL    f5Cand<>(SB)           // lb[0]
	TBNZ  $63, R14, tryshort     // lb[0] not valid: lb[1] is not tried
	CBZ   R12, try1
	// lb[0] matches: the longer with lb[1] (lb[0] on a tie).
	F5TAKE
	MOVD  R26, R12
	BL    f5Cand<>(SB)           // lb[1]
	CMP   R8, R12
	BLS   found
	F5TAKE
	JMP   found

try1:
	MOVD  R26, R12
	BL    f5Cand<>(SB)           // lb[1]
	CBZ   R12, tryshort
	F5TAKE
	JMP   found

tryshort:
	MOVD  R13, R12
	BL    f5Cand<>(SB)           // sc
	CBNZ  R12, foundshort
	// s += 1 + (s-nextEmit)>>skipLog
	SUB   R7, R6, R12
	ADD   R12>>F5SKIPLOG, R6, R6
	ADD   $1, R6, R6
	CMP   R9, R6
	BGT   segdone                // s > sLimit
	JMP   search

foundshort:
	F5TAKE
#ifndef F5DEEP
	JMP   lazy

found:
	// A match in the long table at level 5: no lazy step.
	JMP   endcheck
#else

found:
#endif

lazy:
	// The next position: a longer match there wins (l < f5LazyMax).
	CMP   $8, R8
	BHS   endcheck
	ADD   $1, R6, R6             // s1
	MOVD  (R3)(R6), R17          // cv1
	F5LONG(R11)
	ADDW  R6, R5, R15            // base + s1
	LDPW  (R11), (R12, R26)      // b[0], b[1]
	STPW  (R15, R12), (R11)
	BL    f5Cand<>(SB)           // b[0]
	TBNZ  $63, R14, lazyshort    // b[0] not valid: b[1] is not tried
	CMP   R8, R12
	BLS   lazy1
	F5TAKE
#ifdef F5DEEP
	MOVD  R26, R12
	BL    f5Cand<>(SB)           // b[1]
	CMP   R8, R12
	BLS   endcheck               // s = s1
	F5TAKE
#endif
	JMP   endcheck               // s = s1

lazy1:
#ifdef F5DEEP
	MOVD  R26, R12
	BL    f5Cand<>(SB)           // b[1]
	CMP   R8, R12
	BLS   lazyshort
	F5TAKE
	JMP   endcheck               // s = s1
#endif

lazyshort:
	// s == s1 not taken: the short table.
	F5SHORT(R14)
	ADDW  R6, R5, R15            // base + s1
	MOVWU (R19)(R14<<2), R12
	MOVW  R15, (R19)(R14<<2)
	BL    f5Cand<>(SB)
	CMP   R8, R12
	BLS   lazylost
	F5TAKE
	JMP   endcheck               // s = s1

lazylost:
	SUB   $1, R6, R6             // s

endcheck:
	// The end of the match e = s + l (l < endMax, e <= sLimit): a longer
	// one 2 bytes later, from the entries of the long bucket of e moved
	// back by l0 - 2.
	CMP   $F5ENDMAX, R8
	BHS   back0
	ADD   R8, R6, R11            // e
	CMP   R9, R11
	BGT   back0
	MOVD  (R3)(R11), R17
	F5LONG(R14)
	LDPW  (R14), (R12, R26)      // b[0], b[1]
	MOVD  R8, 16(RSP)            // l0
	SUBW  R5, R12, R12           // r
	SUB   R12, R11, R15
	SUB   $1, R15, R15
	CMP   $0x8000, R15
	BHS   back0                  // !fsValid(e, r)
	SUB   $2, R8, R15            // l0 - 2
	CMP   R15, R12
	BLT   back0                  // r < l0 - 2
	SUB   R15, R12, R12          // t2
	ADDW  R5, R12, R12           // (as a table entry)
	ADD   $2, R6, R6             // s2
	MOVD  (R3)(R6), R17          // cv2
	BL    f5Cand<>(SB)           // (valid: s2 - t2 = e - r)
	CMP   R8, R12
	BLS   endcheck1
	F5TAKE

endcheck1:
	MOVD  16(RSP), R15
	SUB   $2, R15, R15           // l0 - 2
	ADD   R15, R6, R11           // e
	SUBW  R5, R26, R12           // r
	SUB   R12, R11, R14
	SUB   $1, R14, R14
	CMP   $0x8000, R14
	BHS   endcheck2              // !fsValid(e, r)
	CMP   R15, R12
	BLT   endcheck2              // r < l0 - 2
	SUB   R15, R12, R12          // t2
	ADDW  R5, R12, R12
	BL    f5Cand<>(SB)
	CMP   R8, R12
	BLS   endcheck2
	F5TAKE

endcheck2:
	MOVD  16(RSP), R15
	CMP   R15, R8
	BNE   back0                  // s = s2
	SUB   $2, R6, R6

back0:
	ADD   R3, R13, R12           // &in[t]
	ADD   R3, R6, R14            // &in[s]
	MOVD  $·deflateOffsetSlot(SB), R16
	MOVD  $·deflateLengthSlot(SB), R26
#include "compress_fast_emit_arm64.h"

nocount:
	MOVD  R6, R23                // begin = s
	ADD   R8, R6, R6             // s += l
	MOVD  R6, R7                 // nextEmit = s
	MOVD  8(RSP), R12
	CMP   R12, R2
	BLO   aftermatch
	CMP   R4, R6
	BLT   storefull              // seq >= fastSeqStoreLength && s < len(in)

aftermatch:
	CMP   R9, R6
	BGT   segdone                // s > sLimit
	// Insert one of each insertStep positions the match covers, from its
	// second, into the long table and the next one into the short table:
	// for i := begin + 1; i < s-2; i += insertStep.
	ADD   $1, R23, R12           // i
	SUB   $2, R6, R13
	CMP   R13, R12
	BGE   insdone
	ADDW  R12, R5, R14           // base + i

insloop:
	MOVD  (R3)(R12), R17
	F5LONG(R11)
	LSR   $8, R17, R17
	F5SHORT(R15)
	MOVWU (R11), R25
	STPW  (R14, R25), (R11)
	ADDW  $1, R14, R16
	MOVW  R16, (R19)(R15<<2)
	ADD   $F5INSSTEP, R12, R12
	ADDW  $F5INSSTEP, R14, R14
	CMP   R13, R12
	BLT   insloop

insdone:
	// Then s-1 into both, and search from s.
	ADD   R3, R6, R12
	MOVD  -1(R12), R17
	F5LONG(R11)
	F5SHORT(R15)
	ADDW  R6, R5, R14
	SUBW  $1, R14, R14           // base + s - 1
	MOVWU (R11), R25
	STPW  (R14, R25), (R11)
	MOVW  R14, (R19)(R15<<2)
	JMP   search

storefull:
	MOVD  $1, R12
	JMP   ret

segdone:
	MOVD  ZR, R12

ret:
	MOVD  R12, ST_RET(R24)
	MOVD  R23, ST_BEGIN(R24)
	MOVD  R6, ST_S(R24)
	MOVD  R7, ST_EMIT(R24)
	MOVD  R22, ST_MATCHED(R24)
	MOVD  seqs+24(FP), R12
	SUB   R12, R2, R2
	LSR   $3, R2, R2
	MOVD  R2, ST_SEQ(R24)
	RET
