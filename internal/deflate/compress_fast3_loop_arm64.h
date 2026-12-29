// The body of f3LoopAsm and f4LoopAsm (compress_fast3_arm64.s), included
// once per search with the multiplier of its hash in R10: F3LSKIPLOG is the
// shift of the skip after a miss, and F3L_LAZY selects the lazy step of
// deflateCompressFast4.

	MOVD  tbl+0(FP), R0
	MOVD  freqs+8(FP), R1
	MOVD  seqs+16(FP), R2
	MOVD  in_base+24(FP), R3
	MOVD  in_len+32(FP), R4
	MOVD  st+48(FP), R24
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
	MOVD  $·deflateOffsetSlot(SB), R19
	MOVD  $·deflateLengthSlot(SB), R20
	MOVD  ST_MODE(R24), R12
	CBNZ  R12, aftermatch
	PCALIGN $32

search:
	// The probes at s and at s+1.
	F3LPROBE
	CBNZ  R8, match
	ADD   $1, R6, R6
	F3LPROBE
	CBNZ  R8, match              // s = s1
	SUB   $1, R6, R6
	// s += 2 + (s-nextEmit)>>F3LSKIPLOG
	SUB   R7, R6, R12
	ADD   R12>>F3LSKIPLOG, R6, R6
	ADD   $2, R6, R6
	CMP   R9, R6
	BGT   segdone                // s > sLimit
	JMP   search

match:
#ifdef F3L_LAZY
	// Lazy matching: if l < f4LazyMax and s < sLimit, a longer match at
	// s+1 wins.
	CMP   $32, R8
	BHS   lazydone
	CMP   R9, R6
	BGE   lazydone
	STP   (R13, R8), 16(RSP)
	ADD   $1, R6, R6
	F3LPROBE
	MOVD  24(RSP), R15
	CMP   R15, R8
	BHI   lazydone               // s = s+1, the match there
	SUB   $1, R6, R6
	LDP   16(RSP), (R13, R8)

lazydone:
#endif
	ADD   R3, R13, R12           // &in[t]
	ADD   R3, R6, R14            // &in[s]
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
	BGE   segdone                // s >= sLimit
	// Insert one of each f3InsertStep (= f4InsertStep) positions the match
	// covers, from its third: for i := begin + 2; i < s-8; i += f3InsertStep.
	ADD   $2, R23, R12           // i
	SUB   $8, R6, R13
	CMP   R13, R12
	BGE   insdone
	ADDW  R12, R5, R14           // base + i

insloop:
	MOVD  (R3)(R12), R17
	MUL   R10, R17, R17
	LSR   $48, R17, R17
	ADD   R17<<3, R0, R17
	MOVWU (R17), R26
	STPW  (R14, R26), (R17)
	ADD   $9, R12, R12
	ADDW  $9, R14, R14
	CMP   R13, R12
	BLT   insloop

insdone:
	// Insert s-2, and look for a match at s.
	ADD   R3, R6, R12
	MOVD  -2(R12), R17
	MUL   R10, R17, R17
	LSR   $48, R17, R17
	ADD   R17<<3, R0, R17
	ADDW  R6, R5, R14
	SUBW  $2, R14, R14           // base + s - 2
	MOVWU (R17), R26
	STPW  (R14, R26), (R17)
	F3LPROBE
	CBNZ  R8, match
	ADD   $1, R6, R6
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
	MOVD  seqs+16(FP), R12
	SUB   R12, R2, R2
	LSR   $3, R2, R2
	MOVD  R2, ST_SEQ(R24)
	RET
