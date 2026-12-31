//go:build amd64 && !appengine && !noasm && !purego && gc

// The search loops of deflateCompressFast3 (compress_fast3.go) and
// deflateCompressFast4 (compress_fast4.go) in assembly: the labeled loop
// "outer" of one segment, statement for statement, with f3Hash or f4Hash,
// f3Insert, fsValid, f3Len and deflateGetOffsetSlot written in (the body
// is compress_fast3_loop_amd64.h). The places that try both entries of a
// bucket are one subroutine, f3Probe: where the level 3 Go code breaks at
// the first entry that matches and then tries the second, and where it
// tries the second alone, the result is the longer match of those that
// match, the first on a tie (as f4Probe). Not a port.
//
// Preemption: f3LoopAsm and f4LoopAsm are NOSPLIT assembly; they return at
// the end of a segment (at most fsSegmentLength + minBlockLength
// positions) or when the sequence store is full.
//
// Register use (f3LoopAsm, f4LoopAsm and their subroutines):
//   DI  tbl                    R9  freqs
//   BX  &in[s]                 R8  &in[nextEmit]
//   R10 &seqs[seq]             R12 &in[0]
//   R13 base                   R14 &in[len(in)]
//   SI  l (match)              DX  &in[t]
//   AX, CX, R11, R15 scratch
// Locals: slimit-8(SP) = &in[sLimit], seqend-16(SP) = &seqs[fastSeqStoreLength],
// begin-24(SP) = &in[begin], the start of the last match; f4LoopAsm:
// lazyt-32(SP), lazyl-40(SP) (see compress_fast3_loop_amd64.h).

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

// The multiplier of f3Hash and f4Hash.
DATA f3mul<>+0(SB)/8, $227718039650203
GLOBL f3mul<>(SB), RODATA|NOPTR, $8

// F3HASH: r = f3Hash(r).
#define F3HASH(r) \
	SHLQ  $16, r; \
	IMULQ f3mul<>(SB), r; \
	SHRQ  $48, r

// F4HASH: r = f4Hash(r).
#define F4HASH(r) \
	SHLQ  $24, r; \
	IMULQ f3mul<>(SB), r; \
	SHRQ  $48, r

// f3Len: SI = f3Len(in, s, t) for BX = &in[s], DX = &in[t]. Clobbers AX, CX.
//
// BOUNDS: s + 12 <= len(in), t < s, and 4 bytes match at s and t (the
// callers' checks). Reads in: the 8 bytes at t+4 and s+4, then lzExtend's
// words and bytes below s + maxLen <= len(in) and t + maxLen < s + maxLen.
TEXT f3Len<>(SB), NOSPLIT, $0-0
	// The function and those after it in this file keep their places
	// relative to 64-byte boundaries: 32 bytes further on, levels 3 and 4
	// of the tuning were 2-4% slower (Zen 4).
	PCALIGN $64
	MOVQ R14, CX
	SUBQ BX, CX
	CMPQ CX, $258
	JLE  maxok
	MOVL $258, CX             // maxLen = min(258, len(in)-s)

maxok:
	MOVQ   4(DX), AX
	XORQ   4(BX), AX
	JZ     ext12
	TZCNTQ AX, AX
	SHRL   $3, AX
	LEAL   4(AX), SI
	RET

ext12:
	// lzExtend(in, s, t, 12, maxLen)
	MOVL $12, SI
	LEAQ -32(CX), AX
	CMPQ SI, AX
	JG   extw                 // end - n < 4 words
	MOVQ 12(DX), AX
	XORQ 12(BX), AX
	JNZ  extd0
	MOVQ 20(DX), AX
	XORQ 20(BX), AX
	JNZ  extd8
	MOVQ 28(DX), AX
	XORQ 28(BX), AX
	JNZ  extd16
	MOVQ 36(DX), AX
	XORQ 36(BX), AX
	JNZ  extd24
	MOVL $44, SI

