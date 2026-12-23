//go:build amd64 && !appengine && !noasm && !purego && gc

// The search loop of deflateCompressFast5 (compress_fast5.go) in assembly:
// the labeled loop "outer" of one segment, statement for statement, with
// f5HashS, f5HashL, fsValid, f5Len and deflateGetOffsetSlot written in;
// f5LoopAsm for level 5, f6LoopAsm for level 6 (deep), both from
// compress_fast5_loop_amd64.h. Each candidate is tried by one subroutine,
// f5Cand. Not a port.
//
// Preemption: f5LoopAsm and f6LoopAsm are NOSPLIT assembly; they return at
// the end of a segment (at most fsSegmentLength + minBlockLength
// positions) or when the sequence store is full.
//
// Register use (the loops and f5Cand):
//   DI  long                   R9  short
//   BX  &in[s]                 R8  &in[nextEmit]
//   R12 &in[0]                 R13 base
//   R14 &in[len(in)]           SI  cv (search) / l (match)
//   R10 l (search)             DX  &in[t]
//   AX, CX, R11, R15 scratch
// Locals: slimit-8(SP) = &in[sLimit], seqend-16(SP) =
// &seqs[fastSeqStoreLength], begin-24(SP) = &in[begin], the start of the
// last match, seqp-32(SP) = &seqs[seq], lb1-40(SP) = a second bucket
// entry, e-48(SP) = e, l0-56(SP) = l0 (the check at the end of a match).

#include "textflag.h"

// fsLoopState byte offsets (asserted in compress_fastest_small_amd64.go).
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

// The multiplier of f5HashL.
DATA f5mul<>+0(SB)/8, $58295818150454627
GLOBL f5mul<>(SB), RODATA|NOPTR, $8

// F5HASHS: r = f5HashS(r) (of its low 32 bits; 2654435761 as an int32).
#define F5HASHS(r) \
	IMUL3L $-1640531535, r, r; \
	SHRL   $16, r

// F5HASHL: r = f5HashL(r).
#define F5HASHL(r) \
	SHLQ  $8, r; \
	IMULQ f5mul<>(SB), r; \
	SHRQ  $48, r

// f5Cand: tries the table entry AX at p (BX = &in[p], SI = the 8 bytes at
// p): CX = f5Len(in, p, t, v) for t = AX - base if fsValid(p, t) and 4
// bytes match, else 0; R15 = &in[t], or 0 if !fsValid(p, t). Clobbers AX,
// R11.
//
// BOUNDS: p + 12 <= len(in). Reads the 8 bytes at t < p if fsValid(p,
// t), and if they all match, the words and bytes below p + maxLen <=
// len(in) and t + maxLen < p + maxLen (maxLen = min(258, len(in) - p)).
TEXT f5Cand<>(SB), NOSPLIT, $0-0
	SUBL R13, AX              // t (zero-extended)
	MOVQ BX, CX
	SUBQ R12, CX
	SUBQ AX, CX
	DECQ CX
	CMPQ CX, $0x8000
	JAE  invalid              // !fsValid(p, t)
	LEAQ (R12)(AX*1), R15
	MOVQ (R15), AX
	XORQ SI, AX               // v
	TESTL AX, AX
	JNZ  nomatch
	TESTQ AX, AX
	JZ   ext
	TZCNTQ AX, CX
	SHRL   $3, CX
	RET

nomatch:
	XORL CX, CX
	RET

invalid:
	XORL CX, CX
	XORL R15, R15
	RET

ext:
	// lzExtend(in, p, t, 8, maxLen): the same as comparing words, then
	// bytes, below maxLen.
	MOVQ R14, R11
	SUBQ BX, R11
	CMPQ R11, $258
	JLE  extw0
	MOVL $258, R11            // maxLen

extw0:
	MOVL $8, CX

extw:
	LEAQ 8(CX), AX
	CMPQ AX, R11
	JG   extb
	MOVQ (R15)(CX*1), AX
	XORQ (BX)(CX*1), AX
	JNZ  extd
	ADDQ $8, CX
	JMP  extw

extb:
	CMPQ    CX, R11
	JGE     extdone
	MOVBLZX (R15)(CX*1), AX
	CMPB    AX, (BX)(CX*1)
	JNE     extdone
	INCQ    CX
	JMP     extb

extd:
	TZCNTQ AX, AX
	SHRQ   $3, AX
	ADDQ   AX, CX

extdone:
	RET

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
// * st (read, written) and the 56-byte frame.
TEXT ·f5LoopAsm(SB), NOSPLIT, $56-64
#define F5SKIPLOG 5
#define F5INSSTEP 5
#define F5ENDMAX 30
#include "compress_fast5_loop_amd64.h"
#undef F5SKIPLOG
#undef F5INSSTEP
#undef F5ENDMAX

// func f6LoopAsm(short *[1 << f5Order]uint32, long *[1 << f5Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// f5LoopAsm at level 6: a lazy step after every match of less than
// f5LazyMax bytes, with both entries of the long bucket.
TEXT ·f6LoopAsm(SB), NOSPLIT, $56-64
#define F5SKIPLOG 6
#define F5INSSTEP 2
#define F5ENDMAX 64
#define F5DEEP
#include "compress_fast5_loop_amd64.h"
