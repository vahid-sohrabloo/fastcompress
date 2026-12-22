// Body of compress1XAsmBMI2x10 and compress1XAsmBMI2x10n, included after
// their TEXT line with LAST defined (see LOOP10).
	MOVQ dst+0(FP), R10
	MOVQ dstLen+8(FP), R11
	LEAQ -8(R10)(R11*1), R11
	MOVQ src+16(FP), SI
	MOVQ srcLen+24(FP), DX
	MOVQ ct+32(FP), DI
	XORL R8, R8
	XORL R9, R9
	// first srcLen % 5 symbols, from the end (at most 4 codes)
	MOVQ DX, AX
	MOVQ $0xCCCCCCCCCCCCCCCD, CX
	MULQ CX                 // DX:AX = srcLen * ceil(2^66 / 5)
	SHRQ $2, DX             // srcLen / 5
	MOVQ DX, R14
	LEAQ (DX)(DX*4), CX
	MOVQ srcLen+24(FP), DX
	SUBQ DX, CX
	NEGQ CX                 // srcLen % 5

x10rem:
	TESTQ CX, CX
	JEQ   x10odd
	DECQ  CX
	DECQ  DX
	MOVBLZX (SI)(DX*1), BX
	MOVQ    (DI)(BX*8), AX
	SHRXQ   AX, R8, R8
	ORQ     AX, R8
	ADDQ    AX, R9
	JMP   x10rem

x10odd:
	FLUSHF
	// an odd number of 5-code groups: one group first
	TESTQ $1, R14
	JEQ   x10check
	SUBQ  $5, DX
	GROUP5(0)
	MERGE
	FLUSHF

x10check:
	TESTQ DX, DX
	JEQ   x10close
	LEAQ  (SI)(DX*1), R14
	PCALIGN $16

x10loop:
	LOOP10
	CMPQ R14, SI
	JNE  x10loop

x10close:
	MOVQ dst+0(FP), R11     // LOOP10 clobbers R11
	MOVQ dstLen+8(FP), AX
	LEAQ -8(R11)(AX*1), R11
	SHRQ $1, R8
	MOVQ $0x8000000000000000, AX
	ORQ  AX, R8
	INCQ R9
	FLUSHX
	CMPQ R10, R11
	JAE  x10overflow
	MOVQ R9, CX
	SUBQ dst+0(FP), R10
	TESTQ CX, CX
	JEQ  x10nopad
	INCQ R10

x10nopad:
	MOVQ R10, ret+40(FP)
	RET

x10overflow:
	MOVQ $0, ret+40(FP)
	RET