extw:
	LEAQ 8(SI), AX
	CMPQ AX, CX
	JG   extb
	MOVQ (DX)(SI*1), AX
	XORQ (BX)(SI*1), AX
	JNZ  extd0
	ADDQ $8, SI
	JMP  extw

extb:
	CMPQ    SI, CX
	JGE     done
	MOVBLZX (DX)(SI*1), AX
	CMPB    AX, (BX)(SI*1)
	JNE     done
	INCQ    SI
	JMP     extb

extd24:
	ADDQ $8, SI

extd16:
	ADDQ $8, SI

extd8:
	ADDQ $8, SI

extd0:
	TZCNTQ AX, AX
	SHRQ   $3, AX
	ADDQ   AX, SI

done:
	RET

// f3Probe: looks up bucket AX (f3Hash or f4Hash of the bytes at p, BX =
// &in[p]), makes p its newest entry, and returns the longer match of its
// two former entries: R15 = its length (0: neither matches 4 bytes within
// the window), DX = &in[t]. Clobbers AX, CX, R11, SI.
//
// BOUNDS: p + 12 <= len(in), AX < 2^16. Reads, for an entry t with
// fsValid(p, t) (so t < p), the 4 bytes at p and t; then as f3Len. tbl:
// the bucket AX (8 bytes, read and written).
TEXT f3Probe<>(SB), NOSPLIT, $0-0
	MOVQ BX, CX
	SUBQ R12, CX              // p
	MOVL (DI)(AX*8), DX       // b[0]
	MOVL 4(DI)(AX*8), R11     // b[1]
	LEAL (R13)(CX*1), R15
	MOVL R15, (DI)(AX*8)      // tbl[h] = {base + p, b[0]}
	MOVL DX, 4(DI)(AX*8)
	SUBL R13, DX              // r0 (zero-extended)
	SUBL R13, R11             // r1
	XORL R15, R15             // l = 0
	MOVQ CX, AX
	SUBQ DX, AX
	DECQ AX
	CMPQ AX, $0x8000
	JAE  second               // !fsValid(p, r0)
	MOVL (BX), AX
	CMPL AX, (R12)(DX*1)
	JNE  second
	ADDQ R12, DX              // &in[r0]
	CALL f3Len<>(SB)
	MOVL SI, R15

second:
	MOVQ BX, CX
	SUBQ R12, CX
	SUBQ R11, CX
	DECQ CX
	CMPQ CX, $0x8000
	JAE  out                  // !fsValid(p, r1)
	MOVL (BX), AX
	CMPL AX, (R12)(R11*1)
	JNE  out
	XCHGQ DX, R11             // R11 = the first match's &in[t]
	ADDQ  R12, DX             // &in[r1]
	CALL  f3Len<>(SB)
	CMPL  SI, R15
	JA    take
	MOVQ  R11, DX
	RET

take:
	MOVL SI, R15

out:
	RET

// func f3LoopAsm(tbl *[1 << f3Order][2]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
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
// * st (read, written) and the 24-byte frame.
TEXT ·f3LoopAsm(SB), NOSPLIT, $24-56
#define F3LHASH(r) F3HASH(r)
#define F3LSKIPLOG 7
// F3LPROBE: f3Probe at s (BX), in the bucket F3LHASH gives.
#define F3LPROBE MOVQ (BX), AX; F3LHASH(AX); CALL f3Probe<>(SB)
#include "compress_fast3_loop_amd64.h"
#undef F3LHASH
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
// * The 40-byte frame.
TEXT ·f4LoopAsm(SB), NOSPLIT, $40-56
#define F3LHASH(r) F4HASH(r)
#define F3LSKIPLOG 6
#define F3L_LAZY
#include "compress_fast3_loop_amd64.h"
#undef F3LHASH
#undef F3LSKIPLOG
#undef F3L_LAZY
