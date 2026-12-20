//go:build amd64 && !appengine && !noasm && !purego && gc

#include "textflag.h"

// func samplePairsAsm(p *byte, part, piece int, maxPairs uint32) bool
//
// Registers: SI p, BX part, CX piece, DX part-piece, R8 i, R9 i*part,
// R11 the piece's start (then the current byte), R12 its end, DI the
// counts ([256]uint16 at counts-512(SP)), AX the pairs.
TEXT ·samplePairsAsm(SB), $512-33
	MOVQ p+0(FP), SI
	MOVQ part+8(FP), BX
	MOVQ piece+16(FP), CX
	MOVQ BX, DX
	SUBQ CX, DX

	// Prefetch the first and last byte of each piece.
	XORQ R8, R8
	XORQ R9, R9

prefetch:
	IMUL3Q $158, R8, R10
	ANDQ   $255, R10
	IMULQ  DX, R10
	SHRQ   $8, R10
	ADDQ   R9, R10
	LEAQ   (SI)(R10*1), R11
	PREFETCHT0 (R11)
	PREFETCHT0 -1(R11)(CX*1)
	INCQ   R8
	ADDQ   BX, R9
	CMPQ   R8, $16
	JB     prefetch

	// Zero the counts.
	LEAQ  counts-512(SP), DI
	PXOR  X0, X0
	MOVQ  $0, R8

zero:
	MOVOU X0, (DI)(R8*1)
	MOVOU X0, 16(DI)(R8*1)
	MOVOU X0, 32(DI)(R8*1)
	MOVOU X0, 48(DI)(R8*1)
	ADDQ  $64, R8
	CMPQ  R8, $512
	JB    zero

	XORL AX, AX
	XORQ R8, R8
	XORQ R9, R9

piece:
	IMUL3Q $158, R8, R10
	ANDQ   $255, R10
	IMULQ  DX, R10
	SHRQ   $8, R10
	ADDQ   R9, R10
	LEAQ   (SI)(R10*1), R11
	LEAQ   (R11)(CX*1), R12

byte:
	MOVBLZX (R11), R13
	MOVWLZX (DI)(R13*2), R14
	ADDL    R14, AX
	INCW    (DI)(R13*2)
	INCQ    R11
	CMPQ    R11, R12
	JB      byte

	// The count only grows: a piece past the bound decides.
	CMPL AX, maxPairs+24(FP)
	JA   over
	INCQ R8
	ADDQ BX, R9
	CMPQ R8, $16
	JB   piece
	MOVB $1, ret+32(FP)
	RET

over:
	MOVB $0, ret+32(FP)
	RET
