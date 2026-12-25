//go:build amd64 && !appengine && !noasm && !purego && gc

// The search loop of deflateCompressFastestSmall (compress_fastest_small.go)
// in assembly: the labeled loop "outer" of one segment, statement for
// statement, with fsHashW (fsLoopAsm: of 4 bytes, fsLoop6Asm: of 6), fsValid, lzExtend (as there: the first word at
// s+4, then from 12 bytes) and deflateGetOffsetSlot written in. Not a port.
//
// Preemption: fsLoopAsm is NOSPLIT assembly; it returns at the end of a
// segment (at most fsSegmentLength + minBlockLength positions) or when the
// sequence store is full.
//
// Register use:
//   DI  tbl                    R9  freqs
//   BX  &in[s]                 R8  &in[nextEmit]
//   R10 &seqs[seq]             R12 &in[0]
//   R13 base                   R14 &in[len(in)]
//   SI  cv (search) / l (match)
//   AX, CX, DX, R11, R15 scratch
// Locals: slimit-8(SP) = &in[sLimit], seqend-16(SP) = &seqs[fastSeqStoreLength],
// mulk-24(SP) = fsHashMul6 (fsLoop6Asm).

#include "textflag.h"

// fsLoopState byte offsets (asserted in compress_fastest_small_amd64.go).
#define ST_S 0
#define ST_EMIT 8
#define ST_SEQ 16
#define ST_MATCHED 24
#define ST_SLIMIT 32
#define ST_BASE 40
#define ST_COUNT 44
#define ST_MODE 48
#define ST_RET 56
#define ST_BEGIN 72
// deflateFreqs byte offsets: litlen[DEFLATE_FIRST_LEN_SYM], offset[0].
#define FREQ_LEN 1028
#define FREQ_OFF 1152
// 2654435761 as an int32, the multiplier of fsHash.
#define FSMUL $-1640531535

// FSHASH4: r = fsHash(r) (of its low 32 bits).
#define FSHASH4(r) \
	IMUL3L FSMUL, r, r; \
	SHRL   $18, r

// FSHASH6: r = fsHashW(r, 16, fsHashMul6), the multiplier at mulk-24(SP).
#define FSHASH6(r) \
	SHLQ  $16, r; \
	IMULQ mulk-24(SP), r; \
	SHRQ  $50, r

// func fsLoopAsm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// BOUNDS: preconditions (kept by deflateCompressFastestSmall): fsMinInput <=
// len(in) <= fsMaxInput; 0 <= st.nextEmit <= st.s <= st.sLimit <= len(in) -
// fsInputMargin (mode 0; mode 1: st.s may be up to len(in), and st.s >= 2);
// 0 <= st.seq < fastSeqStoreLength; seqs has fastSeqStoreLength + 1 entries.
// Memory accesses:
// * in: as the Go loop: 8 bytes at s (s <= sLimit), 4 bytes at a candidate
//   t < s and the 8 bytes at t+4 and s+4 (s+12 <= len(in)), lzExtend's
//   words and bytes below s + maxLen <= len(in) and t + maxLen < s +
//   maxLen, the bytes before s and t while t > 0 and s > nextEmit, the
//   literals [nextEmit, s), and after a match ending at s < sLimit the 8
//   bytes at s-2 (s >= 4) and, after a miss there, at s+1 <= sLimit.
// * tbl: entries fsHash(...) < 2^14 (read, written).
// * freqs: litlen[0..255], litlen[257+length_slot] (length_slot <= 28),
//   offset[offset_slot] (offset_slot <= 29) (read, written).
// * seqs[seq..seq+1] (written; seq+1 <= fastSeqStoreLength).
// * The read-only tables deflateLengthSlot[4..258], deflateOffsetSlot[0..255].
// * st (read, written) and the 24-byte frame.
TEXT ·fsLoopAsm(SB), NOSPLIT, $24-56
	// The body starts 8 bytes past a 64-byte boundary (PCALIGN $64 also
	// aligns the function to 64), where it was measured. Left to the linker,
	// it moves by 32 bytes when earlier code of the package changes size,
	// which costs 1 to 2%. The padding is jumped over.
	JMP  fsbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090

fsbody:
#define FSSKIPLOG 5
#define FSHASH(r) FSHASH4(r)
#include "compress_fastest_small_loop_amd64.h"
#undef FSHASH

// func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// fsLoopAsm with the hash of 6 bytes (inputs above smallInputMax).
TEXT ·fsLoop6Asm(SB), NOSPLIT, $24-56
	// body 40 bytes past a 64-byte boundary, as above
	JMP  fs6body
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

fs6body:
	MOVQ $227718039650203, AX
	MOVQ AX, mulk-24(SP)
#define FSHASH(r) FSHASH6(r)
#include "compress_fastest_small_loop_amd64.h"
#undef FSHASH

// F2HASH: r = f2Hash(r), the multiplier at mulk-24(SP).
#define F2HASH(r) \
	SHLQ  $16, r; \
	IMULQ mulk-24(SP), r; \
	SHRQ  $48, r

// func f2LoopAsm(tbl *[1 << f2Order]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// The search loop of deflateCompressFast2 (compress_fast2.go): fsLoop6Asm
// with f2Hash, f2SkipLog and the insertions of that loop after a match.
//
// BOUNDS: as fsLoopAsm (st.count is 1), with these differences:
// * tbl: entries f2Hash(...) < 2^16 (read, written).
// * in, after a match [begin, s) with s < sLimit: the 12 bytes at each i
//   from begin + 2 in steps of 7 while i < s - 8 (i + 12 <= s + 3 <=
//   len(in)), and not the insertion of s-1. In mode 1, 0 <= st.begin <=
//   st.s.
// * The 32-byte frame.
TEXT ·f2LoopAsm(SB), NOSPLIT, $32-56
	MOVQ $227718039650203, AX
	MOVQ AX, mulk-24(SP)
#undef FSSKIPLOG
#define FSSKIPLOG 6
#define FS_L2
#define FSHASH(r) F2HASH(r)
#include "compress_fastest_small_loop_amd64.h"
#undef FSHASH
#undef FS_L2
