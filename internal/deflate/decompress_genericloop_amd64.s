//go:build amd64 && !appengine && !noasm && !purego && gc

// The generic loop of decompressDefault (decompress_generic.go: libdeflate
// v1.26 lib/decompress_template.h generic_loop, Copyright 2016 Eric
// Biggers, MIT; see NOTICE) for the items that start with at least 8 input
// bytes left, so every refill is REFILL_BITS_BRANCHLESS. It is the Go loop
// step for step: the same refills, consumption order, checks, reads and
// writes (the word-at-a-time match copy included), except for the literal
// run below. The other differences are the entry and exit (offsets turned
// into pointers and back, the state passed as arguments and results) and
// that it returns at the first item that starts with fewer than 8 input
// bytes left, where the Go loop takes over.
//
// Literal run (not in the Go loop or C): when 8 input bytes are still left
// after an item's refill, up to 3 literals from the main table (at most
// LITLEN_TABLEBITS = 11 bits each, 33 <= CONSUMABLE_NBITS = 56) are decoded
// with that one refill. The Go loop refills before each of them, but those
// refills only add bits that are already in bitbuf or not needed yet: the
// second is branchless, and the third, byte-wise when the second left
// fewer than 8 bytes, reads at most 2 of the 6 or more real bytes left.
// They add no overread bytes and cannot fail. The output, the bit position
// and every result are the same.

#include "textflag.h"

// Registers: BX bitbuf, R8 bitsleft (only the low byte is meaningful, as in
// C), SI in_next, DI out_next, DX entry, BP saved_bitbuf, R9 litlen table,
// R10 offset table, R11 litlen_tablebits, R12 in_end, R13 out_end (the last
// five fixed for the call). AX, CX, R14 and R15 are scratch: in a match R14
// is length, R15 offset, AX dst and CX src. BP is free to use: the frame is
// non-empty, so the assembler saves BP in the prologue and restores it
// before RET.

// REFILL_BITS_BRANCHLESS with scratch t: bitbuf |= load64(in_next) <<
// (u8)bitsleft; in_next += 7 - ((bitsleft >> 3) & 7); bitsleft |=
// MAX_BITSLEFT & ~7.
#define REFILL(t) \
	MOVQ  (SI), t; \
	SHLXQ R8, t, t; \
	ORQ   t, BX; \
	MOVL  R8, t; \
	SHRL  $3, t; \
	ANDL  $7, t; \
	SUBQ  t, SI; \
	ADDQ  $7, SI; \
	ORL   $56, R8

// entry = litlen_table[bitbuf & litlen_tablemask].
#define PRELOAD_LITLEN \
	BZHIQ R11, BX, DX; \
	MOVL  (R9)(DX*4), DX

// saved_bitbuf = bitbuf; bitbuf >>= (u8)entry; bitsleft -= entry.
#define CONSUME \
	MOVQ  BX, BP; \
	SHRXQ DX, BX, BX; \
	SUBL  DX, R8

// entry = table[(entry >> 16) + EXTRACT_VARBITS(bitbuf, (entry >> 8) &
// 0x3F)]: the subtable entry. Clobbers AX, CX.
#define SUBTABLE(table) \
	MOVL  DX, AX; \
	SHRL  $8, AX; \
	ANDL  $0x3F, AX; \
	BZHIQ AX, BX, AX; \
	MOVL  DX, CX; \
	SHRL  $16, CX; \
	ADDL  CX, AX; \
	MOVL  (table)(AX*4), DX

// dst = (entry >> 16) + (EXTRACT_VARBITS8(saved_bitbuf, entry) >> (u8)(entry
// >> 8)): a match length or offset. Clobbers AX, CX. BZHI takes the whole
// low byte of entry as the bit count, where the Go loop masks with entry &
// 63: the same, because the low byte of every length and offset entry is at
// most 28 (decompress_generic.go:17-20). For the offset the Go loop extracts
// from bitbuf before consuming the entry; that is saved_bitbuf here.
#define VALUE(dst) \
	BZHIQ DX, BP, dst; \
	MOVL  DX, CX; \
	SHRL  $8, CX; \
	SHRXQ CX, dst, dst; \
	MOVL  DX, AX; \
	SHRL  $16, AX; \
	ADDQ  AX, dst

// A literal from a main-table entry: if out_next == out_end, no room
// (the Go loop returns libdeflateInsufficientSpace); else consume the entry
// and store the byte. Clobbers R14.
#define LITERAL \
	CMPQ  DI, R13; \
	JAE   noSpace; \
	MOVL  DX, R14; \
	SHRL  $16, R14; \
	SHRXQ DX, BX, BX; \
	SUBL  DX, R8; \
	MOVB  R14, (DI); \
	INCQ  DI

