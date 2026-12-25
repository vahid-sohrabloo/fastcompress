//go:build amd64 && !appengine && !noasm && !purego && gc

// The per-position loop of deflate_compress_fastest of libdeflate v1.26
// lib/deflate_compress.c (Copyright 2016 Eric Biggers, MIT; see NOTICE), with
// ht_matchfinder_longest_match, ht_matchfinder_skip_bytes
// (lib/ht_matchfinder.h, HT_MATCHFINDER_BUCKET_SIZE == 2), lz_extend
// (lib/matchfinder_common.h), deflate_choose_literal / deflate_choose_match
// (gather_split_stats = false), ht_matchfinder_slide_window (the SSE2
// matchfinder_rebase) written in, as gcc -O2 forceinlines them. It runs only
// while at least DEFLATE_MAX_MATCH_LEN bytes remain, so max_len is 258 and
// nice_len fixed; the Go loop (compress_fastest.go) does the rest. Semantics
// are those of that Go loop, statement for statement.
//
// Preemption: fastestLoopAsm is NOSPLIT assembly, so the goroutine is not
// asynchronously preemptible while inside it. It returns at the block end,
// so one call handles at most FAST_SOFT_MAX_BLOCK_LENGTH + MIN_BLOCK_LENGTH -
// 1 (70534) positions (choose_max_block_end extends the last block of the
// input up to that), usually at most 65535 or 8192 matches. BP is free to
// use: the frame is non-empty, so the assembler saves BP in the prologue and
// restores it before RET.
//
// Register use:
//   DI  pf (ht_mf at 0, sequences at SEQ_OFF)   R9  freqs (litlen, offset)
//   BX  in_next                                 R13 in_cur_base
//   R14 in_end - DEFLATE_MAX_MATCH_LEN          R8  seq (&sequences[i])
//   R10 next_hash                               R11 nice_len
//   R15 cutoff (search), scratch (match/skip)   CX  cur_pos / seq4 / pos
//   AX  hash (bucket index), scratch            DX  node, matchptr / best match
//   R12 second node, then its matchptr          SI  length
//   BP  seq->litrunlen_and_length (the literal run length; stored at a
//       match and on return)
// Locals: blockend-8(SP) = &in[in_max_block_end], seqend-16(SP) =
// &sequences[FAST_SEQ_STORE_LENGTH].
// Not as gcc compiles it: the literal run length is counted in a register
// instead of in the sequence (2-4% faster on Silesia files with many
// literals, EPYC 9454P).
// As gcc does, the buckets are indexed by the hash itself (no mask: it is <
// 2^15), bucket[0] is loaded zero-extended (MOVWLZX) and compared with the
// cutoff in 16 bits (CMPW: both are mf_pos_t), and only a node in range is
// sign-extended for the match pointer; with the mask, the LEAQ and a
// sign-extending load before that compare the loop was 4-6% slower (T17.1).

#include "textflag.h"

// fastestState byte offsets (asserted in compress_fastest_amd64.go).
#define SEQ_OFF 131072
#define SEQ_END 196608
// deflateFreqs byte offsets: litlen[DEFLATE_FIRST_LEN_SYM], offset[0].
#define FREQ_LEN 1028
#define FREQ_OFF 1152

// SLIDE rebases the 65536 hash_tab entries at DI (PADDSW of 0x8000, 64 bytes
// per iteration); clobbers AX, DX, X0-X4. lbl is a unique loop label.
#define SLIDE(lbl) \
	MOVL   $0x80008000, AX; \
	MOVQ   AX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $2048, AX; \
lbl: \
	MOVOU  (DX), X0; \
	MOVOU  16(DX), X1; \
	MOVOU  32(DX), X2; \
	MOVOU  48(DX), X3; \
	PADDSW X4, X0; \
	PADDSW X4, X1; \
	PADDSW X4, X2; \
	PADDSW X4, X3; \
	MOVOU  X0, (DX); \
	MOVOU  X1, 16(DX); \
	MOVOU  X2, 32(DX); \
	MOVOU  X3, 48(DX); \
	ADDQ   $64, DX; \
	DECL   AX; \
	JNZ    lbl

