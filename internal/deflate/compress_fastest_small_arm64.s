//go:build arm64 && !appengine && !noasm && !purego && gc

// The search loops of deflateCompressFastestSmall
// (compress_fastest_small.go) and deflateCompressFast2 (compress_fast2.go) in
// assembly: the labeled loop "outer" of one segment, as in
// compress_fastest_small_amd64.s, with fsHashW, fsValid, lzExtend and
// deflateGetOffsetSlot written in. Not a port.
//
// Preemption: NOSPLIT assembly; a loop returns at the end of a segment (at
// most fsSegmentLength + minBlockLength positions) or when the sequence store
// is full.
//
// Register use:
//   R0 tbl            R1 freqs         R2 &seqs[seq]
//   R3 &in[0]         R4 len(in)       R5 base
//   R6 s              R7 nextEmit      R8 cv (search) / l (match)
//   R9 sLimit         R10 the hash multiplier
//   R11 &seqs[fastSeqStoreLength]      R19 deflateOffsetSlot
//   R20 deflateLengthSlot              R21 count
//   R22 matched       R23 begin (f2)   R24 st
//   R12-R15, R17, R25, R26 scratch

#include "textflag.h"

// fsLoopState byte offsets (asserted in compress_fastest_small_arm64.go).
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
// * st (read, written).
#define EMIT_COUNT
#define EMIT_OSLOT R19
#define EMIT_LSLOT R20
#define FSSKIPLOG 5
#define FSHASH(x, r) \
	MULW R10, x, r; \
	LSRW $18, r, r
TEXT ·fsLoopAsm(SB), NOSPLIT, $0-56
	MOVW $-1640531535, R10        // fsHashMul4 as an int32
#include "compress_fastest_small_loop_arm64.h"
#undef FSHASH

// func fsLoop6Asm(tbl *[1 << fsOrder]uint32, freqs *deflateFreqs, seqs *deflateSequence, in []byte, st *fsLoopState)
//
// fsLoopAsm with the hash of 6 bytes (inputs above smallInputMax): (u << 16)
// * fsHashMul6 is u * (fsHashMul6 << 16).
#define FSHASH(x, r) \
	MUL R10, x, r; \
	LSR $50, r, r
TEXT ·fsLoop6Asm(SB), NOSPLIT, $0-56
	MOVD $-3523014627193847808, R10 // fsHashMul6 << 16
#include "compress_fastest_small_loop_arm64.h"
#undef FSHASH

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
#undef FSSKIPLOG
#define FSSKIPLOG 6
#define FS_L2
#define FSHASH(x, r) \
	MUL R10, x, r; \
	LSR $48, r, r
TEXT ·f2LoopAsm(SB), NOSPLIT, $0-56
	MOVD $-3523014627193847808, R10 // fsHashMul6 << 16
#include "compress_fastest_small_loop_arm64.h"