// BOUNDS:
// (1) Input reads are the 8-byte REFILL loads at in_next only, at most one
//     per item (at its start; none for the 2nd and 3rd literal of a run),
//     each after the test in_next + 8 <= in_end (label loop). Nothing else
//     reads in.
// (2) Output writes: a literal is stored at out_next only after out_next <
//     out_end. A match is copied only after length <= out_end - out_next
//     (then out_next += length <= out_end); the word copy (offset >= 8)
//     writes 8-byte words from the old out_next while below the new one, so
//     it ends before the new out_next + 7, and it runs only when out_end -
//     out_next >= 7 for the new out_next; otherwise the copy is a byte at a
//     time up to the new out_next. The same tests guard the Go loop's
//     bounds-checked accesses.
// (3) Match source reads start at src = out_next - offset with offset <=
//     out_next - out checked first (else exit with fastloopBadData before
//     any copy), so src >= out; they end below the write end (src < dst),
//     and each word or byte is read after the earlier ones are written, as
//     in the Go loop.
// (4) Table reads: the litlen main index is bzhi(bitbuf, tablebits) <
//     2^11 <= LITLEN_ENOUGH (tablebits is clamped to 11 at entry; it is
//     always <= LITLEN_TABLEBITS = 11, buildDecodeTable); the offset main
//     index is the low 8 bits (OFFSET_TABLEBITS). Subtable entries are in
//     the table by the TABLE INVARIANT of decompress_fastloop_amd64.s (5).
// (5) Only AX..R15 are used, BP saved and restored by the frame; nothing is
//     written to the stack.
// The call ends: every item consumes at least one bit (every decode table
// entry has a nonzero length) and in_next never decreases, so it runs at
// most 8 * len(in) + 64 items.
TEXT ·decompressGenericAsm(SB), NOSPLIT, $8-144
	MOVQ in_base+0(FP), SI
	MOVQ in_len+8(FP), R12
	ADDQ SI, R12
	MOVQ out_base+24(FP), DI
	MOVQ out_len+32(FP), R13
	ADDQ DI, R13
	MOVQ litlenTable+48(FP), R9
	MOVQ offsetTable+56(FP), R10
	MOVL tablebits+64(FP), R11
	CMPL R11, $11
	JLS  tablebitsOK
	MOVL $11, R11

tablebitsOK:
	MOVQ bitbuf+72(FP), BX
	MOVL bitsleft+80(FP), R8
	ADDQ inNext+88(FP), SI
	ADDQ outNext+96(FP), DI

	PCALIGN $32

loop:
	// An item starts: with fewer than 8 input bytes left, the refill
	// would not be branchless; the Go loop continues.
	LEAQ 8(SI), AX
	CMPQ AX, R12
	JHI  done
	REFILL(AX)
	PRELOAD_LITLEN
	TESTL DX, DX
	JNS   notLiteral // !(entry & HUFFDEC_LITERAL)

	// A main-table literal; with 8 input bytes left after the refill, up
	// to 3 of them (the literal run, see the top).
	LEAQ 8(SI), AX
	CMPQ AX, R12
	JHI  oneLiteral
	LITERAL
	PRELOAD_LITLEN
	TESTL DX, DX
	JNS   loop
	LITERAL
	PRELOAD_LITLEN
	TESTL DX, DX
	JNS   loop

oneLiteral:
	LITERAL
	JMP loop

notLiteral:
	CONSUME
	TESTL $0x4000, DX // HUFFDEC_SUBTABLE_POINTER
	JZ    notSubtable

	// Litlen subtable: load and consume the subtable entry.
	SUBTABLE(R9)
	CONSUME
	TESTL DX, DX
	JNS   notSubtable

	// A literal that required a subtable.
	CMPQ DI, R13
	JAE  noSpace
	MOVL DX, R14
	SHRL $16, R14
	MOVB R14, (DI)
	INCQ DI
	JMP  loop

notSubtable:
	TESTL $0x2000, DX // HUFFDEC_END_OF_BLOCK
	JNZ   endOfBlock

	// Match length; it must fit in the output.
	VALUE(R14)
	MOVQ R13, AX
	SUBQ DI, AX
	CMPQ R14, AX
	JHI  noSpace

	// Offset entry: offset_table[bitbuf & BITMASK(OFFSET_TABLEBITS)]; no
	// refill (CAN_CONSUME(LENGTH_MAXBITS + OFFSET_MAXBITS)).
	MOVBQZX BX, AX
	MOVL    (R10)(AX*4), DX
	TESTL   $0x8000, DX // HUFFDEC_EXCEPTIONAL
	JZ      offsetEntry
	SHRQ    $8, BX // OFFSET_TABLEBITS
	SUBL    $8, R8
	SUBTABLE(R10)

offsetEntry:
	CONSUME
	VALUE(R15)

	// SAFETY_CHECK(offset <= out_next - (const u8 *)out).
	MOVQ DI, AX
	SUBQ out_base+24(FP), AX
	CMPQ R15, AX
	JHI  badData

	MOVQ DI, AX  // dst
	MOVQ DI, CX
	SUBQ R15, CX // src
	ADDQ R14, DI // out_next += length

	// Word at a time when offset >= 8 and the overrun (at most 7 bytes
	// past out_next) fits in out, else a byte at a time.
	CMPQ R15, $8
	JCS  copyBytes
	MOVQ R13, R14
	SUBQ DI, R14
	CMPQ R14, $7
	JLT  copyBytes

copyWords:
	MOVQ (CX), R14
	MOVQ R14, (AX)
	ADDQ $8, CX
	ADDQ $8, AX
	CMPQ AX, DI
	JCS  copyWords
	JMP  loop

copyBytes:
	MOVB (CX), R14
	MOVB R14, (AX)
	INCQ CX
	INCQ AX
	CMPQ AX, DI
	JCS  copyBytes
	JMP  loop

done:
	MOVQ $0, R14 // fastloopContinue
	JMP  exit

endOfBlock:
	MOVQ $1, R14 // fastloopEndOfBlock
	JMP  exit

badData:
	MOVQ $2, R14 // fastloopBadData
	JMP  exit

noSpace:
	MOVQ $3, R14 // fastloopInsufficientSpace

exit:
	SUBQ in_base+0(FP), SI
	SUBQ out_base+24(FP), DI
	MOVQ BX, bitbufRet+104(FP)
	MOVL R8, bitsleftRet+112(FP)
	MOVQ SI, inNextRet+120(FP)
	MOVQ DI, outNextRet+128(FP)
	MOVQ R14, status+136(FP)
	RET
