//go:build amd64 && !appengine && !noasm && !purego && gc

// The backward pass of deflate_find_min_cost_path (libdeflate v1.26
// lib/deflate_compress.c, Copyright 2016 Eric Biggers, MIT; see NOTICE): for
// each position from the end of the block to its start, the cheapest of the
// literal and every (length, smallest offset) of the cached matches, under
// the current cost model. Semantics are those of the Go loop of
// Compressor.findMinCostPath (the Go reference, statement for statement).
//
// Preemption: the routine is NOSPLIT assembly, so the goroutine is not
// asynchronously preemptible while inside it. Bound per call: cur - stop
// positions, which findMinCostPath keeps at most minCostPathMaxPositions
// (1024), each with at most MAX_MATCHES_PER_POS matches and
// DEFLATE_MAX_MATCH_LEN - 2 lengths.

#include "textflag.h"

// nearOptimalState byte offsets (asserted in compress_near_optimal_amd64.go):
// match_cache, optimum_nodes and its last entry (index MAX_BLOCK_LENGTH),
// costs.literal, costs.length and costs.offset_slot.
#define CACHE_OFF 524288
#define NODES_OFF 6526340
#define NODES_LAST 8966332
#define NODES_COUNT_M1 304999
#define COST_LIT 8966340
#define COST_LEN 8967364
#define COST_OFFSLOT 8968400

// func minCostPathAsm(ns *nearOptimalState, slotFull *[deflateMaxMatchOffset + 1]uint8,
//	cur, cp, stop int) int
//
// From optimum node cur (whose cost_to_end is set) down to node stop: for
// each position cur-1, ..., stop the match cache entries before cp (the
// header {num_matches, literal}, then the num_matches matches in increasing
// length) give the position's cost_to_end and item; returns the cache index
// of position stop's first entry (its first match, else its header), the cp
// the next call continues from. The length loop uses
// two CMOVs for the "cost_to_end < best_cost_to_end" update, as the Go loop
// compiles to (C's branch inside the loop; same results).
// Registers: DI ns, R8 slotFull, SI &optimum_nodes[cur] (cur_node), R14
// &optimum_nodes[stop], BX the cache pointer (cache_ptr), R11
// best_cost_to_end, R12 its item, R10 the match pointer, AX len, CX offset
// << OPTIMUM_OFFSET_SHIFT, DX the match length, R9 offset_cost, R13 / R15
// scratch (cost_to_end, item); frame: the cache base and the first match
// of the position.
//
// BOUNDS: preconditions (kept by findMinCostPath): 0 <= stop < cur <=
// MAX_BLOCK_LENGTH (optimum_nodes has MAX_BLOCK_LENGTH + 1 entries; checked
// once per call, unsigned, so a negative stop fails too: overrun); 0 <= cp
// <= len(match_cache). Memory accesses:
// * optimum_nodes[i] for stop <= i <= cur (cost_to_end and item written for
//   i < cur, cost_to_end of i + 1 read) and optimum_nodes[i + len] (read) with
//   len <= the match's length, checked per match against &optimum_nodes
//   [MAX_BLOCK_LENGTH] (NODES_LAST).
// * match_cache: the cache pointer moves down from &match_cache[cp]; each
//   header is read only after the check that it is >= &match_cache[0], the
//   matches of a position only after the check that the first is too, all
//   below the header (so below &match_cache[cp]).
// * costs.literal[literal & 0xFF]; costs.length[len] with 3 <= len <= the
//   match's length <= 258 (both checked per match: the length must be >= len,
//   which holds for valid caches, where the lengths of a position strictly
//   increase from >= 3, and <= 258); slotFull[offset] with offset <= 32768
//   (checked per match); costs.offset_slot[slotFull[offset] & 0x1F] (32
//   entries).
// * A failed check goes to overrun: a 1-byte store to address 0 (a fault by
//   design, as in flush_block_amd64.s), never memory.
// * The 24-byte frame.
// C: deflate_find_min_cost_path (the loop before the tally)
TEXT ·minCostPathAsm(SB), NOSPLIT, $24-48
	MOVQ ns+0(FP), DI
	MOVQ slotFull+8(FP), R8
	MOVQ cur+16(FP), AX
	MOVQ cp+24(FP), BX
	MOVQ stop+32(FP), CX
	CMPQ AX, $NODES_COUNT_M1
	JHI  overrun              // cur > MAX_BLOCK_LENGTH
	CMPQ CX, AX
	JCC  overrun              // stop >= cur (unsigned)
	LEAQ NODES_OFF(DI)(AX*8), SI
	LEAQ NODES_OFF(DI)(CX*8), R14
	LEAQ CACHE_OFF(DI), CX
	MOVQ CX, cbase-8(SP)
	LEAQ (CX)(BX*4), BX

