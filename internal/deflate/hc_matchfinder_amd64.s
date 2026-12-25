//go:build amd64 && !appengine && !noasm && !purego && gc

// hc_matchfinder_longest_match of libdeflate v1.26 lib/hc_matchfinder.h
// (Copyright 2016 Eric Biggers, MIT; see NOTICE), the UNALIGNED_ACCESS_IS_FAST
// branch, with lz_extend (lib/matchfinder_common.h) and the window slide
// (hc_matchfinder_slide_window = matchfinder_rebase of the whole struct,
// lib/x86/matchfinder_impl.h matchfinder_rebase_sse2) written in, as gcc -O2
// forceinlines them into deflate_compress_greedy and
// deflate_compress_lazy_generic, and the per-position loops of those two
// (greedyLoopAsm, lazyLoopAsm) around it. The prefetchw calls
// are PREFETCHT0, the instruction libdeflate's x86-64 build emits for them
// (no -mprfchw). Semantics are those of hcMatchfinder.longestMatch (the Go
// reference, statement for statement).
//
// BP: hcLongestMatchAsmForTest, hcLongestMatch258AsmForTest, greedyLoopAsm
// and lazyLoopAsm use BP as a general register (next_hashes[1]). Their
// frames make the assembler save the caller's BP on entry and restore it at
// RET, so Go code never sees a changed BP; but while one of them runs BP is
// not a frame pointer, and a frame-pointer unwinder (perf, the execution
// tracer) that samples inside it sees a bad stack.
//
// Preemption: the routines are NOSPLIT assembly, so the goroutine is not
// asynchronously preemptible while inside one. Bound per call: greedyLoopAsm
// and lazyLoopAsm return to Go after at most 2 * MIN_BLOCK_LENGTH + 512
// (about 10500) positions, in steady state after at most 512:
// ready_to_check_block holds once the block has MIN_BLOCK_LENGTH bytes, at
// least MIN_BLOCK_LENGTH bytes remain and NUM_OBSERVATIONS_PER_BLOCK_CHECK
// (512) observations, one per position, are new; within MIN_BLOCK_LENGTH of
// the input end they run to its end; lazyLoopAsm also returns at
// each min_len recalculation. Each position does at most three search
// walks of at most max_search_depth nodes and at most one window slide of the
// 256 KiB matchfinder.
//
// The search is the HCSEARCH macro (HCSEARCH258 in greedyLoopAsm), expanded
// in place at each search of the two loops and once in each of their
// Go-callable test entries, hcLongestMatchAsmForTest and
// hcLongestMatch258AsmForTest (no production caller). Its registers:
//   DI  mf                     BX  strptr (&in[inNext])
//   R13 &in[*inBase] (C in_base, advanced by a slide)
//   R15 cutoff (sign-extended mf_pos_t)
//   R12 depth_remaining        R10 best_len
//   R11 next_hashes[0]         R8  best_matchptr
//   BP  next_hashes[1]         SI  seq4 (first 4 bytes)
//   AX  cur_node4              DX  matchptr
//   R14 the 4 bytes at strptr+best_len-3, and lz_extend's scratch (word,
//       max_len): a candidate that does not beat best_len (best_len >= 4
//       then) reloads it at the label rl before the walk goes on
//   CX  lz_extend length
// R9 is left alone (greedyLoopAsm and lazyLoopAsm keep their sequence pointer
// there across positions).
// AX holds a node as a signed mf_pos_t: sign-extended from the hash4 bucket,
// in the chain walks the low 16 bits of the zero-extending MOVWLZX load of
// next_tab (gcc's movzwl; a sign-extending load is a cycle slower on the
// walk's load-to-load chain), compared with the cutoff in 16 bits (CMPW, as
// gcc's cmp %si,%ax) and sign-extended into DX for the match pointer.
// max_len and nice_len are memory operands (the macro arguments ML / NL; a
// constant 258 in HCSEARCH258). Keeping next_hashes in R11 / BP across the
// loops' positions, as gcc does in deflate_compress_greedy and
// deflate_compress_lazy_generic, instead of in the frame, made levels 2..9
// 1-9% faster, the MOVWLZX walk loads another 0-8% (T17.1).

#include "textflag.h"

// struct hcMatchfinder byte offsets (asserted in hc_matchfinder_amd64.go).
#define HASH4_OFF 65536
#define NEXT_OFF 196608

// The hash orders of HCSEARCH and HCSEARCH258: HC_MATCHFINDER_HASH3_ORDER /
// HASH4_ORDER, except in the small-input variants of greedyLoopAsm (see
// small_input.go), which redefine them.
#define HC3ORD 15
#define HC4ORD 16

// HCCUT sets the cutoff (R15) of a search at cur_pos (CX): HCCUTWIN, cur_pos -
// MATCHFINDER_WINDOW_SIZE as a sign-extended mf_pos_t. The biased loops
// (matchfinder_bias.go) redefine it.
#define HCCUTWIN \
	LEAL    -0x8000(CX), R15; \
	MOVWQSX R15, R15
#define HCCUT HCCUTWIN

// The hash3 parts of a search: the load of the bucket's node (R14), the
// store of cur_pos, the next hash (R11, from the bytes in CX) in two parts,
// its prefetch, and the exit when the node is out of range. The loops
// without hash3 (hc_nohash3.go) are built with them empty and HC3ON
// undefined (hc_nohash3_amd64.h; hc_hash3_amd64.h defines them again).
#define HC3LOAD1 MOVWQSX (DI)(R11*2), R14
#define HC3STORE1 MOVW CX, (DI)(R11*2)
#define HC3HASHA1 \
	MOVL    CX, R11; \
	ANDL    $0xFFFFFF, R11; \
	IMUL3L  $0x1E35A7BD, R11, R11
#define HC3HASHB1 SHRL $(32-HC3ORD), R11
#define HC3PREF1 PREFETCHT0 (DI)(R11*2)
#define HC3GATE1(ot) \
	CMPQ R14, R15; \
	JLE  ot
#define HC3LOAD HC3LOAD1
#define HC3STORE HC3STORE1
#define HC3HASHA HC3HASHA1
#define HC3HASHB HC3HASHB1
#define HC3PREF HC3PREF1
#define HC3GATE(ot) HC3GATE1(ot)
#define HC3ON

// HCSEARCH(ML, NL, ns, sl, c4, l4, hv, nb, l5, n5, cd, e8, e1, d24, d16, d8,
// dd, ed, rl, ot): hc_matchfinder_longest_match written in where it is used (as
// gcc forceinlines it), with the registers listed above except that
// next_hashes[0] / next_hashes[1] are in R11 / BP (gcc keeps them in two
// registers across the compressors' loops) and max_len / nice_len are read
// at the operands ML / NL; R11 and BP are < 2^15 / < 2^16 on entry and are
// replaced by the next hashes (lz_hash results, so the same bounds hold) with
// no masking. It ends at the label ot. The other arguments are the labels
// of one expansion (unique per TEXT): ns noslide, sl the slide loop, c4 the
// length 4 check, l4 the length 4 chain walk, hv a known match of length >= 4,
// nb a new best length, l5 / n5 the chain walk for longer matches, cd a
// candidate, e8 / e1 lz_extend's 8-byte and 1-byte steps, d24 / d16 / d8 / dd
// the first differing word, ed the extended length, rl the R14 reload. In
// order: the slide at cur_pos == MATCHFINDER_WINDOW_SIZE (PADDSW of 0x8000
// over the struct), the cutoff, the max_len < 5 exit, the bucket insertion
// (hash3_tab, hash4_tab, next_tab), the next hashes with their prefetches,
// the length 3 check, the length 4 walk, then the walk for longer matches
// with lz_extend (32 bytes, then 8, then 1 at a time; its TZCNTQ runs only on
// a nonzero XOR word, for which TZCNT (REP BSF) and BSF give the same result,
// so the encoding is correct on CPUs without BMI1 too). The chain-walk loop
// heads are 32-byte aligned (PCALIGN). Its accesses are listed in the BOUNDS
// block of hcLongestMatchAsmForTest.
#define HCSEARCH(ML, NL, ns, sl, c4, l4, hv, nb, l5, n5, cd, e8, e1, d24, d16, d8, dd, ed, rl, ot) \
	MOVQ BX, CX; \
	SUBQ R13, CX; \
	CMPL CX, $0x8000; \
	JNE  ns; \
	MOVL   $0x80008000, DX; \
	MOVQ   DX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $4096, CX; \
