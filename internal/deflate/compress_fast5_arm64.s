//go:build arm64 && !appengine && !noasm && !purego && gc

// The search loop of deflateCompressFast5 (compress_fast5.go) in assembly,
// as in compress_fast5_amd64.s: the labeled loop "outer" of one segment,
// f5LoopAsm for level 5 and f6LoopAsm for level 6 (deep), both from
// compress_fast5_loop_arm64.h. Each candidate is tried by one subroutine,
// f5Cand. Not a port.
//
// Preemption: NOSPLIT assembly; a loop returns at the end of a segment (at
// most fsSegmentLength + minBlockLength positions) or when the sequence store
// is full.
//
// Register use:
//   R0 long           R1 freqs         R2 &seqs[seq]
//   R3 &in[0]         R4 len(in)       R5 base
//   R6 s              R7 nextEmit      R8 l
//   R9 sLimit         R10 the multiplier of f5HashL << 8
//   R13 t             R17 the 8 bytes at s (or at the position tried)
//   R19 short         R20 the multiplier of f5HashS
//   R22 matched       R23 begin        R24 st
//   R26 a second bucket entry
//   R11, R12, R14-R16, R21, R25 scratch
// Locals: 8(RSP) = &seqs[fastSeqStoreLength], 16(RSP) = l0 (the check at the
// end of a match).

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

#define EMIT_OSLOT R16
#define EMIT_LSLOT R26

// F5LONG: r = the address of the long bucket of the bytes in R17;
// F5SHORT: r = f5HashS of them.
#define F5LONG(r) \
	MUL   R10, R17, r; \
	LSR   $48, r, r; \
	ADD   r<<3, R0, r
#define F5SHORT(r) \
	MULW  R20, R17, r; \
	LSRW  $16, r, r

// f5Cand: tries the table entry R12 at p (R6; R17 = the 8 bytes at p): R12 =
// f5Len(in, p, t, v) for t = entry - base if fsValid(p, t) and 4 bytes match,
// else 0; R14 = t, or -1 if !fsValid(p, t). Clobbers R11, R15, R16, R21, R25.
//
// BOUNDS: p + 12 <= len(in). Reads the 8 bytes at t < p if fsValid(p,
// t), and if they all match, the words and bytes below p + maxLen <=
// len(in) and t + maxLen < p + maxLen (maxLen = min(258, len(in) - p)).
TEXT f5Cand<>(SB), NOSPLIT|NOFRAME, $0-0
	SUBW  R5, R12, R14           // t (zero-extended)
	MOVD  ZR, R12
	SUB   R14, R6, R15
	SUB   $1, R15, R15
	CMP   $0x8000, R15
	BHS   invalid                // !fsValid(p, t)
	MOVD  (R3)(R14), R15
	EOR   R17, R15, R15          // v
	CBNZW R15, nomatch
	CBZ   R15, ext
	RBIT  R15, R15
	CLZ   R15, R15
	LSR   $3, R15, R12

nomatch:
	RET

invalid:
	MOVD  $-1, R14
	RET

ext:
	// lzExtend(in, p, t, 8, maxLen)
	ADD   R3, R14, R11
	ADD   R3, R6, R16
	SUB   R6, R4, R25
	MOVD  $258, R15
	CMP   R15, R25
	CSEL  LT, R25, R15, R25      // maxLen
	MOVD  $8, R12

extw:
	ADD   $8, R12, R15
	CMP   R25, R15
	BGT   extb
	MOVD  (R11)(R12), R15
	MOVD  (R16)(R12), R21
	EOR   R21, R15, R15
	CBNZ  R15, extd
	ADD   $8, R12, R12
	JMP   extw

extb:
	CMP   R25, R12
	BGE   extdone
	MOVBU (R11)(R12), R15
	MOVBU (R16)(R12), R21
	CMPW  R21, R15
	BNE   extdone
	ADD   $1, R12, R12
	JMP   extb

extd:
	RBIT  R15, R15
	CLZ   R15, R15
	ADD   R15>>3, R12, R12

extdone:
	RET

// F5TAKE: the candidate f5Cand returned becomes the match.
#define F5TAKE \
	MOVD  R12, R8; \
	MOVD  R14, R13

// func f5LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// BOUNDS: preconditions (kept by deflateCompressFast5): fsMinInput <=
// len(in) <= fsMaxInput; 0 <= st.nextEmit <= st.s <= st.sLimit <= len(in) -
// fsInputMargin (mode 0; mode 1: st.s may be up to len(in), st.s >= 4 and
// 0 <= st.begin <= st.s - 4); 0 <= st.seq < fastSeqStoreLength; seqs has
// fastSeqStoreLength + 1 entries. Memory accesses:
// * in: the 8 bytes at s <= sLimit and f5Cand at s; the lazy step's 8
//   bytes at s + 1 and f5Cand there (s + 13 <= len(in), as fsInputMargin
//   >= 13); the check at the end of a match: the 8 bytes at e <= sLimit
//   and at s + 2 < e, and f5Cand at s + 2 with t2 < s + 2 (t2 >= 0 as r
//   >= l0 - 2); the bytes before s and t while t > 0 and s > nextEmit; the
//   literals [nextEmit, s); and after a match [begin, s) with s <= sLimit
//   the 8 bytes at each i from begin + 1 in steps of the insert step while
//   i < s - 2, and at s - 1.
// * short, long: entries f5HashS(...), f5HashL(...) < 2^16 (read, written).
// * freqs: litlen[0..255], litlen[257+length_slot] (length_slot <= 28),
//   offset[offset_slot] (offset_slot <= 29) (read, written).
// * seqs[seq..seq+1] (written; seq+1 <= fastSeqStoreLength).
// * The read-only tables deflateLengthSlot[4..258], deflateOffsetSlot[0..255].
// * st (read, written) and the 32-byte frame.
TEXT ·f5LoopAsm(SB), NOSPLIT, $32-64
#define F5SKIPLOG 5
#define F5INSSTEP 5
#define F5ENDMAX 30
#include "compress_fast5_loop_arm64.h"
#undef F5SKIPLOG
#undef F5INSSTEP
#undef F5ENDMAX

// func f6LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// f5LoopAsm at level 6: a lazy step after every match of less than
// f5LazyMax bytes, with both entries of the long bucket.
TEXT ·f6LoopAsm(SB), NOSPLIT, $32-64
#define F5SKIPLOG 6
#define F5INSSTEP 2
#define F5ENDMAX 64
#define F5DEEP
#include "compress_fast5_loop_arm64.h"
