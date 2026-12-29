//go:build arm64 && !appengine && !noasm && !purego && gc

// The search loops of deflateCompressFast3 (compress_fast3.go) and
// deflateCompressFast4 (compress_fast4.go) in assembly, as in
// compress_fast3_amd64.s: the labeled loop "outer" of one segment (the body
// is compress_fast3_loop_arm64.h), with both entries of a bucket tried by
// one subroutine, f3Probe (the longer match of those that match, the first on
// a tie). Not a port.
//
// Preemption: NOSPLIT assembly; a loop returns at the end of a segment (at
// most fsSegmentLength + minBlockLength positions) or when the sequence store
// is full.
//
// Register use:
//   R0 tbl            R1 freqs         R2 &seqs[seq]
//   R3 &in[0]         R4 len(in)       R5 base
//   R6 s              R7 nextEmit      R8 l
//   R9 sLimit         R10 the hash multiplier       R13 t
//   R19 deflateOffsetSlot              R20 deflateLengthSlot
//   R22 matched       R23 begin        R24 st
//   R11, R12, R14-R17, R25, R26 scratch
// Locals: 8(RSP) = &seqs[fastSeqStoreLength]; f4LoopAsm: 16(RSP), 24(RSP) =
// t and l of the match at s while s+1 is probed.

#include "textflag.h"

// fsLoopState byte offsets (asserted in compress_fastest_small_arm64.go).
#define ST_S 0
#define ST_EMIT 8
#define ST_SEQ 16
#define ST_MATCHED 24
#define ST_SLIMIT 32
#define ST_BASE 40
#define ST_MODE 48
#define ST_RET 56
#define ST_BEGIN 72
// deflateFreqs byte offsets: litlen[DEFLATE_FIRST_LEN_SYM], offset[0].
#define FREQ_LEN 1028
#define FREQ_OFF 1152

#define EMIT_OSLOT R19
#define EMIT_LSLOT R20

// f3Probe: looks up bucket R12 (f3Hash or f4Hash of the bytes at p = R6, of
// which R17 has the first 4 in its low bits), makes p its newest entry, and
// returns the longer match of its two former entries: R8 = its length (0:
// neither matches 4 bytes within the window), R13 = t. Clobbers R11, R12,
// R14-R16, R25, R26.
//
// BOUNDS: p + 12 <= len(in), R12 < 2^16. Reads, for an entry t with
// fsValid(p, t) (so t < p), the 4 bytes at t; if they match, the 8 bytes at
// t+4 and p+4, then lzExtend's words and bytes below p + maxLen <= len(in)
// and t + maxLen < p + maxLen. tbl: the bucket R12 (8 bytes, read and
// written).
TEXT f3Probe<>(SB), NOSPLIT|NOFRAME, $0-0
	ADD   R12<<3, R0, R12
	LDPW  (R12), (R13, R26)      // b[0], b[1]
	ADDW  R6, R5, R15
	STPW  (R15, R13), (R12)      // tbl[h] = {base + p, b[0]}
	MOVD  ZR, R8                 // l = 0
	SUBW  R5, R13, R13           // r0 (zero-extended)
	SUB   R13, R6, R14
	SUB   $1, R14, R14
	CMP   $0x8000, R14
	BHS   second                 // !fsValid(p, r0)
	ADD   R3, R13, R14           // &in[r0]
	MOVWU (R14), R15
	CMPW  R17, R15
	BNE   second
	ADD   R3, R6, R16
	MOVD  4(R14), R15
	MOVD  4(R16), R25
	EOR   R25, R15, R15
	CBZ   R15, ext0
	RBIT  R15, R15
	CLZ   R15, R15
	LSR   $3, R15, R15
	ADD   $4, R15, R8
	JMP   len0

ext0:
	// lzExtend(in, p, t, 12, maxLen), maxLen = min(258, len(in)-p)
	SUB   R6, R4, R25
	MOVD  $258, R15
	CMP   R15, R25
	CSEL  LT, R25, R15, R25
	MOVD  $12, R8

extw0:
	ADD   $8, R8, R15
	CMP   R25, R15
	BGT   extb0
	MOVD  (R14)(R8), R15
	MOVD  (R16)(R8), R11
	EOR   R11, R15, R15
	CBNZ  R15, extd0
	ADD   $8, R8, R8
	JMP   extw0

extb0:
	CMP   R25, R8
	BGE   len0
	MOVBU (R14)(R8), R15
	MOVBU (R16)(R8), R11
	CMPW  R11, R15
	BNE   len0
	ADD   $1, R8, R8
	JMP   extb0