sl: \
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
	DECL   CX; \
	JNZ    sl; \
	ADDQ   $0x8000, R13; \
	XORL   CX, CX; \
ns: \
	MOVQ    BX, R8; \
	HCCUT; \
	CMPL    ML, $5; \
	JB      ot; \
	HC3LOAD; \
	MOVWQSX HASH4_OFF(DI)(BP*2), AX; \
	HC3STORE; \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	ANDL    $0x7FFF, CX; \
	MOVW    AX, NEXT_OFF(DI)(CX*2); \
	MOVL    1(BX), CX; \
	HC3HASHA; \
	IMUL3L  $0x1E35A7BD, CX, BP; \
	HC3HASHB; \
	SHRL    $(32-HC4ORD), BP; \
	HC3PREF; \
	PREFETCHT0 HASH4_OFF(DI)(BP*2); \
	CMPL R10, $4; \
	JAE  hv; \
	HC3GATE(ot); \
	MOVL (BX), SI; \
	CMPL R10, $3; \
	JAE  c4; \
	MOVL (R13)(R14*1), DX; \
	XORL SI, DX; \
	ANDL $0xFFFFFF, DX; \
	JNZ  c4; \
	MOVL $3, R10; \
	LEAQ (R13)(R14*1), R8; \
c4: \
	CMPQ AX, R15; \
	JLE  ot; \
	PCALIGN $32; \
l4: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL    (DX), SI; \
	JEQ     cd; \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l4; \
	JMP     ot; \
hv: \
	CMPQ AX, R15; \
	JLE  ot; \
	CMPL R10, NL; \
	JAE  ot; \
	MOVL (BX), SI; \
nb: \
	MOVL -3(BX)(R10*1), R14; \
	PCALIGN $32; \
l5: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL -3(DX)(R10*1), R14; \
	JNE  n5; \
	CMPL (DX), SI; \
	JEQ  cd; \
n5: \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l5; \
	JMP     ot; \
rl: \
	MOVL -3(BX)(R10*1), R14; \
	JMP  n5; \
cd: \
	MOVL $4, CX; \
	MOVL ML, R14; \
	SUBL CX, R14; \
	CMPL R14, $32; \
	JB   e8; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	MOVQ 8(DX)(CX*1), R14; \
	XORQ 8(BX)(CX*1), R14; \
	JNZ  d8; \
	MOVQ 16(DX)(CX*1), R14; \
	XORQ 16(BX)(CX*1), R14; \
	JNZ  d16; \
	MOVQ 24(DX)(CX*1), R14; \
	XORQ 24(BX)(CX*1), R14; \
	JNZ  d24; \
	ADDL $32, CX; \
e8: \
	LEAL 8(CX), R14; \
	CMPL R14, ML; \
	JA   e1; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	ADDL $8, CX; \
	JMP  e8; \
e1: \
	CMPL    CX, ML; \
	JAE     ed; \
	MOVBLZX (DX)(CX*1), R14; \
	CMPB    R14, (BX)(CX*1); \
	JNE     ed; \
	INCL    CX; \
	JMP     e1; \
d24: \
	ADDL $8, CX; \
d16: \
	ADDL $8, CX; \
d8: \
	ADDL $8, CX; \
dd: \
	TZCNTQ R14, R14; \
	SHRL   $3, R14; \
	ADDL   R14, CX; \
ed: \
	CMPL CX, R10; \
	JBE  rl; \
	MOVL CX, R10; \
	MOVQ DX, R8; \
	CMPL R10, NL; \
	JAE  ot; \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     nb; \
ot:

// HCSEARCH258(NL, labels...): HCSEARCH for max_len = 258 (greedyLoopAsm,
// where max_len is fixed), with next_hashes[0] / next_hashes[1] in R11 / BP
// (gcc keeps them in two registers across deflate_compress_greedy's loop) and
// nice_len at the operand NL; R11 and BP are < 2^15 / < 2^16 on entry and are
// replaced by the next hashes (lz_hash results, so the same bounds hold) with
// no masking. max_len is the constant 258 (no max_len < 5 exit, lz_extend
// always starts with the 32-byte step), as gcc folds it into
// deflate_compress_greedy. Same accesses as HCSEARCH. HC3ORD / HC4ORD are
// the hash orders (15 / 16, HC_MATCHFINDER_HASH3_ORDER / HASH4_ORDER, except
// in the small-input variants of greedyLoopAsm, see small_input.go): the
// hashes are < 2^HC3ORD / 2^HC4ORD.
#define HCSEARCH258(NL, ns, sl, c4, l4, hv, nb, l5, n5, cd, e8, e1, d24, d16, d8, dd, ed, rl, ot) \
	MOVQ BX, CX; \
	SUBQ R13, CX; \
	CMPL CX, $0x8000; \
	JNE  ns; \
	MOVL   $0x80008000, DX; \
	MOVQ   DX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $4096, CX; \
sl: \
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
	DECL   CX; \
	JNZ    sl; \
	ADDQ   $0x8000, R13; \
	XORL   CX, CX; \
ns: \
	MOVQ    BX, R8; \
	HCCUT; \
	HC3LOAD; \
	MOVWQSX HASH4_OFF(DI)(BP*2), AX; \
	HC3STORE; \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	ANDL    $0x7FFF, CX; \
	MOVW    AX, NEXT_OFF(DI)(CX*2); \
	MOVL    1(BX), CX; \
	HC3HASHA; \
	IMUL3L  $0x1E35A7BD, CX, BP; \
	HC3HASHB; \
	SHRL    $(32-HC4ORD), BP; \
	HC3PREF; \
	PREFETCHT0 HASH4_OFF(DI)(BP*2); \
	CMPL R10, $4; \
	JAE  hv; \
	HC3GATE(ot); \
	MOVL (BX), SI; \
	CMPL R10, $3; \
	JAE  c4; \
	MOVL (R13)(R14*1), DX; \
	XORL SI, DX; \
	ANDL $0xFFFFFF, DX; \
	JNZ  c4; \
	MOVL $3, R10; \
	LEAQ (R13)(R14*1), R8; \
c4: \
	CMPQ AX, R15; \
	JLE  ot; \
	PCALIGN $32; \
l4: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL    (DX), SI; \
	JEQ     cd; \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l4; \
	JMP     ot; \
