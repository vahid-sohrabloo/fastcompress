//go:build amd64 && !appengine && !noasm && !purego && gc

// The search loop of deflateCompressFast3 (compress_fast3.go) in assembly:
// the labeled loop "outer" of one segment, statement for statement, with
// f3Hash, f3Insert, fsValid, f3Len and deflateGetOffsetSlot written in. The
// three places that try both entries of a bucket (at s, at s+1 and after a
// match) are one subroutine, f3Probe: where the Go code breaks at the first
// entry that matches and then tries the second, and where it tries the
// second alone, the result is the longer match of those that match, the
// first on a tie. Not a port.
//
// Preemption: f3LoopAsm is NOSPLIT assembly; it returns at the end of a
// segment (at most fsSegmentLength + minBlockLength positions) or when the
// sequence store is full.
//
// Register use (f3LoopAsm and its subroutines):
//   DI  tbl                    R9  freqs
//   BX  &in[s]                 R8  &in[nextEmit]
//   R10 &seqs[seq]             R12 &in[0]
//   R13 base                   R14 &in[len(in)]
//   SI  l (match)              DX  &in[t]
//   AX, CX, R11, R15 scratch
// Locals: slimit-8(SP) = &in[sLimit], seqend-16(SP) = &seqs[fastSeqStoreLength],
// begin-24(SP) = &in[begin], the start of the last match.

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

// The multiplier of f3Hash.
DATA f3mul<>+0(SB)/8, $227718039650203
GLOBL f3mul<>(SB), RODATA|NOPTR, $8

// F3HASH: r = f3Hash(r).
#define F3HASH(r) \
	SHLQ  $16, r; \
	IMULQ f3mul<>(SB), r; \
	SHRQ  $48, r

// f3Len: SI = f3Len(in, s, t) for BX = &in[s], DX = &in[t]. Clobbers AX, CX.
//
// BOUNDS: s + 12 <= len(in), t < s, and 4 bytes match at s and t (the
// callers' checks). Reads in: the 8 bytes at t+4 and s+4, then lzExtend's
// words and bytes below s + maxLen <= len(in) and t + maxLen < s + maxLen.
TEXT f3Len<>(SB), NOSPLIT, $0-0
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

// f3Probe: looks up the bucket of the 6 bytes at p (BX = &in[p]), makes p
// its newest entry, and returns the longer match of its two former
// entries: R15 = its length (0: neither matches 4 bytes within the
// window), DX = &in[t]. Clobbers AX, CX, R11, SI.
//
// BOUNDS: p + 12 <= len(in). Reads the 8 bytes at p and, for an entry t
// with fsValid(p, t) (so t < p), the 4 bytes at t; then as f3Len. tbl:
// the bucket f3Hash(...) < 2^16 (8 bytes, read and written).
TEXT f3Probe<>(SB), NOSPLIT, $0-0
	MOVQ (BX), AX
	F3HASH(AX)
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
	MOVQ tbl+0(FP), DI
	MOVQ freqs+8(FP), R9
	MOVQ seqs+16(FP), R10
	MOVQ in_base+24(FP), R12
	MOVQ in_len+32(FP), R14
	ADDQ R12, R14
	MOVQ st+48(FP), AX
	MOVQ ST_S(AX), BX
	ADDQ R12, BX
	MOVQ ST_EMIT(AX), R8
	ADDQ R12, R8
	MOVQ ST_SEQ(AX), CX
	LEAQ (R10)(CX*8), R10
	MOVQ seqs+16(FP), CX
	ADDQ $(8192*8), CX
	MOVQ CX, seqend-16(SP)
	MOVQ ST_SLIMIT(AX), CX
	ADDQ R12, CX
	MOVQ CX, slimit-8(SP)
	MOVL ST_BASE(AX), R13
	MOVQ ST_BEGIN(AX), CX
	ADDQ R12, CX
	MOVQ CX, begin-24(SP)
	CMPQ ST_MODE(AX), $0
	JNE  aftermatch

search:
	// The probes at s and at s+1.
	CALL  f3Probe<>(SB)
	TESTL R15, R15
	JNZ   match
	INCQ  BX
	CALL  f3Probe<>(SB)
	TESTL R15, R15
	JNZ   match               // s = s1
	DECQ  BX
	// s += 2 + (s-nextEmit)>>f3SkipLog
	MOVQ BX, AX
	SUBQ R8, AX
	SHRQ $7, AX
	LEAQ 2(BX)(AX*1), BX
	CMPQ BX, slimit-8(SP)
	JHI  segdone              // s > sLimit
	JMP  search