pos:
	SUBQ    $8, SI            // cur_node--
	SUBQ    $4, BX            // cache_ptr--
	CMPQ    BX, cbase-8(SP)
	JB      overrun
	MOVWLZX (BX), DX          // num_matches
	MOVWLZX 2(BX), CX         // literal
	MOVL    8(SI), R11
	MOVL    CX, R12
	ANDL    $0xFF, CX
	ADDL    COST_LIT(DI)(CX*4), R11 // best_cost_to_end
	SHLL    $9, R12
	ORL     $1, R12           // item = (literal << OPTIMUM_OFFSET_SHIFT) | 1
	TESTL   DX, DX
	JZ      store
	SHLQ    $2, DX
	MOVQ    BX, R10
	SUBQ    DX, R10           // match = cache_ptr - num_matches
	CMPQ    R10, cbase-8(SP)
	JB      overrun
	MOVQ    R10, mstart-16(SP)
	MOVL    $3, AX            // len = DEFLATE_MIN_MATCH_LEN

match:
	MOVWLZX 2(R10), CX        // offset
	MOVWLZX (R10), DX         // match->length
	CMPL    CX, $32768
	JA      overrun
	CMPL    DX, AX
	JB      overrun
	CMPL    DX, $258
	JA      overrun
	LEAQ    (SI)(DX*8), R9
	LEAQ    NODES_LAST(DI), R13
	CMPQ    R9, R13
	JA      overrun
	MOVBLZX (R8)(CX*1), R9    // offset_slot_full[offset]
	ANDL    $0x1F, R9
	MOVL    COST_OFFSLOT(DI)(R9*4), R9 // offset_cost
	SHLL    $9, CX            // offset << OPTIMUM_OFFSET_SHIFT

lenloop:
	MOVL    COST_LEN(DI)(AX*4), R13
	ADDL    R9, R13
	ADDL    (SI)(AX*8), R13   // cost_to_end
	LEAL    (CX)(AX*1), R15
	CMPL    R13, R11
	CMOVLCS R13, R11          // cost_to_end < best_cost_to_end
	CMOVLCS R15, R12
	INCL    AX
	CMPL    AX, DX
	JLS     lenloop           // ++len <= match->length

	ADDQ $4, R10
	CMPQ R10, BX
	JNE  match
	MOVQ mstart-16(SP), BX    // cache_ptr -= num_matches

store:
	MOVL R11, (SI)
	MOVL R12, 4(SI)
	CMPQ SI, R14
	JNE  pos

	MOVQ cbase-8(SP), CX
	SUBQ CX, BX
	SHRQ $2, BX
	MOVQ BX, ret+40(FP)
	RET

overrun:
	MOVQ $0, DX
	MOVB AX, (DX)
	JMP  overrun

// The lengths 3..10 of minCostPathAVX2's lanes as (length << 16) - 1: a
// match length shifted left by 16 is greater (signed) exactly in the lanes
// of the lengths it covers.
DATA mcpLaneK<>+0(SB)/4, $0x0002FFFF
DATA mcpLaneK<>+4(SB)/4, $0x0003FFFF
DATA mcpLaneK<>+8(SB)/4, $0x0004FFFF
DATA mcpLaneK<>+12(SB)/4, $0x0005FFFF
DATA mcpLaneK<>+16(SB)/4, $0x0006FFFF
DATA mcpLaneK<>+20(SB)/4, $0x0007FFFF
DATA mcpLaneK<>+24(SB)/4, $0x0008FFFF
DATA mcpLaneK<>+28(SB)/4, $0x0009FFFF
GLOBL mcpLaneK<>(SB), RODATA|NOPTR, $32