hv: \
	CMPQ AX, R15; \
	JLE  ot; \
	CMPL R10, NL; \
	JAE  ot; \
	MOVL (BX), SI; \
nb: \
	MOVL -3(BX)(R10*1), R14; \
	PCALIGN $32; \
l5: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL -3(DX)(R10*1), R14; \
	JNE  n5; \
	CMPL (DX), SI; \
	JEQ  cd; \
n5: \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l5; \
	JMP     ot; \
rl: \
	MOVL -3(BX)(R10*1), R14; \
	JMP  n5; \
cd: \
	MOVL $4, CX; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	MOVQ 8(DX)(CX*1), R14; \
	XORQ 8(BX)(CX*1), R14; \
	JNZ  d8; \
	MOVQ 16(DX)(CX*1), R14; \
	XORQ 16(BX)(CX*1), R14; \
	JNZ  d16; \
	MOVQ 24(DX)(CX*1), R14; \
	XORQ 24(BX)(CX*1), R14; \
	JNZ  d24; \
	ADDL $32, CX; \
e8: \
	LEAL 8(CX), R14; \
	CMPL R14, $258; \
	JA   e1; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	ADDL $8, CX; \
	JMP  e8; \
e1: \
	CMPL    CX, $258; \
	JAE     ed; \
	MOVBLZX (DX)(CX*1), R14; \
	CMPB    R14, (BX)(CX*1); \
	JNE     ed; \
	INCL    CX; \
	JMP     e1; \
d24: \
	ADDL $8, CX; \
d16: \
	ADDL $8, CX; \
d8: \
	ADDL $8, CX; \
dd: \
	TZCNTQ R14, R14; \
	SHRL   $3, R14; \
	ADDL   R14, CX; \
ed: \
	CMPL CX, R10; \
	JBE  rl; \
	MOVL CX, R10; \
	MOVQ DX, R8; \
	CMPL R10, NL; \
	JAE  ot; \
	ANDL    $0x7FFF, AX; \
	MOVWLZX NEXT_OFF(DI)(AX*2), AX; \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     nb; \
ot:

// func hcLongestMatchAsmForTest(mf *hcMatchfinder, in []byte, inBase *int, inNext int,
//	bestLen, maxLen, niceLen, maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32)
//
// The HCSEARCH expansion of lazyLoopAsm, expanded here once: the next_hashes
// words are loaded into R11 / BP (masked to their tables, the macro's entry
// condition), max_len / nice_len are the maxLen / niceLen argument slots, and
// the next hashes are stored back. In: DI mf, BX strptr, R13 in_base, R10
// best_len, R12 max_search_depth; out R10 the length, R8 the best match
// pointer (strptr if none), R13 the in_base after a slide.
//
// BOUNDS: preconditions (those under which the Go reference does not panic;
// the callers keep them by construction): max_len <= len(in) - inNext;
// nice_len <= max_len; 0 <= strptr - in_base <= 32768; every
// hash3Tab/hash4Tab/nextTab entry reachable from the buckets that is > cutoff
// is a position p (relative to in_base, after the slide) of this buffer with
// in <= in_base + p < strptr.
// Memory accesses:
// * mf (the 262144-byte struct): the slide reads and writes bytes [0, 262144)
//   (4096 iterations of 64 bytes); hash3Tab[R11] and hash4Tab[BP] (read and
//   written; R11 < 2^15 and BP < 2^16 by the entry condition), nextTab[curPos
//   & 0x7FFF] (written), nextTab[node & 0x7FFF] (read). The next hashes are
//   lz_hash results (a 32-bit product shifted right by 17 / 16), so R11 <
//   2^15 and BP < 2^16 hold again at the end. The two PREFETCHT0 touch
//   hash3Tab[R11] / hash4Tab[BP] with those new values; a prefetch never
//   faults anyway.
// * in, only when max_len >= 5: the 4 bytes at strptr+1 (<= strptr+max_len)
//   and at strptr (seq4); for a candidate m = in_base + node (node > cutoff,
//   so m < strptr by the precondition): 4 bytes at m (length 3 and 4 checks,
//   the 24-bit compare masks the 4th byte, m+3 < strptr+max_len), 4 bytes at
//   m+best_len-3 and at strptr+best_len-3 with 4 <= best_len < nice_len <=
//   max_len (so they end at most at +max_len); lz_extend reads 8 bytes at m+n
//   and strptr+n only while n+8 <= max_len, then single bytes at n < max_len.
//   So in is read only in [m, m+max_len) with m >= &in[0] and [strptr,
//   strptr+max_len).
// Also (this entry) nextHashes[0..1] and *inBase (read, written back), the
// arguments and the 8-byte frame (the assembler's BP save: BP holds
// next_hashes[1], a general register, not a frame pointer, while inside: see
// the file header).
// C: hc_matchfinder_longest_match (+ lz_extend, hc_matchfinder_slide_window)
TEXT ·hcLongestMatchAsmForTest(SB), NOSPLIT, $8-80
	MOVQ mf+0(FP), DI
	MOVQ in_base+8(FP), R9
	MOVQ inBase+32(FP), AX
	MOVQ inNext+40(FP), BX
	ADDQ R9, BX
	MOVQ (AX), R13
	ADDQ R9, R13
	MOVL bestLen+48(FP), R10
	MOVL maxSearchDepth+60(FP), R12
	MOVQ nextHashes+64(FP), SI
	MOVL 0(SI), R11
	ANDL $0x7FFF, R11
	MOVL 4(SI), BP
	ANDL $0xFFFF, BP
	HCSEARCH(maxLen+52(FP), niceLen+56(FP), hns, hsl, hc4, hl4, hhv, hnb, hl5, hn5, hcd, he8, he1, hd24, hd16, hd8, hdd, hed, hrl, hout)
	MOVQ nextHashes+64(FP), SI
	MOVL R11, 0(SI)
	MOVL BP, 4(SI)
	MOVQ in_base+8(FP), R9
	SUBQ R9, R13
	MOVQ inBase+32(FP), AX
	MOVQ R13, (AX)           // *in_base_p (changed only by a slide)
	SUBQ R8, BX              // offset = in_next - best_matchptr
	MOVL R10, length+72(FP)
	MOVL BX, offset+76(FP)
	RET

// func hcLongestMatch258AsmForTest(mf *hcMatchfinder, in []byte, inBase *int, inNext int,
//	bestLen, niceLen, maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32)
//
// The HCSEARCH258 expansion of greedyLoopAsm, expanded here once: the
// next_hashes words are loaded into R11 / BP (masked to their tables, the
// macro's entry condition), nice_len is the niceLen argument slot, and the
// next hashes are stored back.
//
// BOUNDS: hcLongestMatchAsmForTest's with max_len = 258 (so 258 <= len(in) -
// inNext and niceLen <= 258; in_base = &in[*inBase], strptr = &in[inNext]),
// plus nextHashes[0..1] and *inBase (read, written back), the arguments and
// the 8-byte frame (the assembler's BP save: BP holds next_hashes[1], a
// general register, not a frame pointer, while inside: see the file header).
// C: hc_matchfinder_longest_match (max_len 258, as in deflate_compress_greedy)
TEXT ·hcLongestMatch258AsmForTest(SB), NOSPLIT, $8-80
	MOVQ mf+0(FP), DI
	MOVQ in_base+8(FP), R9
	MOVQ inBase+32(FP), AX
	MOVQ inNext+40(FP), BX
	ADDQ R9, BX
	MOVQ (AX), R13
	ADDQ R9, R13
	MOVL bestLen+48(FP), R10
	MOVL maxSearchDepth+56(FP), R12
	MOVQ nextHashes+64(FP), SI
	MOVL 0(SI), R11
	ANDL $0x7FFF, R11
	MOVL 4(SI), BP
	ANDL $0xFFFF, BP
	HCSEARCH258(niceLen+52(FP), xns, xsl, xc4, xl4, xhv, xnb, xl5, xn5, xcd, xe8, xe1, xd24, xd16, xd8, xdd, xed, xrl, xout)
	MOVQ nextHashes+64(FP), SI
	MOVL R11, 0(SI)
	MOVL BP, 4(SI)
	MOVQ in_base+8(FP), R9
	SUBQ R9, R13
	MOVQ inBase+32(FP), AX
	MOVQ R13, (AX)           // *in_base_p (changed only by a slide)
	SUBQ R8, BX              // offset = in_next - best_matchptr
	MOVL R10, length+72(FP)
	MOVL BX, offset+76(FP)
	RET

