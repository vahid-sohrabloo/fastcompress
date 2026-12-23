//go:build amd64 && !appengine && !noasm && !purego && gc

// Port of libdeflate v1.26 lib/x86/adler32_template.h (Copyright 2016 Eric
// Biggers, MIT; see internal/deflate/NOTICE): adler32_x86_avx2, the VL=32,
// USE_VNNI=0 instance (psadbw + punpck/paddw, pmaddwd after the loop),
// without aligning p for long inputs. The last len%64 bytes are not done
// with ADLER32_CHUNK: 16-byte blocks go through pmaddubsw/pmaddwd into the
// same vector sums, then a byte loop does the rest.

#include "textflag.h"

// The 16-bit multipliers [64, 63, ..., 1], ordered to match vpunpck{l,h}bw
// on 128-bit lanes. C: raw_mults (VL == 32)
DATA adlerMults<>+0(SB)/8, $0x003d003e003f0040
DATA adlerMults<>+8(SB)/8, $0x0039003a003b003c
DATA adlerMults<>+16(SB)/8, $0x002d002e002f0030
DATA adlerMults<>+24(SB)/8, $0x0029002a002b002c
DATA adlerMults<>+32(SB)/8, $0x0035003600370038
DATA adlerMults<>+40(SB)/8, $0x0031003200330034
DATA adlerMults<>+48(SB)/8, $0x0025002600270028
DATA adlerMults<>+56(SB)/8, $0x0021002200230024
DATA adlerMults<>+64(SB)/8, $0x001d001e001f0020
DATA adlerMults<>+72(SB)/8, $0x0019001a001b001c
DATA adlerMults<>+80(SB)/8, $0x000d000e000f0010
DATA adlerMults<>+88(SB)/8, $0x0009000a000b000c
DATA adlerMults<>+96(SB)/8, $0x0015001600170018
DATA adlerMults<>+104(SB)/8, $0x0011001200130014
DATA adlerMults<>+112(SB)/8, $0x0005000600070008
DATA adlerMults<>+120(SB)/8, $0x0001000200030004
GLOBL adlerMults<>(SB), RODATA|NOPTR, $128

// The tail's 16-byte step: bytes [16, 15, ..., 1] for pmaddubsw, then eight
// 16-bit 1s for pmaddwd, then zeroes (both are read as 32 bytes; the upper
// 16 bytes multiply zeroes).
DATA adlerTail<>+0(SB)/8, $0x090a0b0c0d0e0f10
DATA adlerTail<>+8(SB)/8, $0x0102030405060708
DATA adlerTail<>+16(SB)/8, $0x0001000100010001
DATA adlerTail<>+24(SB)/8, $0x0001000100010001
DATA adlerTail<>+32(SB)/8, $0
DATA adlerTail<>+40(SB)/8, $0
GLOBL adlerTail<>(SB), RODATA|NOPTR, $48

// MOD65521(r): r %= 65521 for a 32-bit r (zero-extended in the register),
// as r - (r*0x80078071 >> 47)*65521 (exact for every uint32). Clobbers R9.
#define MOD65521(r) \
	MOVQ  r, R9; \
	IMULQ R10, R9; \
	SHRQ  $47, R9; \
	IMULL $65521, R9; \
	SUBL  R9, r

// func updateAVX2(adler uint32, p *byte, n int) uint32
// Preconditions: n > 0, p holds n bytes.
TEXT ·updateAVX2(SB), NOSPLIT, $0-28
	MOVL adler+0(FP), BX
	MOVQ p+8(FP), SI
	MOVQ n+16(FP), CX
	MOVL BX, R8
	SHRL $16, R8             // s2
	ANDL $0xFFFF, BX         // s1
	MOVL $0x80078071, R10    // MOD65521 multiplier (zero-extended)

	VMOVDQU adlerMults<>+0(SB), Y12
	VMOVDQU adlerMults<>+32(SB), Y13
	VMOVDQU adlerMults<>+64(SB), Y14
	VMOVDQU adlerMults<>+96(SB), Y15
	VPXOR   Y10, Y10, Y10    // zeroes