// The lane numbers - 1 of minCostPathAVX2's length loop.
DATA mcpLaneN<>+0(SB)/4, $0xFFFFFFFF
DATA mcpLaneN<>+4(SB)/4, $0
DATA mcpLaneN<>+8(SB)/4, $1
DATA mcpLaneN<>+12(SB)/4, $2
DATA mcpLaneN<>+16(SB)/4, $3
DATA mcpLaneN<>+20(SB)/4, $4
DATA mcpLaneN<>+24(SB)/4, $5
DATA mcpLaneN<>+28(SB)/4, $6
GLOBL mcpLaneN<>(SB), RODATA|NOPTR, $32

// The lane each lane of the node costs comes from when minCostPathAVX2 moves
// to the next position (lane 0 is replaced).
DATA mcpShift<>+0(SB)/4, $0
DATA mcpShift<>+4(SB)/4, $0
DATA mcpShift<>+8(SB)/4, $1
DATA mcpShift<>+12(SB)/4, $2
DATA mcpShift<>+16(SB)/4, $3
DATA mcpShift<>+20(SB)/4, $4
DATA mcpShift<>+24(SB)/4, $5
DATA mcpShift<>+28(SB)/4, $6
GLOBL mcpShift<>(SB), RODATA|NOPTR, $32

// LANE_MATCH writes the match at R15 into the lanes of the lengths up to its
// own: its offset cost into Y0, its cache entry into Y1. R9 becomes R15 if
// the match is longer than 10.
#define LANE_MATCH \
	MOVWLZX 2(R15), CX \
	CMPL    CX, $32768 \
	JA      overrun \
	MOVBLZX (R8)(CX*1), CX \
	ANDL    $0x1F, CX \
	VPBROADCASTD COST_OFFSLOT(DI)(CX*4), Y3 \
	VPBROADCASTD (R15), Y4 \
	VPSLLD       $16, Y4, Y2 \
	VPCMPGTD     Y14, Y2, Y2 \
	VPBLENDVB    Y2, Y3, Y0, Y0 \
	VPBLENDVB    Y2, Y4, Y1, Y1 \
	CMPW         (R15), $10 \
	CMOVQHI      R15, R9

// func minCostPathAVX2(ns *nearOptimalState, slotFull *[deflateMaxMatchOffset + 1]uint8,
//	cur, cp, stop int) int
//
// minCostPathAsm without its per-length loop (the loop's exit is the branch
// the scalar routine mispredicts most). Results are those of the Go loop for
// valid caches. Per position with matches:
// * The lengths 3..10 are the 8 lanes of a YMM register. Each match, from
//   the longest to the shortest, writes its offset cost and its cache entry
//   into the lanes of the lengths up to its own, so that every lane ends with
//   the first match that covers its length (the smallest offset, as the scalar
//   loop); the lanes above the longest match get the cost 0xFFFFFFFF. The
//   first three matches are done without a branch (a position with fewer has
//   its last one done again).
// * The lengths above 10, where the longest match has them: per match, 8
//   lengths at a time, the lanes past the match's length at 0xFFFFFFFF.
// * The scalar loop keeps the first minimum (cost_to_end < best_cost_to_end),
//   in increasing length. So here: the lowest lane with the minimum cost of
//   the lanes replaces the best so far only when lower; first the lengths
//   3..10 against the literal, then each group of 8 in increasing length.
// The cost_to_end of the nodes cur + 3 .. cur + 10 stay in a register (Y10,
// moved one lane up per position) instead of being loaded from the nodes
// just stored, and R11 keeps the cost_to_end of the node after cur_node.
// Registers as minCostPathAsm, and: Y15 costs.length[3..10], Y14 and Y12
// the lane constants, Y13 all ones, Y11 the lane order of the move, X8 / X9
// the cost_to_end of the nodes cur + 1 / cur + 2, Y0 the lanes' offset costs
// then costs, Y1 the lanes' cache entries, Y6 the lanes within the longest
// match, R15 the match pointer of the lanes, R9 the first match longer than
// 10; frame: also the 32 bytes of the lanes' entries.
//
// BOUNDS: as minCostPathAsm, with these differences:
// * cur <= MAX_BLOCK_LENGTH - 264 (checked once per call, in place of the
//   per-match node check): the nodes read are at most optimum_nodes[i + len +
//   7] with i < cur and len <= 258 (the 8 nodes of a group of lengths; len <=
//   the match's length, checked <= 258), and optimum_nodes[cur + 2 .. cur + 9]
//   at entry.
// * For the lengths 3..10 the match lengths are not checked: they only
//   select lanes. The offsets are (<= 32768). The matches read are those
//   from the position's first match (checked >= &match_cache[0]) to its
//   header. R9 is one of them, with a length above 10.
// * costs.length[len .. len + 7] with len <= 258: up to 7 entries past the
//   array, inside costs.offset_slot, which follows it (32 entries; asserted
//   in compress_near_optimal_amd64.go). Those lanes are past the match's
//   length.
// * The lane index into the frame's 32 bytes is masked to 0..7.
// C: deflate_find_min_cost_path (the loop before the tally)
TEXT ·minCostPathAVX2(SB), NOSPLIT, $48-48
	MOVQ ns+0(FP), DI
	MOVQ slotFull+8(FP), R8
	MOVQ cur+16(FP), AX
	MOVQ cp+24(FP), BX
	MOVQ stop+32(FP), CX
	CMPQ AX, $(NODES_COUNT_M1-264)
	JHI  overrun              // cur > MAX_BLOCK_LENGTH - 264
	CMPQ CX, AX
	JCC  overrun              // stop >= cur (unsigned)
	LEAQ NODES_OFF(DI)(AX*8), SI
	LEAQ NODES_OFF(DI)(CX*8), R14
	LEAQ CACHE_OFF(DI), CX
	MOVQ CX, cbase-8(SP)
	LEAQ (CX)(BX*4), BX
	VMOVDQU  mcpLaneK<>(SB), Y14
	VMOVDQU  mcpLaneN<>(SB), Y12
	VMOVDQU  mcpShift<>(SB), Y11
	VPCMPEQD Y13, Y13, Y13
	VMOVDQU  (COST_LEN+12)(DI), Y15
	MOVL     (SI), R11        // cost_to_end of node cur
	VMOVD    R11, X8
	VMOVD    8(SI), X9
	VMOVDQU  16(SI), Y2
	VMOVDQU  48(SI), Y3
	VSHUFPS  $0x88, Y3, Y2, Y2
	VPERMQ   $0xD8, Y2, Y10   // cost_to_end of nodes cur + 2 .. cur + 9