// greedyState byte offsets (asserted in hc_matchfinder_amd64.go):
// sequences[0] and sequences[SEQ_STORE_LENGTH]. deflateFreqs:
// litlen[DEFLATE_FIRST_LEN_SYM] and offset[0]. blockSplitStats:
// new_observations[NUM_LITERAL_OBSERVATION_TYPES] and num_new_observations.
#define GSEQ_OFF 262144
#define GSEQ_END 662144
#define FREQ_LEN 1028
#define FREQ_OFF 1152
#define OBS_MATCH 32
#define OBS_NUM 80

// HCSLIDE rebases the whole hc_matchfinder at DI (as HCSEARCH's slide);
// clobbers DX, R9, X0-X4. lbl is a unique loop label.
#define HCSLIDE(lbl) \
	MOVL   $0x80008000, DX; \
	MOVQ   DX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $4096, R9; \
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
	DECL   R9; \
	JNZ    lbl

// func greedyLoopAsm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte,
//	st *greedyLoopState)
//
// The per-position loop of deflate_compress_greedy (lib/deflate_compress.c):
// hc_matchfinder_longest_match (HCSEARCH258, best_len min_len - 1, max_len 258,
// nice_len, max_search_depth), the literal / match choice,
// deflate_choose_literal / deflate_choose_match with gather_split_stats
// (observe_literal / observe_match) and hc_matchfinder_skip_bytes. While at
// least DEFLATE_MAX_MATCH_LEN bytes remain max_len is 258 (HCSEARCH258);
// within the last 257 bytes adjust_max_and_nice_len gives max_len = in_end -
// in_next and nice_len = min(nice_len, max_len), and the search is HCSEARCH
// with them. It returns after the first position at which in_next >=
// in_max_block_end, seq reaches SEQ_STORE_LENGTH or ready_to_check_block holds
// (the Go loop then runs should_end_block's do_end_block_check). Semantics
// are those of the Go loop of deflateCompressGreedy.
// Registers across positions: DI pg, BX in_next, R13 in_cur_base, R11 / BP
// next_hashes[0] / [1] (as gcc keeps them; BP as a general register, not a
// frame pointer: see the file header), R9 the sequence pointer (the searches
// leave it alone; it is spilled to seqp-8(SP) around the match skip, which
// uses R9, and stored to st only on exit); the rest of
// the state is in the frame (C keeps most of it in memory too), and the
// search clobbers every other register.
//
// BOUNDS: preconditions (kept by deflateCompressGreedy): 0 <= st.inNext -
// st.inCurBase <= 32768; st.inBlockBegin <= st.inNext <
// st.inMaxBlockEnd <= len(in); 0 <= st.seq < 50000; 1 <= st.minLen <= 258;
// st.niceLen <= 258; the matchfinder invariant of hcLongestMatchAsmForTest's
// BOUNDS. st.nextHash3 / st.nextHash4 are masked to HC3ORD / HC4ORD bits on
// entry (HCSEARCH258's entry condition; the identity for the lz_hash values Go
// passes). The search is HCSEARCH258 (max_len 258) only while in_next <=
// len(in) - 258 (checked before each position), else HCSEARCH with max_len =
// len(in) - in_next >= 1 (in_next < in_max_block_end <= len(in)) and nice_len
// <= max_len, so both read only inside in (hcLongestMatchAsmForTest's
// BOUNDS).
// Other accesses: a literal reads in[in_next]; a skip (only if in_next +
// length + 5 <= len(in)) reads the 4 bytes at in_next+2+i, i < length-1, all
// before in_next+length+4 < len(in), and writes hash3Tab/hash4Tab at masked
// indexes (< 2^HC3ORD / 2^HC4ORD) and nextTab at cur_pos <= 0x7FFF (not
// masked: cur_pos = in_next - in_cur_base <= 32768 per the entry invariant,
// and a slide resets it to 0 before a store at 0x8000; a slide rebases bytes
// [0, 262144) of pg); sequences[seq]
// and [seq+1] (seq+1 <= 50000, the last index of the 50001-entry array: the
// loop stops once seq reaches 50000); freqs.litlen[0..255],
// litlen[257+length_slot <= 285], offset[offset_slot <= 29];
// stats.new_observations[0..9] and num_new_observations; the slot tables
// deflateLengthSlot[3..258], deflateOffsetSlot[0..255]; st; the 96-byte frame.
// C: deflate_compress_greedy (the inner loop of a block)
TEXT ·greedyLoopAsm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"

// greedyLoopNoH3Asm is greedyLoopAsm without hash3 (hc_nohash3.go): for a
// block with a minimum match length of 4 or more, where hash3_tab is not
// read, written or prefetched and st.nextHash3 is left as it is.
#include "hc_nohash3_amd64.h"
TEXT ·greedyLoopNoH3Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#include "hc_hash3_amd64.h"

// greedyLoopBiasAsm is greedyLoopAsm for a biased run (matchfinder_bias.go):
// the cutoff is the same at every position, the bias - 1 (-st.inCurBase - 1,
// kept in the frame), so the hash table entries below the bias, left by
// earlier runs, are out of range like MATCHFINDER_INITVAL. cur_pos stays
// below MATCHFINDER_WINDOW_SIZE: the window never slides. The input is too
// short for a block split (hcBiasMax), so no block split statistics are
// gathered (NOBLOCKSPLIT). greedyLoopBiasNoH3Asm is the same without hash3.
// BOUNDS: those of greedyLoopAsm with st.inCurBase = -bias, 0 <= bias and
// bias + len(in) <= 32768: cur_pos = bias + in_next < 32768 at every
// insertion; in_cur_base (R13) is below the input and is only added to nodes
// above the cutoff, bias + p for a position p of this run.
#define HCBIAS
#define NOBLOCKSPLIT
#undef HCCUT
#define HCCUT MOVQ cutoff-96(SP), R15
TEXT ·greedyLoopBiasAsm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#include "hc_nohash3_amd64.h"
TEXT ·greedyLoopBiasNoH3Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#include "hc_hash3_amd64.h"
#undef HCBIAS
#undef NOBLOCKSPLIT
#undef HCCUT
#define HCCUT HCCUTWIN
#undef HC3ORD
#undef HC4ORD