chunk:
	// DX = min(n, 5504): MAX_CHUNK_LEN (5552) rounded down to 64 bytes,
	// so the 16-bit byte sums reach at most 86*255. Only the last chunk
	// can have a tail: DX%64 bytes, of which R11 = DX%64 &^ 15 go through
	// the 16-byte step and DX%16 through the byte loop.
	MOVQ    $5504, DX
	CMPQ    CX, DX
	CMOVQLT CX, DX
	SUBQ    DX, CX
	MOVQ    DX, R11
	ANDQ    $48, R11

	// s2 += s1 * (bytes before the byte loop)
	MOVL  DX, R9
	ANDL  $~15, R9
	IMULL BX, R9
	ADDL  R9, R8

	VPXOR Y0, Y0, Y0         // v_s1
	VPXOR Y1, Y1, Y1         // v_s1_sums
	VPXOR Y2, Y2, Y2         // v_byte_sums_a
	VPXOR Y3, Y3, Y3         // v_byte_sums_b
	VPXOR Y4, Y4, Y4         // v_byte_sums_c
	VPXOR Y5, Y5, Y5         // v_byte_sums_d

	MOVQ DX, R9
	ANDQ $~63, R9
	JZ   vecdone

loop:
	VMOVDQU    (SI), Y6
	VMOVDQU    32(SI), Y7
	VPADDD     Y0, Y1, Y1
	VPUNPCKLBW Y10, Y6, Y8
	VPADDW     Y8, Y2, Y2
	VPUNPCKHBW Y10, Y6, Y9
	VPADDW     Y9, Y3, Y3
	VPUNPCKLBW Y10, Y7, Y8
	VPADDW     Y8, Y4, Y4
	VPUNPCKHBW Y10, Y7, Y9
	VPADDW     Y9, Y5, Y5
	VPSADBW    Y10, Y6, Y6
	VPSADBW    Y10, Y7, Y7
	VPADDD     Y6, Y7, Y6
	VPADDD     Y6, Y0, Y0
	ADDQ       $64, SI
	SUBQ       $64, R9
	JNZ        loop

vecdone:
	// v_s2 = 64*v_s1_sums + [64, 63, ..., 1] * v_byte_sums
	VPSLLD   $6, Y1, Y1
	VPMADDWD Y12, Y2, Y2
	VPMADDWD Y13, Y3, Y3
	VPMADDWD Y14, Y4, Y4
	VPMADDWD Y15, Y5, Y5
	VPADDD   Y2, Y1, Y1
	VPADDD   Y3, Y4, Y4
	VPADDD   Y4, Y1, Y1
	VPADDD   Y5, Y1, Y1

	// 16-byte blocks: v_s2 += 16*v_s1 + [16, ..., 1] * block, v_s1 +=
	// block sums. The 16-byte load leaves the upper lane of Y6 zero.
	TESTQ R11, R11
	JZ    reduce

tail16:
	VMOVDQU    (SI), X6
	VPSLLD     $4, Y0, Y8
	VPADDD     Y8, Y1, Y1
	VPMADDUBSW adlerTail<>+0(SB), Y6, Y7
	VPMADDWD   adlerTail<>+16(SB), Y7, Y7
	VPADDD     Y7, Y1, Y1
	VPSADBW    Y10, Y6, Y6
	VPADDD     Y6, Y0, Y0
	ADDQ       $16, SI
	SUBQ       $16, R11
	JNZ        tail16

reduce:
	// reduce_to_32bits: v_s1 holds its sums in the even 32-bit elements.
	VEXTRACTI128 $1, Y0, X6
	VPADDD       X6, X0, X0
	VEXTRACTI128 $1, Y1, X7
	VPADDD       X7, X1, X1
	VPSHUFD      $0x31, X1, X7
	VPADDD       X7, X1, X1
	VPSHUFD      $0x02, X0, X6
	VPADDD       X6, X0, X0
	VPSHUFD      $0x02, X1, X7
	VPADDD       X7, X1, X1
	VMOVD        X0, R9
	ADDL         R9, BX
	VMOVD        X1, R9
	ADDL         R9, R8

	// The last DX%16 bytes, one at a time.
	ANDQ $15, DX
	JZ   mod

tail1:
	MOVBLZX (SI), R9
	ADDL    R9, BX
	ADDL    BX, R8
	INCQ    SI
	DECQ    DX
	JNZ     tail1

mod:
	MOD65521(BX)
	MOD65521(R8)
	TESTQ CX, CX
	JNZ   chunk

	VZEROUPPER
	SHLL $16, R8
	ORL  BX, R8
	MOVL R8, ret+24(FP)
	RET