// func fastestLoopAsm(pf *fastestState, freqs *deflateFreqs, in []byte, st *fastestLoopState)
//
// BOUNDS: preconditions (kept by deflateCompressFastest): len(in) - st.inNext
// >= 258; 0 <= st.inNext - st.inCurBase <= 32768; st.inNext < st.inMaxBlockEnd
// <= len(in); 0 <= st.seq < 8192; st.niceLen <= 258; every hash_tab entry > the
// cutoff of the current position is a position p (relative to st.inCurBase) of
// this buffer with 0 <= inCurBase + p < inNext. The loop runs only while
// inNext <= len(in) - 258 (checked before every position).
// Memory accesses:
// * in: per position the 4 bytes at inNext and at inNext+1 (< inNext+258); for
//   a candidate m = inCurBase + node (0 <= m < inNext): 4 bytes at m, 8 bytes
//   at m+4 / inNext+4, lz_extend's 8-byte words at m+n / inNext+n only while
//   n+8 <= 258 and single bytes at n < 258, and for the second candidate the 4
//   bytes at m+len-3 / inNext+len-3 with 4 <= len < nice_len <= 258: so only
//   [m, m+258) and [inNext, inNext+258), inside in. A literal reads in[inNext].
//   A skip (only if inNext+len+5 <= len(in)) reads the 4 bytes at inNext+2+i,
//   i < len-1, all before inNext+len+4 < len(in).
// * pf: C's two prefetchw (ht_matchfinder_longest_match: the next position's
//   bucket; ht_matchfinder_skip_bytes: the bucket after the skip) as
//   PREFETCHT0 of hash_tab[next_hash], next_hash = lz_hash >> 17 < 2^15 (inside
//   the table; a prefetch never faults anyway);
//   hash_tab buckets hash * 4 bytes + [0, 4) (read, written; hash < 2^15:
//   st.nextHash is masked on entry, every later hash is an lz_hash >> 17) and
//   the slide over bytes [0, 131072) (read, written); sequences[seq..seq+1]
//   (written; seq+1 <= 8192, the 8193-entry array's last index, because the
//   loop stops once seq reaches 8192).
// * freqs: litlen[0..255] and litlen[257+length_slot] (length_slot <= 28),
//   offset[offset_slot] (offset_slot <= 29) (read, written). The read-only
//   tables deflateLengthSlot[3..258] and deflateOffsetSlot[0..255].
// * st (read, written) and the 16-byte frame.
// C: deflate_compress_fastest (the inner loop of a block)
TEXT ·fastestLoopAsm(SB), NOSPLIT, $16-48
	// The body starts 40 bytes past a 64-byte boundary (PCALIGN $64 also
	// aligns the function to 64), where it was measured. Left to the linker,
	// it moves by 32 bytes when earlier code of the package changes size,
	// which costs 1 to 2%. The padding is jumped over.
	JMP  flbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

flbody:
#define HTORD 15
#include "compress_fastest_loop_amd64.h"
#undef HTORD

// fastestLoopNAsm (N = 11..14) is fastestLoopAsm with hash order N (not in
// C: SetSmallInputTuning, small_input.go).
TEXT ·fastestLoop11Asm(SB), NOSPLIT, $16-48
	// body 8 bytes past a 64-byte boundary, as above
	JMP  flbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090

flbody:
#define HTORD 11
#include "compress_fastest_loop_amd64.h"
#undef HTORD

TEXT ·fastestLoop12Asm(SB), NOSPLIT, $16-48
	// body 40 bytes past a 64-byte boundary, as above
	JMP  flbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

flbody:
#define HTORD 12
#include "compress_fastest_loop_amd64.h"
#undef HTORD

TEXT ·fastestLoop13Asm(SB), NOSPLIT, $16-48
	// body 8 bytes past a 64-byte boundary, as above
	JMP  flbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090

flbody:
#define HTORD 13
#include "compress_fastest_loop_amd64.h"
#undef HTORD

TEXT ·fastestLoop14Asm(SB), NOSPLIT, $16-48
	// body 40 bytes past a 64-byte boundary, as above
	JMP  flbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

flbody:
#define HTORD 14
#include "compress_fastest_loop_amd64.h"
#undef HTORD