// greedyLoopNAsm (N = 11..15) is greedyLoopAsm with the hash orders N-1 /
// N, without block split statistics and, for N = 11, 13, 14 and 15,
// inserting at most MAXINS positions of a match (not in C:
// SetSmallInputTuning, small_input.go; the limits are smallInsertLimits
// there).
#define NOBLOCKSPLIT
#define HC3ORD 10
#define HC4ORD 11
#define MAXINS 32
TEXT ·greedyLoop11Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#undef HC3ORD
#undef HC4ORD
#undef MAXINS

#define HC3ORD 11
#define HC4ORD 12
TEXT ·greedyLoop12Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#undef HC3ORD
#undef HC4ORD

#define HC3ORD 12
#define HC4ORD 13
#define MAXINS 64
TEXT ·greedyLoop13Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#undef HC3ORD
#undef HC4ORD
#undef MAXINS

#define HC3ORD 13
#define HC4ORD 14
#define MAXINS 32
TEXT ·greedyLoop14Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#undef HC3ORD
#undef HC4ORD
#undef MAXINS

#define HC3ORD 14
#define HC4ORD 15
#define MAXINS 32
TEXT ·greedyLoop15Asm(SB), NOSPLIT, $96-56
#include "hc_greedy_loop_amd64.h"
#undef HC3ORD
#undef HC4ORD
#undef MAXINS

#undef NOBLOCKSPLIT
#define HC3ORD 15
#define HC4ORD 16

// The lazy loop's frame slots (seqp (LSKIP's spill slot), freqs and stats at
// the greedy loop's offsets, which the L* macros use).
// LSEARCH(labels...): the search (HCSEARCH, its label arguments) with max_len,
// nice_len and next_hashes from the frame (R10 best_len and R12 depth set by
// the caller).
#define LSEARCH(ns, sl, c4, l4, hv, nb, l5, n5, cd, e8, e1, d24, d16, d8, dd, ed, rl, ot) \
	HCSEARCH(maxlen-80(SP), nicelen-84(SP), ns, sl, c4, l4, hv, nb, l5, n5, cd, e8, e1, d24, d16, d8, dd, ed, rl, ot)

// LADJUST: adjust_max_and_nice_len(max_len, nice_len, in_end - in_next).
#define LADJUST(lbl) \
	MOVQ inend-32(SP), CX; \
	SUBQ BX, CX; \
	CMPQ CX, $258; \
	JGE  lbl; \
	MOVL CX, maxlen-80(SP); \
	CMPL nicelen-84(SP), CX; \
	JBE  lbl; \
	MOVL CX, nicelen-84(SP); \
lbl:

// LOBSLIT / LOBSMATCH: observe_literal (the literal in AX; clobbers AX, CX,
// R8) / observe_match (the length in R10; clobbers CX, R8): LOBSLIT1 /
// LOBSMATCH1. The biased loops (matchfinder_bias.go) define them empty: their
// input is too short for a block split, so no block split statistics are
// gathered.
#define LOBSLIT1 \
	MOVL    AX, CX; \
	SHRL    $5, CX; \
	ANDL    $6, CX; \
	ANDL    $1, AX; \
	ORL     AX, CX; \
	MOVQ    stats-24(SP), R8; \
	INCL    (R8)(CX*4); \
	INCL    OBS_NUM(R8)
#define LOBSMATCH1 \
	MOVQ    stats-24(SP), R8; \
	CMPL    R10, $9; \
	SBBL    CX, CX; \
	INCL    CX; \
	INCL    OBS_MATCH(R8)(CX*4); \
	INCL    OBS_NUM(R8)
#define LOBSLIT LOBSLIT1
#define LOBSMATCH LOBSMATCH1

// LLIT(off): deflate_choose_literal(c, in_next[off], true, seq); clobbers AX,
// CX, R8 (dead after a search's offset).
#define LLIT(off) \
	MOVBLZX off(BX), AX; \
	MOVQ    freqs-16(SP), R8; \
	INCL    (R8)(AX*4); \
	LOBSLIT; \
	INCL    (R9)

// LMATCH: deflate_choose_match(c, R10 length, AX offset, true, &seq);
// clobbers CX, DX, R8.
#define LMATCH \
	MOVL    $256, CX; \
	SUBL    AX, CX; \
	SHRL    $29, CX; \
	LEAL    -1(AX), DX; \
	SHRL    CX, DX; \
	LEAQ    ·deflateOffsetSlot(SB), R8; \
	MOVBLZX (R8)(DX*1), DX; \
	LEAL    (DX)(CX*2), DX; \
	MOVQ    freqs-16(SP), R8; \
	LEAQ    ·deflateLengthSlot(SB), CX; \
	MOVBLZX (CX)(R10*1), CX; \
	INCL    FREQ_LEN(R8)(CX*4); \
	INCL    FREQ_OFF(R8)(DX*4); \
	LOBSMATCH; \
	MOVL    R10, CX; \
	SHLL    $23, CX; \
	ORL     CX, (R9); \
	MOVW    AX, 4(R9); \
	MOVW    DX, 6(R9); \
	ADDQ    $8, R9; \
	MOVL    $0, (R9)

// LBETTER(thr, nl): falls through if the match (R10 length, AX offset) found
// after the current one (curlen, curoff) is better: next_len >= cur_len &&
// 4 * (next_len - cur_len) + (bsr32(cur_offset) - bsr32(next_offset)) > thr
// (the offsets are not 0 then); else jumps to nl. Clobbers CX, DX, R8.
#define LBETTER(thr, nl) \
	MOVL curlen-96(SP), CX; \
	CMPL R10, CX; \
	JB   nl; \
	MOVL R10, DX; \
	SUBL CX, DX; \
	SHLL $2, DX; \
	MOVQ curoff-104(SP), R8; \
	BSRL R8, R8; \
	ADDL R8, DX; \
	BSRL AX, R8; \
	SUBL R8, DX; \
	CMPL DX, $thr; \
	JLE  nl

// LSKIP(lp, rs, p1, sl, ns, dn): hc_matchfinder_skip_bytes(in_next, R12
// count >= 1) (nothing if count + 5 > in_end - in_next), then in_next +=
// count; clobbers AX, CX, DX, SI, R8, R12, R14, R15, X0-X4 (R8 is dead
// after the match: the next search sets it); R9 (the sequence pointer) is
// spilled to seqp-8(SP) and reloaded. Two positions per step while
// both are left and neither needs a slide, then one per step with the slide
// check, as in the skip of greedyLoopAsm (hc_greedy_loop_amd64.h, which
// explains it).
#define LSKIP(lp, rs, p1, sl, ns, dn) \
	MOVL    R12, cnt-108(SP); \
	MOVQ    R9, seqp-8(SP); \
	LEAQ    5(BX)(R12*1), CX; \
	CMPQ    CX, inend-32(SP); \
	JHI     dn; \
	MOVQ    BX, CX; \
	SUBQ    R13, CX; \
	ADDL    CX, R12; \
	MOVL    $0x8000, R15; \
	CMPL    R12, R15; \
	CMOVLLT R12, R15; \
	SUBL    $2, R15; \
	CMPL    CX, R15; \
	JGT     rs; \