pos:
	SUBQ    $8, SI            // cur_node--
	SUBQ    $4, BX            // cache_ptr--
	CMPQ    BX, cbase-8(SP)
	JB      overrun
	MOVWLZX (BX), DX          // num_matches
	MOVWLZX 2(BX), CX         // literal
	MOVL    CX, R12
	ANDL    $0xFF, CX
	ADDL    COST_LIT(DI)(CX*4), R11 // best_cost_to_end (R11: cur_node[1].cost_to_end)
	SHLL    $9, R12
	ORL     $1, R12           // item = (literal << OPTIMUM_OFFSET_SHIFT) | 1
	TESTL   DX, DX
	JZ      store
	SHLQ    $2, DX
	MOVQ    BX, R10
	SUBQ    DX, R10           // match = cache_ptr - num_matches
	CMPQ    R10, cbase-8(SP)
	JB      overrun

	// The longest match: every lane.
	MOVWLZX -2(BX), CX        // offset
	CMPL    CX, $32768
	JA      overrun
	MOVBLZX (R8)(CX*1), CX    // offset_slot_full[offset]
	ANDL    $0x1F, CX
	VPBROADCASTD COST_OFFSLOT(DI)(CX*4), Y0 // offset_cost
	VPBROADCASTD -4(BX), Y1
	VPSLLD       $16, Y1, Y2
	VPCMPGTD     Y14, Y2, Y6  // lanes with length <= the longest
	LEAQ    -4(BX), R9

	// The next two matches, or the previous one again (which changes
	// nothing) where the position has fewer.
	LEAQ    -8(BX), R15
	CMPQ    R15, R10
	CMOVQCS R10, R15
	LANE_MATCH
	LEAQ    -12(BX), R15
	CMPQ    R15, R10
	CMOVQCS R10, R15
	LANE_MATCH
	CMPQ    R15, R10
	JEQ     lanes

lanematch:
	SUBQ    $4, R15
	LANE_MATCH
	CMPQ    R15, R10
	JNE     lanematch