match:
	MOVL R15, SI              // l

back:
	// Backwards over the literals not output yet.
	CMPQ    DX, R12
	JEQ     backdone          // t == 0
	CMPQ    BX, R8
	JLS     backdone          // s <= nextEmit
	CMPL    SI, $258
	JAE     backdone
	MOVBLZX -1(DX), AX
	CMPB    AX, -1(BX)
	JNE     backdone
	DECQ    DX
	DECQ    BX
	INCL    SI
	JMP     back

backdone:
	// The sequence: literal run s - nextEmit, length l, offset s - t.
	MOVQ BX, AX
	SUBQ DX, AX               // offset
	MOVQ BX, R11
	SUBQ R8, R11              // literal run
	MOVL SI, R15
	SHLL $23, R15
	ORL  R11, R15
	MOVL R15, (R10)
	MOVW AX, 4(R10)
	// deflateGetOffsetSlot(offset)
	MOVL    $256, CX
	SUBL    AX, CX
	SHRL    $29, CX           // n
	LEAL    -1(AX), R15
	SHRL    CX, R15
	LEAQ    ·deflateOffsetSlot(SB), R11
	MOVBLZX (R11)(R15*1), R15
	LEAL    (R15)(CX*2), R15  // offsetSlot
	MOVW    R15, 6(R10)
	ADDQ    $8, R10
	MOVL    $0, (R10)         // seqs[seq].litrunlenAndLength = 0
	MOVQ    st+48(FP), AX
	ADDQ    SI, ST_MATCHED(AX)
	INCL    FREQ_OFF(R9)(R15*4)
	LEAQ    ·deflateLengthSlot(SB), R11
	MOVBLZX (R11)(SI*1), R11
	INCL    FREQ_LEN(R9)(R11*4)

litloop:
	// The literals [nextEmit, s).
	CMPQ    R8, BX
	JAE     litdone
	MOVBLZX (R8), AX
	INCL    (R9)(AX*4)
	INCQ    R8
	JMP     litloop

litdone:
	MOVQ BX, begin-24(SP)     // begin = s
	ADDQ SI, BX               // s += l
	MOVQ BX, R8               // nextEmit = s
	CMPQ R10, seqend-16(SP)
	JB   aftermatch
	CMPQ BX, R14
	JB   storefull            // seq >= fastSeqStoreLength && s < len(in)

aftermatch:
	CMPQ BX, slimit-8(SP)
	JAE  segdone              // s >= sLimit
	// Insert one of each f3InsertStep positions the match covers, from its
	// third: for i := begin + 2; i < s-8; i += f3InsertStep.
	MOVQ begin-24(SP), DX
	ADDQ $2, DX               // &in[i]
	LEAQ -8(BX), R15          // &in[s-8]
	MOVQ DX, CX
	SUBQ R12, CX
	ADDL R13, CX              // base + i

insloop:
	CMPQ DX, R15
	JAE  insdone
	MOVQ (DX), AX
	F3HASH(AX)
	MOVL (DI)(AX*8), R11
	MOVL R11, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	ADDQ $9, DX
	ADDL $9, CX
	JMP  insloop

insdone:
	// Insert s-2, and look for a match at s.
	MOVQ -2(BX), AX
	F3HASH(AX)
	MOVQ BX, CX
	SUBQ R12, CX
	LEAL -2(R13)(CX*1), CX    // base + s - 2
	MOVL (DI)(AX*8), R11
	MOVL R11, 4(DI)(AX*8)
	MOVL CX, (DI)(AX*8)
	CALL  f3Probe<>(SB)
	TESTL R15, R15
	JNZ   match
	INCQ  BX
	JMP   search

storefull:
	MOVQ $1, CX
	JMP  ret

segdone:
	XORL CX, CX

ret:
	MOVQ st+48(FP), AX
	MOVQ CX, ST_RET(AX)
	MOVQ begin-24(SP), CX
	SUBQ R12, CX
	MOVQ CX, ST_BEGIN(AX)
	SUBQ R12, BX
	MOVQ BX, ST_S(AX)
	SUBQ R12, R8
	MOVQ R8, ST_EMIT(AX)
	SUBQ seqs+16(FP), R10
	SHRQ $3, R10
	MOVQ R10, ST_SEQ(AX)
	RET