lp: \
	MOVL    1(R13)(CX*1), R14; \
	MOVL    2(R13)(CX*1), SI; \
	IMUL3L  $0x1E35A7BD, R14, R9; \
	ANDL    $0xFFFFFF, R14; \
	IMUL3L  $0x1E35A7BD, R14, R8; \
	SHRL    $(32-HC4ORD), R9; \
	SHRL    $(32-HC3ORD), R8; \
	MOVWLZX HASH4_OFF(DI)(BP*2), AX; \
	MOVWLZX HASH4_OFF(DI)(R9*2), DX; \
	CMPL    R9, BP; \
	CMOVLEQ CX, DX; \
	MOVW    CX, (DI)(R11*2); \
	MOVW    AX, NEXT_OFF(DI)(CX*2); \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	LEAL    1(CX), AX; \
	MOVW    AX, (DI)(R8*2); \
	MOVW    DX, NEXT_OFF+2(DI)(CX*2); \
	MOVW    AX, HASH4_OFF(DI)(R9*2); \
	IMUL3L  $0x1E35A7BD, SI, BP; \
	ANDL    $0xFFFFFF, SI; \
	IMUL3L  $0x1E35A7BD, SI, R11; \
	SHRL    $(32-HC4ORD), BP; \
	SHRL    $(32-HC3ORD), R11; \
	ADDL    $2, CX; \
	CMPL    CX, R15; \
	JLE     lp; \
rs: \
	SUBL    CX, R12; \
	JEQ     dn; \
	LEAQ    1(R13)(CX*1), SI; \
p1: \
	CMPL   CX, $0x8000; \
	JNE    ns; \
	MOVL   $0x80008000, DX; \
	MOVQ   DX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $4096, R9; \
sl: \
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
	DECL   R9; \
	JNZ    sl; \
	ADDQ   $0x8000, R13; \
	XORL   CX, CX; \
ns: \
	MOVW    CX, (DI)(R11*2); \
	MOVWLZX HASH4_OFF(DI)(BP*2), AX; \
	MOVW    AX, NEXT_OFF(DI)(CX*2); \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	MOVL    (SI), R14; \
	INCQ    SI; \
	IMUL3L  $0x1E35A7BD, R14, BP; \
	ANDL    $0xFFFFFF, R14; \
	IMUL3L  $0x1E35A7BD, R14, R11; \
	SHRL    $(32-HC4ORD), BP; \
	SHRL    $(32-HC3ORD), R11; \
	INCL    CX; \
	DECL    R12; \
	JNZ     p1; \
dn: \
	MOVQ   seqp-8(SP), R9; \
	MOVL   cnt-108(SP), CX; \
	ADDQ   CX, BX

// func lazyLoopAsm(pg *greedyState, freqs *deflateFreqs, stats *blockSplitStats, in []byte,
//	st *lazyLoopState)
//
// The per-position loop of deflate_compress_lazy_generic (lazy and lazy2):
// the search at the current position (best_len min_len - 1, max_search_depth),
// the literal choice (no match, or a length 3 match farther than 8192), and
// with a match the have_cur_match loop: nice-length matches taken at once,
// else the look-ahead searches (depth >> 1, and >> 2 for lazy2) with the
// "better match" rule, literals for the skipped positions, the chosen match
// and the skip (length - 1, - 2 or - 3). adjust_max_and_nice_len before every
// search (st.maxLen / st.niceLen are updated). It returns at the start of a
// position with in_next >= st.nextRecalcMinLen (the Go loop recalculates
// min_len) and after the first position at which in_next >= in_max_block_end,
// seq reaches SEQ_STORE_LENGTH or ready_to_check_block holds (the Go loop
// then evaluates should_end_block). Semantics are those of the Go loop of
// deflateCompressLazyGeneric. Registers across positions: DI pg, BX in_next,
// R13 in_cur_base, R11 / BP next_hashes[0] / [1] (BP a general register,
// not a frame pointer: see the file header), R9 the sequence pointer (the
// searches leave it alone; LSKIP spills it to seqp-8(SP) around its use of
// R9; stored to st only on exit); the rest of the state is in the frame
// (max_len / nice_len are the searches' memory operands).
//
// BOUNDS: preconditions (kept by deflateCompressLazyGeneric): st.inNext <
// st.nextRecalcMinLen; 0 <= st.inNext - st.inCurBase <= 32768;
// st.inBlockBegin <= st.inNext < st.inMaxBlockEnd <= len(in); 0 <= st.seq <
// 50000; 1 <= st.minLen; st.niceLen <= st.maxLen <= 258; st.maxLen <=
// len(in) - st.inNext or st.maxLen = 258; the matchfinder invariant of
// hcLongestMatchAsmForTest's BOUNDS; st.nextHash3 / st.nextHash4 are masked
// on entry as in greedyLoopAsm. Each search runs after LADJUST, so max_len <=
// len(in) - in_next and nice_len <= max_len (the search's preconditions;
// hcLongestMatchAsmForTest's BOUNDS give the accesses of each LSEARCH
// expansion). A look-ahead search is at most at in_next+2 with a current
// match of length >= 3 <= max_len before it, so in_next < len(in) there.
// Other accesses: a literal reads in[in_next-3 .. in_next] (positions already
// passed); a skip of count bytes (only if in_next + count + 5 <= len(in))
// reads the 4 bytes at in_next+1+i, i < count, all before in_next+count+4 <
// len(in), and writes hash3Tab/hash4Tab at masked indexes (< 2^HC3ORD /
// 2^HC4ORD) and nextTab at cur_pos <= 0x7FFF (not masked: cur_pos = in_next -
// in_cur_base <= 32768 per the entry invariant, and a slide resets it to 0
// before a store at 0x8000; a slide rebases bytes [0, 262144) of pg); sequences[seq] and [seq+1] (seq+1 <=
// 50000, the last index of the 50001-entry array: the loop stops once seq
// reaches 50000; one position adds at most one match); freqs.litlen[0..255],
// litlen[257+length_slot <= 285], offset[offset_slot <= 29];
// stats.new_observations[0..9] and num_new_observations; the slot tables; st;
// the 112-byte frame.
// C: deflate_compress_lazy_generic (the inner loop of a block)
TEXT ·lazyLoopAsm(SB), NOSPLIT, $112-56
#include "hc_lazy_loop_amd64.h"

// lazyLoopBiasAsm is lazyLoopAsm for a biased run, as greedyLoopBiasAsm is
// greedyLoopAsm (the cutoff in the frame, no block split statistics, the
// same bounds; st.nextRecalcMinLen is len(in), so it runs to the block end).
#define HCBIAS
#undef HCCUT
#define HCCUT MOVQ cutoff-120(SP), R15
#undef LOBSLIT
#undef LOBSMATCH
#define LOBSLIT
#define LOBSMATCH
TEXT ·lazyLoopBiasAsm(SB), NOSPLIT, $120-56
#include "hc_lazy_loop_amd64.h"
#undef HCBIAS
#undef HCCUT
#define HCCUT HCCUTWIN
#undef LOBSLIT
#undef LOBSMATCH
#define LOBSLIT LOBSLIT1
#define LOBSMATCH LOBSMATCH1

// The chains as rows of links (hcRowMatchfinder, hc_rows.go): the hash
// tables at the offsets of hcMatchfinder, rowTab (8 bytes per position) at
// ROW_OFF; the struct size is RSLIDE_N * 64 bytes.
#define ROW_OFF 196608
#define RSLIDE_N 7168

