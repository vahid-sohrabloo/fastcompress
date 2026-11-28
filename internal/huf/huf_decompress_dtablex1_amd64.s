//go:build amd64 && !appengine && !noasm && !purego && gc

// The symbol sort and table fill of libzstd v1.5.7
// lib/decompress/huf_decompress.c (Copyright (c) Meta Platforms, Inc. and
// affiliates; BSD/GPLv2 dual license): the second half of
// HUF_readDTableX1_wksp, as fillDTableX1Go has it. C has no assembly here;
// it fills with 64-bit stores, this with 128-bit ones from 8 entries up.

#include "textflag.h"

// SORT(u): the weight in the low 4 bits of AX belongs to symbol R10 + u:
// symbols[rankStart[w]] = symbol, rankStart[w]++. Clobbers CX, DX, R12.
#define SORT(u) \
	MOVL AX, CX; \
	ANDL $15, CX; \
	MOVL (R8)(CX*4), DX; \
	LEAL 1(DX), R12; \
	MOVL R12, (R8)(CX*4); \
	ANDL $255, DX; \
	LEAL u(R10), R12; \
	MOVB R12, (BX)(DX*1)

// func fillDTableX1Asm(dt *uint16, huffWeight, symbols *byte, rankVal, rankStart *uint32, nbSymbols, tableLog uint)
//
// BOUNDS:
// (1) Weight reads: huffWeight[n:n+4] with n+4 <= nbSymbols, then
//     huffWeight[n] with n < nbSymbols <= 256 (precondition).
// (2) rankStart[w&15]: 16 entries. symbols writes are at an index masked to
//     255.
// (3) rankVal[w] with 0 <= w <= tableLog <= 12: 13 entries.
// (4) symbols reads: [R9, R9+count) for the weights in turn, R9 starting at
//     rankVal[0]; it ends at the sum of the counts, at most 256
//     (precondition).
// (5) Table writes: each symbol of weight w writes exactly 1 << (w-1)
//     entries at DI, which then advances by as many, so the writes end at
//     the sum of count << (w-1) entries, which dt holds (precondition). A
//     run of 16 entries or more is a multiple of 16, written 16 at a time.
// (6) Frame $0-56: no locals, no calls.
TEXT ·fillDTableX1Asm(SB), NOSPLIT, $0-56
	MOVQ huffWeight+8(FP), SI
	MOVQ symbols+16(FP), BX
	MOVQ rankStart+32(FP), R8
	MOVQ nbSymbols+40(FP), R9

	// sort the symbols by weight, four weights a step
	XORQ R10, R10     // n
	LEAQ -3(R9), R11  // n+4 <= nbSymbols while n < nbSymbols-3

sort4:
	CMPQ R10, R11
	JGE  sort1
	MOVL (SI)(R10*1), AX
	SORT(0)
	SHRL $8, AX
	SORT(1)
	SHRL $8, AX
	SORT(2)
	SHRL $8, AX
	SORT(3)
	ADDQ $4, R10
	JMP  sort4

sort1:
	CMPQ    R10, R9
	JGE     fill
	MOVBLZX (SI)(R10*1), AX
	SORT(0)
	INCQ    R10
	JMP     sort1

fill:
	// R8 rankVal, R9 the next index in symbols, R10 the weight w, R11
	// tableLog, DI the next table entry.
	MOVQ dt+0(FP), DI
	MOVQ rankVal+24(FP), R8
	MOVQ tableLog+48(FP), R11
	MOVL (R8), R9
	MOVQ $1, R10
	MOVQ $0x0001000100010001, DX

weight:
	CMPQ R10, R11
	JHI  done
	MOVL (R8)(R10*4), R12 // count
	TESTQ R12, R12
	JEQ  next
	LEAQ 1(R11), AX
	SUBQ R10, AX          // nbBits = tableLog+1-w
	LEAQ (BX)(R9*1), SI   // the weight's symbols
	ADDQ R12, R9
	LEAQ (SI)(R12*1), R13 // their end
	CMPQ R10, $2
	JCS  run1
	JEQ  run2
	CMPQ R10, $4
	JCS  run4
	JEQ  run8
	MOVQ R10, CX
	MOVQ $1, R15
	SHLQ CX, R15          // 1<<w bytes: 1<<(w-1) entries

runLong:
	MOVBLZX    (SI), CX
	SHLQ       $8, CX
	ORQ        AX, CX     // the entry {nbBits, symbol}
	IMULQ      DX, CX     // four times
	MOVQ       CX, X0
	PUNPCKLQDQ X0, X0
	LEAQ       (DI)(R15*1), R14

store32:
	MOVOU X0, (DI)
	MOVOU X0, 16(DI)
	ADDQ  $32, DI
	CMPQ  DI, R14
	JCS   store32
	INCQ  SI
	CMPQ  SI, R13
	JCS   runLong
	JMP   next

run1:
	MOVBLZX (SI), CX
	SHLL    $8, CX
	ORL     AX, CX
	MOVW    CX, (DI)
	ADDQ    $2, DI
	INCQ    SI
	CMPQ    SI, R13
	JCS     run1
	JMP     next

run2:
	MOVBLZX (SI), CX
	SHLL    $8, CX
	ORL     AX, CX
	IMULL   $0x00010001, CX
	MOVL    CX, (DI)
	ADDQ    $4, DI
	INCQ    SI
	CMPQ    SI, R13
	JCS     run2
	JMP     next

run4:
	MOVBLZX (SI), CX
	SHLQ    $8, CX
	ORQ     AX, CX
	IMULQ   DX, CX
	MOVQ    CX, (DI)
	ADDQ    $8, DI
	INCQ    SI
	CMPQ    SI, R13
	JCS     run4
	JMP     next

run8:
	MOVBLZX    (SI), CX
	SHLQ       $8, CX
	ORQ        AX, CX
	IMULQ      DX, CX
	MOVQ       CX, X0
	PUNPCKLQDQ X0, X0
	MOVOU      X0, (DI)
	ADDQ       $16, DI
	INCQ       SI
	CMPQ       SI, R13
	JCS        run8

next:
	INCQ R10
	JMP  weight

done:
	RET