lanes:
	VPADDD    Y15, Y0, Y0
	VPADDD    Y10, Y0, Y0     // cost_to_end of each length
	VPBLENDVB Y6, Y0, Y13, Y0
	VEXTRACTI128 $1, Y0, X2
	VPMINUD   X2, X0, X2
	VPSHUFD   $0x4E, X2, X3
	VPMINUD   X3, X2, X2
	VPSHUFD   $0xE5, X2, X3
	VPMINUD   X3, X2, X2      // the minimum, in lane 0
	VPBROADCASTD X2, Y3
	VPCMPEQD  Y3, Y0, Y3
	VMOVMSKPS Y3, CX
	VMOVD     X2, R13
	VMOVDQU   Y1, ebuf-48(SP)
	BSFL      CX, CX          // the first length with the minimum, - 3
	ANDL      $7, CX
	MOVWLZX   ebuf-46(SP)(CX*4), R15 // its match's offset
	SHLL      $9, R15
	LEAL      3(R15)(CX*1), R15
	CMPL      R13, R11
	CMOVLCS   R13, R11        // cost_to_end < best_cost_to_end
	CMOVLCS   R15, R12
	CMPW      -4(BX), $10
	JA        tail
	MOVQ      R10, BX         // cache_ptr -= num_matches

store:
	MOVL R11, (SI)
	MOVL R12, 4(SI)

	// The costs of the next position's nodes: one lane up, with the node
	// two after this one.
	VPERMD   Y10, Y11, Y10
	VPBLENDD $1, Y9, Y10, Y10
	VMOVDQA  X8, X9
	VMOVD    R11, X8
	CMPQ SI, R14
	JNE  pos

	MOVQ cbase-8(SP), CX
	SUBQ CX, BX
	SHRQ $2, BX
	MOVQ BX, ret+40(FP)
	VZEROUPPER
	RET

tail:
	// The lengths above 10, from the first match that has them (R9).
	MOVQ    R10, mstart-16(SP)
	MOVQ    R9, R10
	MOVL    $11, AX

match:
	MOVWLZX 2(R10), CX        // offset
	MOVWLZX (R10), DX         // match->length
	CMPL    CX, $32768
	JA      overrun
	CMPL    DX, AX
	JB      overrun
	CMPL    DX, $258
	JA      overrun
	MOVBLZX (R8)(CX*1), R9    // offset_slot_full[offset]
	ANDL    $0x1F, R9
	VPBROADCASTD COST_OFFSLOT(DI)(R9*4), Y5 // offset_cost
	SHLL    $9, CX            // offset << OPTIMUM_OFFSET_SHIFT

lenloop:
	// The lengths len .. len + 7 that are <= match->length.
	VMOVDQU   (SI)(AX*8), Y2
	VMOVDQU   32(SI)(AX*8), Y3
	VSHUFPS   $0x88, Y3, Y2, Y2
	VPERMQ    $0xD8, Y2, Y2   // cost_to_end of nodes cur + len .. cur + len + 7
	VPADDD    COST_LEN(DI)(AX*4), Y2, Y2
	VPADDD    Y5, Y2, Y2      // cost_to_end of each length
	MOVL      DX, R13
	SUBL      AX, R13
	VMOVD     R13, X3
	VPBROADCASTD X3, Y3
	VPCMPGTD  Y12, Y3, Y3     // lanes with len + lane <= match->length
	VPBLENDVB Y3, Y2, Y13, Y2
	VEXTRACTI128 $1, Y2, X3
	VPMINUD   X3, X2, X3
	VPSHUFD   $0x4E, X3, X4
	VPMINUD   X4, X3, X3
	VPSHUFD   $0xE5, X3, X4
	VPMINUD   X4, X3, X3      // the minimum, in lane 0
	VPBROADCASTD X3, Y4
	VPCMPEQD  Y4, Y2, Y4
	VMOVMSKPS Y4, R15
	VMOVD     X3, R13
	BSFL      R15, R15        // the first length with the minimum, - len
	ANDL      $7, R15
	ADDL      AX, R15
	ADDL      CX, R15
	CMPL      R13, R11
	CMOVLCS   R13, R11        // cost_to_end < best_cost_to_end
	CMOVLCS   R15, R12
	ADDL      $8, AX
	CMPL      AX, DX
	JLS       lenloop
	LEAL      1(DX), AX       // len = match->length + 1

	ADDQ $4, R10
	CMPQ R10, BX
	JNE  match
	MOVQ mstart-16(SP), BX    // cache_ptr -= num_matches
	JMP  store

overrun:
	MOVQ $0, DX
	MOVB AX, (DX)
	JMP  overrun