// HCRSLIDE(lbl, n): the window slide of hcRowMatchfinder at DI (PADDSW of
// 0x8000 over the whole struct: each 16-bit link on its own, as the Go
// slideWindow); n is the loop counter register; clobbers DX, X0-X4.
#define HCRSLIDE(lbl, n) \
	MOVL   $0x80008000, DX; \
	MOVQ   DX, X4; \
	PSHUFD $0, X4, X4; \
	MOVQ   DI, DX; \
	MOVL   $RSLIDE_N, n; \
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
	DECL   n; \
	JNZ    lbl

// HCRLINK(pos, head, idx, t): rowTab[pos] = rowTab[head & 0x7FFF] << 16 |
// uint16(head) (hcRowMatchfinder.link; pos <= 0x7FFF); leaves head &
// 0x7FFF in idx, clobbers t (the 16-bit MOVW fills the low link, which the
// shift cleared).
#define HCRLINK(pos, head, idx, t) \
	MOVL    head, idx; \
	ANDL    $0x7FFF, idx; \
	MOVQ    ROW_OFF(DI)(idx*8), t; \
	SHLQ    $16, t; \
	MOVW    head, t; \
	MOVQ    t, ROW_OFF(DI)(pos*8)

// HCRNEXT(a): the next node of a chain walk into AX (zero-extended; the
// walk compares its low 16 bits). CX points to it in the current row; past
// the last link of the row, CX moves to the row of that node (rows are
// 8-byte aligned, so CX is then a multiple of 8). a is a unique label.
#define HCRNEXT(a) \
	MOVWLZX (CX), AX; \
	ADDQ    $2, CX; \
	TESTL   $7, CX; \
	JNZ     a; \
	MOVL    AX, CX; \
	ANDL    $0x7FFF, CX; \
	LEAQ    ROW_OFF(DI)(CX*8), CX; \
a:

// HCRSEARCH(ML, NL, RP, labels...): HCSEARCH on hcRowMatchfinder. The
// insertion writes the row of the new node (HCRLINK), and the next hashes
// are computed in DX; from there the walks keep in CX a pointer to the next
// link (HCRNEXT; first the head's row), so each node costs a load that
// depends on the previous node only at the end of a row. lz_extend uses CX:
// the pointer is saved at RP (an 8-byte frame slot) at cd and restored
// where the walk goes on. Same registers and accesses as HCSEARCH, with
// rowTab for nextTab: rowTab[(cur_pos & 0x7FFF)] written, the rows of
// nodes (masked) read; the slide covers the 458752-byte struct.
#define HCRSEARCH(ML, NL, RP, ns, sl, c4, l4, a4, hv, nb, l5, n5, a5, cd, e8, e1, d24, d16, d8, dd, ed, an, rl, ot) \
	MOVQ BX, CX; \
	SUBQ R13, CX; \
	CMPL CX, $0x8000; \
	JNE  ns; \
	HCRSLIDE(sl, CX); \
	ADDQ   $0x8000, R13; \
	XORL   CX, CX; \
ns: \
	MOVQ    BX, R8; \
	HCCUT; \
	CMPL ML, $5; \
	JB   ot; \
	MOVWQSX (DI)(R11*2), R14; \
	MOVWQSX HASH4_OFF(DI)(BP*2), AX; \
	MOVW    CX, (DI)(R11*2); \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	ANDL    $0x7FFF, CX; \
	HCRLINK(CX, AX, SI, DX); \
	LEAQ    ROW_OFF(DI)(SI*8), CX; \
	MOVL    1(BX), DX; \
	MOVL    DX, R11; \
	ANDL    $0xFFFFFF, R11; \
	IMUL3L  $0x1E35A7BD, R11, R11; \
	IMUL3L  $0x1E35A7BD, DX, BP; \
	SHRL    $(32-HC3ORD), R11; \
	SHRL    $(32-HC4ORD), BP; \
	PREFETCHT0 (DI)(R11*2); \
	PREFETCHT0 HASH4_OFF(DI)(BP*2); \
	CMPL R10, $4; \
	JAE  hv; \
	CMPQ R14, R15; \
	JLE  ot; \
	MOVL (BX), SI; \
	CMPL R10, $3; \
	JAE  c4; \
	MOVL (R13)(R14*1), DX; \
	XORL SI, DX; \
	ANDL $0xFFFFFF, DX; \
	JNZ  c4; \
	MOVL $3, R10; \
	LEAQ (R13)(R14*1), R8; \
c4: \
	CMPQ AX, R15; \
	JLE  ot; \
	PCALIGN $32; \
l4: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL    (DX), SI; \
	JEQ     cd; \
	HCRNEXT(a4); \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l4; \
	JMP     ot; \
hv: \
	CMPQ AX, R15; \
	JLE  ot; \
	CMPL R10, NL; \
	JAE  ot; \
	MOVL (BX), SI; \
nb: \
	MOVL -3(BX)(R10*1), R14; \
	PCALIGN $32; \
l5: \
	MOVWQSX AX, DX; \
	ADDQ    R13, DX; \
	CMPL -3(DX)(R10*1), R14; \
	JNE  n5; \
	CMPL (DX), SI; \
	JEQ  cd; \
n5: \
	HCRNEXT(a5); \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     l5; \
	JMP     ot; \
rl: \
	MOVL -3(BX)(R10*1), R14; \
	MOVQ RP, CX; \
	JMP  n5; \
cd: \
	MOVQ CX, RP; \
	MOVL $4, CX; \
	MOVL ML, R14; \
	SUBL CX, R14; \
	CMPL R14, $32; \
	JB   e8; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	MOVQ 8(DX)(CX*1), R14; \
	XORQ 8(BX)(CX*1), R14; \
	JNZ  d8; \
	MOVQ 16(DX)(CX*1), R14; \
	XORQ 16(BX)(CX*1), R14; \
	JNZ  d16; \
	MOVQ 24(DX)(CX*1), R14; \
	XORQ 24(BX)(CX*1), R14; \
	JNZ  d24; \
	ADDL $32, CX; \
e8: \
	LEAL 8(CX), R14; \
	CMPL R14, ML; \
	JA   e1; \
	MOVQ (DX)(CX*1), R14; \
	XORQ (BX)(CX*1), R14; \
	JNZ  dd; \
	ADDL $8, CX; \
	JMP  e8; \
e1: \
	CMPL    CX, ML; \
	JAE     ed; \
	MOVBLZX (DX)(CX*1), R14; \
	CMPB    R14, (BX)(CX*1); \
	JNE     ed; \
	INCL    CX; \
	JMP     e1; \
d24: \
	ADDL $8, CX; \
d16: \
	ADDL $8, CX; \
d8: \
	ADDL $8, CX; \
dd: \
	TZCNTQ R14, R14; \
	SHRL   $3, R14; \
	ADDL   R14, CX; \
ed: \
	CMPL CX, R10; \
	JBE  rl; \
	MOVL CX, R10; \
	MOVQ DX, R8; \
	CMPL R10, NL; \
	JAE  ot; \
	MOVQ RP, CX; \
	HCRNEXT(an); \
	CMPW    AX, R15; \
	JLE     ot; \
	DECL    R12; \
	JNZ     nb; \
ot:

// func hcRowLongestMatchAsmForTest(mf *hcRowMatchfinder, in []byte, inBase *int, inNext int,
//	bestLen, maxLen, niceLen, maxSearchDepth uint32, nextHashes *[2]uint32) (length, offset uint32)
//
// hcLongestMatchAsmForTest with HCRSEARCH (the row pointer saved in the
// frame).
TEXT ·hcRowLongestMatchAsmForTest(SB), NOSPLIT, $16-80
	MOVQ mf+0(FP), DI
	MOVQ in_base+8(FP), R9
	MOVQ inBase+32(FP), AX
	MOVQ inNext+40(FP), BX
	ADDQ R9, BX
	MOVQ (AX), R13
	ADDQ R9, R13
	MOVL bestLen+48(FP), R10
	MOVL maxSearchDepth+60(FP), R12
	MOVQ nextHashes+64(FP), SI
	MOVL 0(SI), R11
	ANDL $0x7FFF, R11
	MOVL 4(SI), BP
	ANDL $0xFFFF, BP
	HCRSEARCH(maxLen+52(FP), niceLen+56(FP), rowp-16(SP), rns, rsl, rc4, rl4, ra4, rhv, rnb, rl5, rn5, ra5, rcd, re8, re1, rd24, rd16, rd8, rdd, red, ran, rrl, rout)
	MOVQ nextHashes+64(FP), SI
	MOVL R11, 0(SI)
	MOVL BP, 4(SI)
	MOVQ in_base+8(FP), R9
	SUBQ R9, R13
	MOVQ inBase+32(FP), AX
	MOVQ R13, (AX)
	SUBQ R8, BX
	MOVL R10, length+72(FP)
	MOVL BX, offset+76(FP)
	RET

// LRSEARCH: LSEARCH with HCRSEARCH (the row pointer at rowp-120(SP)).
#define LRSEARCH(ns, sl, c4, l4, a4, hv, nb, l5, n5, a5, cd, e8, e1, d24, d16, d8, dd, ed, an, rl, ot) \
	HCRSEARCH(maxlen-80(SP), nicelen-84(SP), rowp-120(SP), ns, sl, c4, l4, a4, hv, nb, l5, n5, a5, cd, e8, e1, d24, d16, d8, dd, ed, an, rl, ot)

// LRSKIP(lp, rs, p1, sl, ns, dn): LSKIP on hcRowMatchfinder (HCRLINK for
// the next_tab store). In the two-position steps the second position's
// head is loaded after the first position is inserted (it is that position
// when both have the same hash4), as the Go loop does. Clobbers what LSKIP
// does.
#define LRSKIP(lp, rs, p1, sl, ns, dn) \
	MOVL    R12, cnt-108(SP); \
	MOVQ    R9, seqp-8(SP); \
	LEAQ    5(BX)(R12*1), CX; \
	CMPQ    CX, inend-32(SP); \
	JHI     dn; \
	MOVQ    BX, CX; \
	SUBQ    R13, CX; \
	ADDL    CX, R12; \
	MOVL    $0x8000, R15; \
	CMPL    R12, R15; \
	CMOVLLT R12, R15; \
	SUBL    $2, R15; \
	CMPL    CX, R15; \
	JGT     rs; \
lp: \
	MOVL    1(R13)(CX*1), R14; \
	MOVL    2(R13)(CX*1), SI; \
	IMUL3L  $0x1E35A7BD, R14, R9; \
	ANDL    $0xFFFFFF, R14; \
	IMUL3L  $0x1E35A7BD, R14, R8; \
	SHRL    $(32-HC4ORD), R9; \
	SHRL    $(32-HC3ORD), R8; \
	MOVWQSX HASH4_OFF(DI)(BP*2), AX; \
	MOVW    CX, (DI)(R11*2); \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	HCRLINK(CX, AX, DX, R14); \
	LEAL    1(CX), R14; \
	MOVWQSX HASH4_OFF(DI)(R9*2), AX; \
	MOVW    R14, (DI)(R8*2); \
	MOVW    R14, HASH4_OFF(DI)(R9*2); \
	HCRLINK(R14, AX, DX, R8); \
	IMUL3L  $0x1E35A7BD, SI, BP; \
	ANDL    $0xFFFFFF, SI; \
	IMUL3L  $0x1E35A7BD, SI, R11; \
	SHRL    $(32-HC4ORD), BP; \
	SHRL    $(32-HC3ORD), R11; \
	ADDL    $2, CX; \
	CMPL    CX, R15; \
	JLE     lp; \
rs: \
	SUBL    CX, R12; \
	JEQ     dn; \
	LEAQ    1(R13)(CX*1), SI; \
p1: \
	CMPL   CX, $0x8000; \
	JNE    ns; \
	HCRSLIDE(sl, R9); \
	ADDQ   $0x8000, R13; \
	XORL   CX, CX; \
ns: \
	MOVW    CX, (DI)(R11*2); \
	MOVWQSX HASH4_OFF(DI)(BP*2), AX; \
	MOVW    CX, HASH4_OFF(DI)(BP*2); \
	HCRLINK(CX, AX, DX, R14); \
	MOVL    (SI), R14; \
	INCQ    SI; \
	IMUL3L  $0x1E35A7BD, R14, BP; \
	ANDL    $0xFFFFFF, R14; \
	IMUL3L  $0x1E35A7BD, R14, R11; \
	SHRL    $(32-HC4ORD), BP; \
	SHRL    $(32-HC3ORD), R11; \
	INCL    CX; \
	DECL    R12; \
	JNZ     p1; \
dn: \
	MOVQ   seqp-8(SP), R9; \
	MOVL   cnt-108(SP), CX; \
	ADDQ   CX, BX

// func lazyRowLoopAsm(pg *greedyState, mf *hcRowMatchfinder, freqs *deflateFreqs,
//	stats *blockSplitStats, in []byte, st *lazyLoopState)
//
// lazyLoopAsm on hcRowMatchfinder (DI is mf; pg gives only the sequences):
// LRSEARCH and LRSKIP for LSEARCH and LSKIP, the row pointer of the
// searches at rowp-120(SP). Same preconditions and accesses as lazyLoopAsm,
// with the matchfinder accesses of HCRSEARCH.
TEXT ·lazyRowLoopAsm(SB), NOSPLIT, $120-64
	// The body starts 32 bytes past a 64-byte boundary (PCALIGN $64 also
	// aligns the function to 64), where it was measured. Left to the linker,
	// the function starts at a 64-byte boundary as often as not, which costs
	// levels 5 to 9 2 to 5% on compressible inputs of 10000 bytes or more. The
	// padding is jumped over.
	JMP  lrbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

lrbody:
#include "hc_lazy_row_loop_amd64.h"

// lazyRowLoopBiasAsm is lazyRowLoopAsm for a biased run, as lazyLoopBiasAsm
// is lazyLoopAsm.
#define HCBIAS
#undef HCCUT
#define HCCUT MOVQ cutoff-128(SP), R15
#undef LOBSLIT
#undef LOBSMATCH
#define LOBSLIT
#define LOBSMATCH
TEXT ·lazyRowLoopBiasAsm(SB), NOSPLIT, $128-64
	// body 32 bytes past a 64-byte boundary, as above (a function start 32
	// bytes past one costs 2% on 4 KiB inputs)
	JMP  lrbbody
	PCALIGN $64
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090
	LONG $0x90909090; LONG $0x90909090

lrbbody:
#include "hc_lazy_row_loop_amd64.h"
#undef HCBIAS
#undef HCCUT
#define HCCUT HCCUTWIN
#undef LOBSLIT
#undef LOBSMATCH
#define LOBSLIT LOBSLIT1
#define LOBSMATCH LOBSMATCH1