extd0:
	RBIT  R15, R15
	CLZ   R15, R15
	ADD   R15>>3, R8, R8

len0:

second:
	SUBW  R5, R26, R26           // r1
	SUB   R26, R6, R14
	SUB   $1, R14, R14
	CMP   $0x8000, R14
	BHS   out                    // !fsValid(p, r1)
	ADD   R3, R26, R14           // &in[r1]
	MOVWU (R14), R15
	CMPW  R17, R15
	BNE   out
	ADD   R3, R6, R16
	MOVD  4(R14), R15
	MOVD  4(R16), R25
	EOR   R25, R15, R15
	CBZ   R15, ext1
	RBIT  R15, R15
	CLZ   R15, R15
	LSR   $3, R15, R15
	ADD   $4, R15, R12
	JMP   len1

ext1:
	// lzExtend(in, p, t, 12, maxLen), maxLen = min(258, len(in)-p)
	SUB   R6, R4, R25
	MOVD  $258, R15
	CMP   R15, R25
	CSEL  LT, R25, R15, R25
	MOVD  $12, R12

extw1:
	ADD   $8, R12, R15
	CMP   R25, R15
	BGT   extb1
	MOVD  (R14)(R12), R15
	MOVD  (R16)(R12), R11
	EOR   R11, R15, R15
	CBNZ  R15, extd1
	ADD   $8, R12, R12
	JMP   extw1

extb1:
	CMP   R25, R12
	BGE   len1
	MOVBU (R14)(R12), R15
	MOVBU (R16)(R12), R11
	CMPW  R11, R15
	BNE   len1
	ADD   $1, R12, R12
	JMP   extb1

extd1:
	RBIT  R15, R15
	CLZ   R15, R15
	ADD   R15>>3, R12, R12

len1:
	CMP   R8, R12
	BLS   out
	MOVD  R12, R8
	MOVD  R26, R13

out:
	RET

// F3LPROBE: f3Probe at s (R6), in the bucket of the bytes there.
#define F3LPROBE \
	MOVD  (R3)(R6), R17; \
	MUL   R10, R17, R12; \
	LSR   $48, R12, R12; \
	BL    f3Probe<>(SB)

// func f3LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// f3Hash(u) = ((u << 16) * mul) >> 48 is (u * (mul << 16)) >> 48.
//
// BOUNDS: preconditions (kept by deflateCompressFast3): fsMinInput <=
// len(in) <= fsMaxInput; 0 <= st.nextEmit <= st.s <= st.sLimit <= len(in) -
// fsInputMargin (mode 0; mode 1: st.s may be up to len(in), st.s >= 2 and
// 0 <= st.begin <= st.s); 0 <= st.seq < fastSeqStoreLength; seqs has
// fastSeqStoreLength + 1 entries. Memory accesses:
// * in: f3Probe at s <= sLimit and at s + 1 (s + 13 <= len(in), as
//   fsInputMargin >= 13); the bytes before s and t while t > 0 and s >
//   nextEmit; the literals [nextEmit, s); and after a match [begin, s)
//   with s < sLimit the 8 bytes at each i from begin + 2 in steps of 9
//   while i < s - 8, the 8 bytes at s-2 (s >= 4), and f3Probe at s.
// * tbl: buckets f3Hash(...) < 2^16 (read, written).
// * freqs: litlen[0..255], litlen[257+length_slot] (length_slot <= 28),
//   offset[offset_slot] (offset_slot <= 29) (read, written).
// * seqs[seq..seq+1] (written; seq+1 <= fastSeqStoreLength).
// * The read-only tables deflateLengthSlot[4..258], deflateOffsetSlot[0..255].
// * st (read, written) and the 32-byte frame.
TEXT ·f3LoopAsm(SB), NOSPLIT, $32-56
	MOVD $-3523014627193847808, R10 // the multiplier of f3Hash << 16
#define F3LSKIPLOG 7
#include "compress_fast3_loop_arm64.h"
#undef F3LSKIPLOG

// func f4LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// The search loop of deflateCompressFast4: f3LoopAsm with f4Hash,
// f4SkipLog and the lazy step.
//
// BOUNDS: as f3LoopAsm (kept by deflateCompressFast4), with these
// differences:
// * in: the lazy step probes s+1 only for s < sLimit (as the search after a
//   miss, s + 13 <= len(in)).
// * tbl: buckets f4Hash(...) < 2^16 (read, written).
TEXT ·f4LoopAsm(SB), NOSPLIT, $32-56
	MOVD $1998715050142990336, R10 // the multiplier of f4Hash << 24
#define F3LSKIPLOG 6
#define F3L_LAZY
#include "compress_fast3_loop_arm64.h"
