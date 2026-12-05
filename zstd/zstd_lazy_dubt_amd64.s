//go:build amd64 && !appengine && !noasm && !purego && gc

#include "textflag.h"

// Shared by insertDUBT1Asm, dubtSearchAsm and the inline loops of
// dubtFindBestMatchAsm: DI bt, SI b, R8 ip, R9 iend, BX b+ip,
// R10 commonLengthSmaller, R11 commonLengthLarger, R12 smallerPtr,
// R13 largerPtr, R14 matchIndex, R15 nbCompares, AX/CX/DX scratch.
// Frame: 0(SP) dummy32, 8(SP) nextPtr.

// MATCHLEN: CX = matchIndex's position, DX = min(cls, cll) + ZSTD_count
// from there (C's matchLength); 8(SP) = &bt[2*(matchIndex&btMask)].
// Jumps to bad if the candidate is not before ip.
#define MATCHLEN(btMask, baseIdx, bad, cnt8, cdiff, ctail, cdone) \
	MOVL  R14, AX; \
	ANDL  btMask, AX; \
	LEAQ  (DI)(AX*8), AX; \
	MOVQ  AX, 8(SP); \
	MOVQ  R10, DX; \
	CMPQ  R11, DX; \
	CMOVQLT R11, DX; \
	MOVL  R14, CX; \
	SUBL  baseIdx, CX; \
	CMPQ  CX, R8; \
	JAE   bad; \
cnt8: \
	LEAQ  8(R8)(DX*1), AX; \
	CMPQ  AX, R9; \
	JA    ctail; \
	LEAQ  (SI)(CX*1), AX; \
	MOVQ  (AX)(DX*1), AX; \
	XORQ  (BX)(DX*1), AX; \
	JNE   cdiff; \
	ADDQ  $8, DX; \
	JMP   cnt8; \
cdiff: \
	BSFQ  AX, AX; \
	SHRQ  $3, AX; \
	ADDQ  AX, DX; \
	JMP   cdone; \
ctail: \
	LEAQ  (R8)(DX*1), AX; \
	CMPQ  AX, R9; \
	JAE   cdone; \
	LEAQ  (SI)(CX*1), AX; \
	MOVBLZX (AX)(DX*1), AX; \
	CMPB  AX, (BX)(DX*1); \
	JNE   cdone; \
	INCQ  DX; \
	JMP   ctail; \
cdone:

// DUBTINSERT and DUBTSEARCH: the loops of insertDUBT1Asm and dubtSearchAsm
// (see them), also run inline by dubtFindBestMatchAsm. The operands are pwl
// windowLow, pbl btLow, pbm btMask, pbi baseIdx and (search only) pcu curr;
// the L arguments are labels. Each loop ends by jumping to (or falling
// through to) Lend. A macro body cannot hold comments, so its steps are
// described here.
//
// Both: after MATCHLEN, a match reaching iend stops the walk (equal: no way
// to know if inf or sup); otherwise the byte after the common part decides
// whether the candidate is smaller than the current position (link it
// through smallerPtr, follow its larger child) or larger (link it through
// largerPtr, follow its smaller child), and the walk stops (pointer to the
// dummy32 slot) when the candidate is at or below btLow.
#define DUBTINSERT(pwl, pbl, pbm, pbi, Lloop, Lend, Lbad, Lsmallstop, Llarger, Llargestop, Lcnt8, Lcdiff, Lctail, Lcdone) \
Lloop: \
	TESTL R15, R15 \
	JEQ   Lend \
	CMPL  R14, pwl \
	JLS   Lend \
	MATCHLEN(pbm, pbi, Lbad, Lcnt8, Lcdiff, Lctail, Lcdone) \
	LEAQ  (R8)(DX*1), AX \
	CMPQ  AX, R9 \
	JEQ   Lend \
	LEAQ  (SI)(CX*1), AX \
	MOVBLZX (AX)(DX*1), AX \
	CMPB  AX, (BX)(DX*1) \
	JAE   Llarger \
	MOVL  R14, (R12) \
	MOVQ  DX, R10 \
	CMPL  R14, pbl \
	JLS   Lsmallstop \
	MOVQ  8(SP), AX \
	LEAQ  4(AX), R12 \
	MOVL  4(AX), R14 \
	DECL  R15 \
	JMP   Lloop \
Lsmallstop: \
	LEAQ 0(SP), R12 \
	JMP  Lend \
Llarger: \
	MOVL R14, (R13) \
	MOVQ DX, R11 \
	CMPL R14, pbl \
	JLS  Llargestop \
	MOVQ 8(SP), R13 \
	MOVL (R13), R14 \
	DECL R15 \
	JMP  Lloop \
Llargestop: \
	LEAQ 0(SP), R13

// DUBTSEARCH, for a match longer than bestLength (16(SP)), as C:
//   if matchLength > matchEndIdx - matchIndex: matchEndIdx = matchIndex +
//   matchLength (28(SP));
//   if 4*(matchLength - bestLength) > highbit32(curr - matchIndex + 1) -
//   highbit32(offBase): bestLength = matchLength, offBase (24(SP)) = curr -
//   matchIndex + 3 (OFFSET_TO_OFFBASE). The two BSRL results are 32-bit,
//   zero-extended. That arithmetic uses CX, so Lnobest re-derives CX (the
//   candidate's position, matchIndex - baseIdx) before the byte compare.
#define DUBTSEARCH(pwl, pbl, pbm, pbi, pcu, Lloop, Lend, Lbad, Lendok, Lnobest, Lnotbetter, Lsmallstop, Llarger, Llargestop, Lcnt8, Lcdiff, Lctail, Lcdone) \
Lloop: \
	TESTL R15, R15 \
	JEQ   Lend \
	CMPL  R14, pwl \
	JLS   Lend \
	MATCHLEN(pbm, pbi, Lbad, Lcnt8, Lcdiff, Lctail, Lcdone) \
	CMPQ  DX, 16(SP) \
	JLE   Lnotbetter \
	MOVL  28(SP), AX \
	SUBL  R14, AX \
	CMPQ  DX, AX \
	JLS   Lendok \
	LEAL  (R14)(DX*1), AX \
	MOVL  AX, 28(SP) \
Lendok: \
	MOVL  pcu, AX \
	SUBL  R14, AX \
	INCL  AX \
	BSRL  AX, AX \
	BSRL  24(SP), CX \
	SUBQ  CX, AX \
	MOVQ  DX, CX \
	SUBQ  16(SP), CX \
	SHLQ  $2, CX \
	CMPQ  CX, AX \
	JLE   Lnobest \
	MOVQ  DX, 16(SP) \
	MOVL  pcu, AX \
	SUBL  R14, AX \
	ADDL  $3, AX \
	MOVL  AX, 24(SP) \
Lnobest: \
	MOVL  R14, CX \
	SUBL  pbi, CX \
	LEAQ  (R8)(DX*1), AX \
	CMPQ  AX, R9 \
	JEQ   Lend \
Lnotbetter: \
	LEAQ  (SI)(CX*1), AX \
	MOVBLZX (AX)(DX*1), AX \
	CMPB  AX, (BX)(DX*1) \
	JAE   Llarger \
	MOVL  R14, (R12) \
	MOVQ  DX, R10 \
	CMPL  R14, pbl \
	JLS   Lsmallstop \
	MOVQ  8(SP), AX \
	LEAQ  4(AX), R12 \
	MOVL  4(AX), R14 \
	DECL  R15 \
	JMP   Lloop \
Lsmallstop: \
	LEAQ 0(SP), R12 \
	JMP  Lend \
Llarger: \
	MOVL R14, (R13) \
	MOVQ DX, R11 \
	CMPL R14, pbl \
	JLS  Llargestop \
	MOVQ 8(SP), R13 \
	MOVL (R13), R14 \
	DECL R15 \
	JMP  Lloop \
Llargestop: \
	LEAQ 0(SP), R13

// func insertDUBT1Asm(bt *uint32, b *byte, ip, iend int, curr, baseIdx, btMask, nbCompares, btLow, windowLow uint32) bool
//
// C: zstd_lazy.c:ZSTD_insertDUBT1 (noDict).
TEXT ·insertDUBT1Asm(SB), NOSPLIT, $16-57
	MOVQ bt+0(FP), DI
	MOVQ b+8(FP), SI
	MOVQ ip+16(FP), R8
	MOVQ iend+24(FP), R9
	LEAQ (SI)(R8*1), BX
	XORL R10, R10
	XORL R11, R11
	MOVL curr+32(FP), AX
	ANDL btMask+40(FP), AX
	LEAQ (DI)(AX*8), R12        // smallerPtr = &bt[2*(curr&btMask)]
	LEAQ 4(R12), R13            // largerPtr
	MOVL (R12), R14             // matchIndex = *smallerPtr
	MOVL nbCompares+44(FP), R15
	MOVB $1, ret+56(FP)

	DUBTINSERT(windowLow+52(FP), btLow+48(FP), btMask+40(FP), baseIdx+36(FP), iloop, iend, ibad, ismallstop, ilarger, ilargestop, icnt8, icdiff, ictail, icdone)

iend:
	MOVL $0, (R13)
	MOVL $0, (R12)
	RET

ibad:
	MOVB $0, ret+56(FP)
	RET

// func dubtSearchAsm(bt *uint32, b *byte, ip, iend int, curr, baseIdx, btMask, nbCompares, btLow, windowLow, matchIndex uint32) (bestLength int, offBase, matchEndIdx uint32)
//
// C: zstd_lazy.c:ZSTD_DUBT_findBestMatch, "find longest match" (noDict).
// Extra frame: 16(SP) bestLength, 24(SP) offBase, 28(SP) matchEndIdx.
TEXT ·dubtSearchAsm(SB), NOSPLIT, $32-80
	MOVQ bt+0(FP), DI
	MOVQ b+8(FP), SI
	MOVQ ip+16(FP), R8
	MOVQ iend+24(FP), R9
	LEAQ (SI)(R8*1), BX
	XORL R10, R10
	XORL R11, R11
	MOVL curr+32(FP), AX
	ANDL btMask+40(FP), AX
	LEAQ (DI)(AX*8), R12
	LEAQ 4(R12), R13
	MOVL matchIndex+56(FP), R14
	MOVL nbCompares+44(FP), R15
	MOVQ $0, 16(SP)
	MOVL $999999999, 24(SP)     // offBaseNotFound
	MOVL curr+32(FP), AX
	ADDL $9, AX
	MOVL AX, 28(SP)             // matchEndIdx = curr + 8 + 1

	DUBTSEARCH(windowLow+52(FP), btLow+48(FP), btMask+40(FP), baseIdx+36(FP), curr+32(FP), sloop, send, sbad, sendok, snobest, snotbetter, ssmallstop, slarger, slargestop, scnt8, scdiff, sctail, scdone)

send:
	MOVL $0, (R13)
	MOVL $0, (R12)
	MOVQ 16(SP), AX
	MOVQ AX, bestLength+64(FP)
	MOVL 24(SP), AX
	MOVL AX, offBase+72(FP)
	MOVL 28(SP), AX
	MOVL AX, matchEndIdx+76(FP)
	RET

sbad:
	MOVL $0, matchEndIdx+76(FP)
	RET

// TREEWALK: the smaller/larger step shared by the optimal parser's walks
// (as in insertDUBT1Asm): DX matchLength, CX match position. Continues at
// loop, or ends at end.
#define TREEWALK(btLow, loop, end, smallstop, larger, largestop) \
	LEAQ  (SI)(CX*1), AX; \
	MOVBLZX (AX)(DX*1), AX; \
	CMPB  AX, (BX)(DX*1); \
	JAE   larger; \
	MOVL  R14, (R12); \
	MOVQ  DX, R10; \
	CMPL  R14, btLow; \
	JLS   smallstop; \
	MOVQ  8(SP), AX; \
	LEAQ  4(AX), R12; \
	MOVL  4(AX), R14; \
	DECL  R15; \
	JMP   loop; \
smallstop: \
	LEAQ  0(SP), R12; \
	JMP   end; \
larger: \
	MOVL  R14, (R13); \
	MOVQ  DX, R11; \
	CMPL  R14, btLow; \
	JLS   largestop; \
	MOVQ  8(SP), R13; \
	MOVL  (R13), R14; \
	DECL  R15; \
	JMP   loop; \
largestop: \
	LEAQ  0(SP), R13

// func insertBt1Asm(bt *uint32, b *byte, ip, iend int, curr, baseIdx, btMask, nbCompares, btLow, windowLow, matchIndex uint32) (bestLength int, matchEndIdx uint32)
//
// C: zstd_opt.c:ZSTD_insertBt1 (extDict 0), the tree walk.
// Extra frame: 16(SP) bestLength, 24(SP) matchEndIdx.
TEXT ·insertBt1Asm(SB), NOSPLIT, $32-76
	MOVQ bt+0(FP), DI
	MOVQ b+8(FP), SI
	MOVQ ip+16(FP), R8
	MOVQ iend+24(FP), R9
	LEAQ (SI)(R8*1), BX
	XORL R10, R10
	XORL R11, R11
	MOVL curr+32(FP), AX
	ANDL btMask+40(FP), AX
	LEAQ (DI)(AX*8), R12        // smallerPtr = &bt[2*(curr&btMask)]
	LEAQ 4(R12), R13            // largerPtr
	MOVL matchIndex+56(FP), R14
	MOVL nbCompares+44(FP), R15
	MOVQ $8, 16(SP)             // bestLength
	MOVL curr+32(FP), AX
	ADDL $9, AX
	MOVL AX, 24(SP)             // matchEndIdx = curr + 8 + 1

bloop:
	TESTL R15, R15
	JEQ   bend
	CMPL  R14, windowLow+52(FP)
	JB    bend
	MATCHLEN(btMask+40(FP), baseIdx+36(FP), bbad, bcnt8, bcdiff, bctail, bcdone)
	CMPQ  DX, 16(SP)
	JLE   bnotbetter
	MOVQ  DX, 16(SP)
	MOVL  24(SP), AX
	SUBL  R14, AX
	CMPQ  DX, AX
	JLS   bnotbetter
	LEAL  (R14)(DX*1), AX
	MOVL  AX, 24(SP)

bnotbetter:
	LEAQ  (R8)(DX*1), AX
	CMPQ  AX, R9
	JEQ   bend                  // equal: no way to know if inf or sup
	TREEWALK(btLow+48(FP), bloop, bend, bsmallstop, blarger, blargestop)

bend:
	MOVL $0, (R13)
	MOVL $0, (R12)
	MOVQ 16(SP), AX
	MOVQ AX, bestLength+64(FP)
	MOVL 24(SP), AX
	MOVL AX, matchEndIdx+72(FP)
	RET

bbad:
	MOVL $0, matchEndIdx+72(FP)
	RET

// Fields of btAsmParams (see zstd_lazy_dubt_generic.go; TestBtAsmParamsLayout).
#define BP_BT 0
#define BP_B 8
#define BP_HASH 16
#define BP_MATCHES 24
#define BP_NEXT 32
#define BP_PRIME 40
#define BP_HSHIFT 48
#define BP_BASEIDX 56
#define BP_BTMASK 60
#define BP_NBCMP 64
#define BP_LOWEST 68
#define BP_MAXDIST 72
#define BP_ISDICT 76
#define BP_DICTLIMIT 80
#define BP_SUFF 84
#define BP_ILIMIT 88
#define BP_HASH3 104
#define BP_NEXT3 112
#define BP_H3SHIFT 120
#define BP_MLS3 124

// func btGetAllNoDictAsm(p *btAsmParams, ip int, rep *[repNum]uint32, ll0, lengthToBeat uint32) (mnum uint32, bad bool)
//
// C: zstd_opt.c:ZSTD_btGetAllMatches_internal (noDict, mls 3 to 6): no
// matches in an area skipped after a long match (curr < nextToUpdate),
// else ZSTD_updateTree_internal (each position from nextToUpdate up to ip
// inserted with ZSTD_insertBt1, extDict 0) and
// ZSTD_insertBtAndGetAllMatches. A caller that updated the tree first
// (btGetAllNoDict) has nextToUpdate == curr, for which the update does
// nothing. With mls 3 (p.mls3; the tree hashes 4 bytes as for mls 4, C's
// ZSTD_hashPtr default), repcodes compare 3 bytes (ZSTD_readMINMATCH) and
// the HC3 match finder (ZSTD_insertAndFindFirstIndexHash3, through
// *p.nextToUpdate3) runs before the tree search.
// Registers as in the functions above. Frame: 0(SP) dummy32, 8(SP)
// nextPtr, 16(SP) bestLength, 24(SP) matchEndIdx, 28(SP) mnum, 32(SP)
// curr, 36(SP) btLow, 40(SP) matchLow, 44(SP) windowLow, 48(SP) hash,
// 56(SP) p, 64(SP) btMask, 68(SP) baseIdx, 72(SP) the first candidate,
// 80(SP) the position being inserted (C's idx), 84(SP) its btLow, 88(SP)
// minMatch (3 or 4), 92(SP) the mask of its bytes in a 32-bit load.
//
// Bounds: btGetAllNoDict checks 0 < ip, ip + 8 <= iLimit <= len(b) and
// lowestValid <= curr; btAsmSetup checks the table sizes and lowestValid >=
// baseIdx. So windowLow (>= lowestValid) and matchLow lie in [baseIdx,
// curr]; a repcode is read only at an index in [windowLow, curr) (4 bytes,
// then from minMatch on below iLimit), and a tree candidate only at one >=
// matchLow (>= windowLow while updating) and (MATCHLEN) before the position
// searched. The inserted positions are in [nextToUpdate, ip) with baseIdx
// <= nextToUpdate (checked by the callers that update here), so their 8
// hashed bytes lie in b[:ip+8]. HC3 (mls 3): btAsmSetup checks 0 <
// hashLog3, len(hashTable3) >= 1<<hashLog3 and baseIdx <= nextToUpdate3,
// whose later values are all searched indices (> baseIdx); so the
// positions hashed (4 bytes each) are in [0, ip), every hash3 (a 32-bit
// value shifted right by 32 - hashLog3 <= 31) indexes hashTable3, and the
// candidate (>= matchLow >= baseIdx) is read only when its position is
// below ip (else bad), counting up to iLimit.
TEXT ·btGetAllNoDictAsm(SB), NOSPLIT, $96-37
	MOVQ p+0(FP), AX
	MOVQ AX, 56(SP)
	MOVQ BP_BT(AX), DI
	MOVQ BP_B(AX), SI
	MOVQ BP_ILIMIT(AX), R9
	MOVL BP_BTMASK(AX), CX
	MOVL CX, 64(SP)
	MOVL BP_BASEIDX(AX), CX
	MOVL CX, 68(SP)
	MOVQ ip+8(FP), R8
	ADDL R8, CX
	MOVL CX, 32(SP)             // curr
	MOVB $0, bad+36(FP)

	// skipped area
	MOVQ BP_NEXT(AX), DX
	MOVL (DX), R12              // nextToUpdate
	CMPL CX, R12
	JAE  wlow
	MOVL $0, mnum+32(FP)
	RET

wlow:
	// windowLow = isDictionary ? lowestValid : withinWindow; matchLow = windowLow or 1
	MOVL BP_LOWEST(AX), DX
	MOVL 32(SP), CX
	SUBL DX, CX
	CMPL CX, BP_MAXDIST(AX)
	JLS  wlok
	MOVL 32(SP), DX
	SUBL BP_MAXDIST(AX), DX

wlok:
	CMPL BP_ISDICT(AX), $0
	JEQ  wlset
	MOVL BP_LOWEST(AX), DX

wlset:
	MOVL    DX, 44(SP)
	MOVL    $1, CX
	TESTL   DX, DX
	CMOVLNE DX, CX
	MOVL    CX, 40(SP)

	// update the tree: insert idx = nextToUpdate (R12) .. curr-1, each
	// walk bounded by windowLow (C computes it from the target, curr)
	CMPL R12, 32(SP)
	JAE  search
	MOVL R12, 80(SP)

uloop:
	MOVL  80(SP), R12
	MOVL  R12, R8
	SUBL  68(SP), R8            // its position (zero-extended)
	LEAQ  (SI)(R8*1), BX
	MOVQ  (BX), DX
	IMULQ BP_PRIME(AX), DX
	MOVQ  BP_HSHIFT(AX), CX
	SHRQ  CX, DX
	MOVQ  BP_HASH(AX), CX
	MOVL  (CX)(DX*4), R14       // matchIndex
	MOVL  R12, (CX)(DX*4)       // hashTable[h] = idx

	// btLow = btMask < idx ? idx - btMask : 0
	XORL    DX, DX
	MOVL    R12, CX
	SUBL    64(SP), CX
	CMOVLHI CX, DX
	MOVL    DX, 84(SP)
	LEAL    9(R12), CX
	MOVL    CX, 24(SP)          // matchEndIdx = idx + 8 + 1
	MOVQ    $8, 16(SP)          // bestLength
	ANDL    64(SP), R12
	LEAQ    (DI)(R12*8), R12    // smallerPtr = &bt[2*(idx&btMask)]
	LEAQ    4(R12), R13         // largerPtr
	XORL    R10, R10
	XORL    R11, R11
	MOVL    BP_NBCMP(AX), R15

ubloop:
	TESTL R15, R15
	JEQ   ubend
	CMPL  R14, 44(SP)
	JB    ubend                 // matchIndex < windowLow
	MATCHLEN(64(SP), 68(SP), gbad, ubcnt8, ubcdiff, ubctail, ubcdone)
	CMPQ  DX, 16(SP)
	JLE   ubnotbetter
	MOVQ  DX, 16(SP)
	MOVL  24(SP), AX
	SUBL  R14, AX
	CMPQ  DX, AX
	JLS   ubnotbetter
	LEAL  (R14)(DX*1), AX
	MOVL  AX, 24(SP)

ubnotbetter:
	LEAQ  (R8)(DX*1), AX
	CMPQ  AX, R9
	JEQ   ubend                 // equal: no way to know if inf or sup
	TREEWALK(84(SP), ubloop, ubend, ubsmallstop, ublarger, ublargestop)

ubend:
	MOVL $0, (R13)
	MOVL $0, (R12)

	// idx += max(bestLength > 384 ? min(192, bestLength - 384) : 0, matchEndIdx - (idx + 8))
	MOVL  80(SP), CX
	MOVL  24(SP), DX
	SUBL  CX, DX
	SUBL  $8, DX
	MOVQ  16(SP), AX
	SUBQ  $384, AX
	JLE   ufwd
	MOVL  $192, R12
	CMPQ  AX, R12
	CMOVQGT R12, AX
	CMPL  AX, DX
	CMOVLHI AX, DX

ufwd:
	ADDL DX, CX
	MOVL CX, 80(SP)
	MOVQ 56(SP), AX
	CMPL CX, 32(SP)
	JB   uloop
	MOVQ BP_NEXT(AX), CX
	MOVL 32(SP), DX
	MOVL DX, (CX)               // nextToUpdate = curr

search:
	MOVQ ip+8(FP), R8
	LEAQ (SI)(R8*1), BX

	// hash, and the first candidate
	MOVQ  (BX), DX
	IMULQ BP_PRIME(AX), DX
	MOVQ  BP_HSHIFT(AX), CX
	SHRQ  CX, DX
	MOVQ  DX, 48(SP)
	MOVQ  BP_HASH(AX), CX
	MOVL  (CX)(DX*4), CX
	MOVL  CX, 72(SP)

	// btLow = btMask < curr ? curr - btMask : 0
	XORL    DX, DX
	MOVL    32(SP), CX
	SUBL    64(SP), CX
	CMOVLHI CX, DX
	MOVL    DX, 36(SP)

	MOVL     $0, 28(SP)         // mnum
	MOVL     lengthToBeat+28(FP), CX
	DECQ     CX                 // (the 32-bit load zero-extends; lengthToBeat >= 1)
	MOVQ     CX, 16(SP)         // bestLength
	MOVL     32(SP), CX
	ADDL     $9, CX
	MOVL     CX, 24(SP)         // matchEndIdx = curr + 8 + 1

	// minMatch = mls == 3 ? 3 : 4
	MOVL $4, 88(SP)
	MOVL $0xffffffff, 92(SP)
	CMPL BP_MLS3(AX), $0
	JEQ  mmset
	MOVL $3, 88(SP)
	MOVL $0x00ffffff, 92(SP)

mmset:
	// repcodes: for repCode in [ll0, ll0 + 3)
	MOVL ll0+24(FP), R10
	LEAL 3(R10), R11

reploop:
	CMPL R10, R11
	JAE  repdone
	MOVQ rep+16(FP), CX
	CMPL R10, $3
	JNE  repn
	MOVL (CX), DX
	DECL DX                     // rep[0] - 1
	JMP  repgot

repn:
	MOVL (CX)(R10*4), DX

repgot:
	// if repOffset-1 < curr-dictLimit (discards 0 and -1) && repIndex >= windowLow
	LEAL -1(DX), CX
	MOVL 32(SP), R12
	SUBL BP_DICTLIMIT(AX), R12
	CMPL CX, R12
	JAE  repnext
	MOVL 32(SP), CX
	SUBL DX, CX
	CMPL CX, 44(SP)
	JB   repnext
	MOVQ R8, R12
	SUBQ DX, R12                // ip - repOffset (DX zero-extended)
	MOVL (SI)(R12*1), CX
	XORL (BX), CX
	ANDL 92(SP), CX             // ZSTD_readMINMATCH(ip, minMatch) == ZSTD_readMINMATCH(ip - repOffset, minMatch)
	JNE  repnext
	// repLen = count(ip+minMatch, ip+minMatch-repOffset, iLimit) + minMatch
	MOVL 88(SP), CX
	ADDQ SI, R12
	ADDQ CX, R12
	LEAQ (BX)(CX*1), R14
	MOVQ R9, R15
	SUBQ R8, R15
	SUBQ CX, R15
	XORL R13, R13

rc8:
	LEAQ 8(R13), CX
	CMPQ CX, R15
	JA   rctail
	MOVQ (R12)(R13*1), CX
	XORQ (R14)(R13*1), CX
	JNE  rcdiff
	ADDQ $8, R13
	JMP  rc8

rcdiff:
	BSFQ CX, CX
	SHRQ $3, CX
	ADDQ CX, R13
	JMP  rcdone

rctail:
	CMPQ    R13, R15
	JAE     rcdone
	MOVBLZX (R12)(R13*1), CX
	CMPB    CX, (R14)(R13*1)
	JNE     rcdone
	INCQ    R13
	JMP     rctail

rcdone:
	MOVL 88(SP), CX
	ADDQ CX, R13                // repLen
	CMPQ R13, 16(SP)
	JLE  repnext
	MOVQ R13, 16(SP)
	MOVL 28(SP), CX
	MOVQ BP_MATCHES(AX), R12
	LEAQ (R12)(CX*8), R12
	MOVL R10, DX
	SUBL ll0+24(FP), DX
	INCL DX
	MOVL DX, (R12)              // off = repCode - ll0 + 1
	MOVL R13, 4(R12)            // len
	INCL 28(SP)
	MOVL BP_SUFF(AX), CX
	CMPQ R13, CX
	JA   repret                 // repLen > sufficientLen: best possible
	LEAQ (R8)(R13*1), CX
	CMPQ CX, R9
	JEQ  repret

repnext:
	INCL R10
	JMP  reploop

repret:
	MOVL 28(SP), CX
	MOVL CX, mnum+32(FP)
	RET

repdone:
	// HC3 match finder: mls 3 and bestLength < 3
	CMPL BP_MLS3(AX), $0
	JEQ  hupdate
	CMPQ 16(SP), $3
	JGE  hupdate

	// matchIndex3 = ZSTD_insertAndFindFirstIndexHash3: hashTable3[hash3]
	// = idx for idx in [nextToUpdate3, curr), then nextToUpdate3 = curr;
	// hash3 = ((le32 << 8) * prime3bytes) >> (32 - hashLog3)
	MOVQ BP_NEXT3(AX), R12
	MOVL (R12), R13             // idx
	MOVQ BP_HASH3(AX), R14
	MOVL BP_H3SHIFT(AX), CX

h3loop:
	CMPL   R13, 32(SP)
	JAE    h3found
	MOVL   R13, DX
	SUBL   68(SP), DX           // its position (zero-extended)
	MOVL   (SI)(DX*1), DX
	SHLL   $8, DX
	IMUL3L $0x1e35a7bd, DX, DX  // prime3bytes
	SHRL   CX, DX
	MOVL   R13, (R14)(DX*4)
	INCL   R13
	JMP    h3loop

h3found:
	MOVL   32(SP), DX
	MOVL   DX, (R12)            // nextToUpdate3 = curr
	MOVL   (BX), DX
	SHLL   $8, DX
	IMUL3L $0x1e35a7bd, DX, DX
	SHRL   CX, DX
	MOVL   (R14)(DX*4), R14     // matchIndex3
	CMPL   R14, 40(SP)
	JB     hupdate              // matchIndex3 < matchLow
	MOVL   32(SP), R10
	SUBL   R14, R10             // curr - matchIndex3
	CMPL   R10, $0x40000
	JAE    hupdate              // heuristic : longer distance likely too expensive (1<<18)
	MOVL   R14, R12
	SUBL   68(SP), R12          // its position (zero-extended)
	CMPQ   R12, R8
	JAE    gbad                 // not before ip (impossible)

	// mlen = count(ip, match, iLimit)
	ADDQ SI, R12
	MOVQ R9, R15
	SUBQ R8, R15
	XORL R13, R13

h3c8:
	LEAQ 8(R13), CX
	CMPQ CX, R15
	JA   h3ctail
	MOVQ (R12)(R13*1), CX
	XORQ (BX)(R13*1), CX
	JNE  h3cdiff
	ADDQ $8, R13
	JMP  h3c8

h3cdiff:
	BSFQ CX, CX
	SHRQ $3, CX
	ADDQ CX, R13
	JMP  h3cdone

h3ctail:
	CMPQ    R13, R15
	JAE     h3cdone
	MOVBLZX (R12)(R13*1), CX
	CMPB    CX, (BX)(R13*1)
	JNE     h3cdone
	INCQ    R13
	JMP     h3ctail

h3cdone:
	// save best solution: mlen >= 3 (> bestLength), matches[0] (no prior one)
	CMPQ R13, $3
	JB   hupdate
	MOVQ R13, 16(SP)            // bestLength
	MOVQ BP_MATCHES(AX), R12
	LEAL 3(R10), CX
	MOVL CX, (R12)              // off = offsetToOffBase(curr - matchIndex3)
	MOVL R13, 4(R12)            // len
	MOVL $1, 28(SP)             // mnum
	MOVL BP_SUFF(AX), CX
	CMPQ R13, CX
	JA   h3ret                  // mlen > sufficientLen: best possible length
	LEAQ (R8)(R13*1), CX
	CMPQ CX, R9
	JNE  hupdate

h3ret:
	MOVQ BP_NEXT(AX), CX
	MOVL 32(SP), DX
	INCL DX
	MOVL DX, (CX)               // nextToUpdate = curr + 1: skip insertion
	MOVL $1, mnum+32(FP)
	RET

hupdate:
	// hashTable[h] = curr
	MOVQ BP_HASH(AX), CX
	MOVQ 48(SP), DX
	MOVL 32(SP), R12
	MOVL R12, (CX)(DX*4)

	XORL R10, R10
	XORL R11, R11
	MOVL 32(SP), CX
	ANDL 64(SP), CX
	LEAQ (DI)(CX*8), R12        // smallerPtr = &bt[2*(curr&btMask)]
	LEAQ 4(R12), R13            // largerPtr
	MOVL 72(SP), R14
	MOVL BP_NBCMP(AX), R15

gloop:
	TESTL R15, R15
	JEQ   gend
	CMPL  R14, 40(SP)
	JB    gend                  // matchIndex < matchLow
	MATCHLEN(64(SP), 68(SP), gbad, gcnt8, gcdiff, gctail, gcdone)
	CMPQ  DX, 16(SP)
	JLE   gnext
	MOVL  24(SP), AX
	SUBL  R14, AX
	CMPQ  DX, AX
	JLS   gme
	LEAL  (R14)(DX*1), AX
	MOVL  AX, 24(SP)

gme:
	MOVQ  DX, 16(SP)            // bestLength
	MOVL  28(SP), AX
	CMPL  AX, $4099             // optSize
	JAE   gbad
	MOVQ  56(SP), CX
	MOVQ  BP_MATCHES(CX), CX
	LEAQ  (CX)(AX*8), CX
	MOVL  DX, 4(CX)             // len
	MOVL  32(SP), AX
	SUBL  R14, AX
	ADDL  $3, AX
	MOVL  AX, (CX)              // off = offsetToOffBase(curr - matchIndex)
	INCL  28(SP)
	MOVL  R14, CX
	SUBL  68(SP), CX            // re-derive the match position
	CMPQ  DX, $4096
	JA    gend                  // matchLength > optNum
	LEAQ  (R8)(DX*1), AX
	CMPQ  AX, R9
	JEQ   gend                  // equal: no way to know if inf or sup

gnext:
	TREEWALK(36(SP), gloop, gend, gsmallstop, glarger, glargestop)

gend:
	MOVL $0, (R13)
	MOVL $0, (R12)
	MOVQ 56(SP), AX
	MOVQ BP_NEXT(AX), CX
	MOVL 24(SP), DX
	SUBL $8, DX
	MOVL DX, (CX)               // nextToUpdate = matchEndIdx - 8
	MOVL 28(SP), AX
	MOVL AX, mnum+32(FP)
	RET

gbad:
	MOVB $1, bad+36(FP)
	RET

// func dubtFindBestMatchAsm(p *btAsmParams, ip int) (bestLength int, offBase uint32, bad bool)
//
// C: zstd_lazy.c:ZSTD_updateDUBT + ZSTD_DUBT_findBestMatch (noDict): insert
// the positions up to ip as unsorted candidates, sort the unsorted ones of
// ip's hash (insertDUBT1Asm's loop), then search (dubtSearchAsm's loop).
// Both loops run inline, in the registers of the functions above, with
// their parameters in this frame instead of stack arguments. Frame: 0(SP)
// dummy32, 8(SP) nextPtr, 16(SP) bestLength, 24(SP) offBase, 28(SP)
// matchEndIdx (as dubtSearchAsm), 96(SP) p, 104(SP) curr, 108(SP)
// unsortLimit, 112(SP) hash, 120(SP) nbCandidates, 124(SP) windowLow,
// 128(SP) btLow, 132(SP) the next candidate to sort, 136(SP) btMask,
// 140(SP) baseIdx, 144(SP) the sorted candidate's windowLow.
//
// Bounds: dubtFindBestMatchFast checks 0 < ip, ip + 8 <= iLimit, baseIdx
// <= nextToUpdate and lowestValid <= curr; btAsmSetup the table sizes and
// lowestValid >= baseIdx. The inserted positions are in [nextToUpdate, ip),
// so their 8 hashed bytes lie in b[:ip+8]. A candidate sorted here is >
// unsortLimit >= windowLow >= baseIdx, and must be < curr (else bad), so
// it satisfies insertDUBT1Asm's preconditions with windowLow computed as
// insertDUBT1 does (>= lowestValid >= baseIdx).
TEXT ·dubtFindBestMatchAsm(SB), NOSPLIT, $160-29
	MOVQ p+0(FP), R15
	MOVQ R15, 96(SP)
	MOVB $0, bad+28(FP)
	MOVQ BP_B(R15), SI
	MOVL BP_BASEIDX(R15), BX
	MOVQ SI, R9
	SUBQ BX, R9                 // b - baseIdx: an index addresses b directly
	MOVQ ip+8(FP), R8
	ADDL R8, BX
	MOVL BX, 104(SP)            // curr
	MOVQ BP_HASH(R15), R10
	MOVQ BP_BT(R15), R11
	MOVL BP_BTMASK(R15), R13
	MOVL R13, 136(SP)
	MOVL BP_BASEIDX(R15), AX
	MOVL AX, 140(SP)
	MOVQ BP_PRIME(R15), R14
	MOVQ BP_HSHIFT(R15), CX

	// updateDUBT: [nextToUpdate, curr) as unsorted candidates
	MOVQ BP_NEXT(R15), AX
	MOVL (AX), DX
	JMP  uck

uloop:
	MOVQ  (R9)(DX*1), AX
	IMULQ R14, AX
	SHRQ  CX, AX
	MOVL  (R10)(AX*4), R12
	MOVL  DX, (R10)(AX*4)
	MOVL  DX, AX
	ANDL  R13, AX
	MOVL  R12, (R11)(AX*8)      // bt[2*(idx&btMask)] = matchIndex
	MOVL  $1, 4(R11)(AX*8)      // dubtUnsortedMark
	INCL  DX

uck:
	CMPL DX, BX
	JB   uloop
	MOVQ BP_NEXT(R15), AX
	MOVL BX, (AX)               // nextToUpdate = curr

	MOVQ  (SI)(R8*1), AX
	IMULQ R14, AX
	SHRQ  CX, AX
	MOVQ  AX, 112(SP)
	MOVL  (R10)(AX*4), DX       // matchIndex

	// windowLow (getLowestMatchIndex), btLow, unsortLimit = max(btLow, windowLow)
	MOVL BP_LOWEST(R15), AX
	MOVL BX, CX
	SUBL AX, CX
	CMPL CX, BP_MAXDIST(R15)
	JLS  wlok
	MOVL BX, AX
	SUBL BP_MAXDIST(R15), AX

wlok:
	CMPL BP_ISDICT(R15), $0
	JEQ  wlset
	MOVL BP_LOWEST(R15), AX

wlset:
	MOVL    AX, 124(SP)
	XORL    CX, CX
	SUBL    R13, BX
	CMOVLHI BX, CX
	MOVL    CX, 128(SP)
	CMPL    CX, AX
	CMOVLLS AX, CX
	MOVL    CX, 108(SP)

	// reach the end of the unsorted candidates, reversing the chain
	MOVL BP_NBCMP(R15), R12     // nbCandidates
	XORL BX, BX                 // previousCandidate

chain:
	CMPL DX, CX
	JLS  chaindone
	MOVL DX, AX
	ANDL R13, AX
	CMPL 4(R11)(AX*8), $1
	JNE  chaindone
	CMPL R12, $1
	JLS  nullify
	MOVL BX, 4(R11)(AX*8)
	MOVL DX, BX
	MOVL (R11)(AX*8), DX
	DECL R12
	JMP  chain

nullify:
	// the last candidate is still unsorted: drop it
	MOVQ $0, (R11)(AX*8)

chaindone:
	MOVL R12, 120(SP)
	MOVL BX, 132(SP)

batch:
	// sort the stacked candidates, oldest first
	MOVL  132(SP), DX
	TESTL DX, DX
	JEQ   search
	MOVQ  96(SP), R15
	MOVQ  BP_BT(R15), DI
	MOVL  DX, AX
	ANDL  136(SP), AX
	MOVL  4(DI)(AX*8), CX
	MOVL  CX, 132(SP)
	CMPL  DX, 104(SP)
	JAE   bad
	MOVL  BP_LOWEST(R15), AX    // windowLow, as insertDUBT1
	MOVL  DX, CX
	SUBL  AX, CX
	CMPL  CX, BP_MAXDIST(R15)
	JLS   bwlok
	MOVL  DX, AX
	SUBL  BP_MAXDIST(R15), AX

bwlok:
	MOVL AX, 144(SP)
	// insertDUBT1Asm's loop for the candidate DX: btLow = unsortLimit,
	// nbCompares = nbCandidates
	MOVQ BP_B(R15), SI
	MOVQ BP_ILIMIT(R15), R9
	MOVL DX, R8
	SUBL 140(SP), R8            // ip = curr - baseIdx
	LEAQ (SI)(R8*1), BX
	XORL R10, R10
	XORL R11, R11
	MOVL DX, AX
	ANDL 136(SP), AX
	LEAQ (DI)(AX*8), R12        // smallerPtr = &bt[2*(candidate&btMask)]
	LEAQ 4(R12), R13            // largerPtr
	MOVL (R12), R14             // matchIndex = *smallerPtr
	MOVL 120(SP), R15

	DUBTINSERT(144(SP), 108(SP), 136(SP), 140(SP), biloop, biend, bad, bismallstop, bilarger, bilargestop, bicnt8, bicdiff, bictail, bicdone)

biend:
	MOVL $0, (R13)
	MOVL $0, (R12)
	INCL 120(SP)
	JMP  batch

search:
	// find the longest match: matchIndex = hashTable[h]; hashTable[h] = curr;
	// dubtSearchAsm's loop
	MOVQ 96(SP), R15
	MOVQ BP_HASH(R15), AX
	MOVQ 112(SP), CX
	MOVL (AX)(CX*4), R14        // matchIndex
	MOVL 104(SP), DX
	MOVL DX, (AX)(CX*4)
	MOVQ BP_BT(R15), DI
	MOVQ BP_B(R15), SI
	MOVQ ip+8(FP), R8
	MOVQ BP_ILIMIT(R15), R9
	LEAQ (SI)(R8*1), BX
	XORL R10, R10
	XORL R11, R11
	MOVL DX, AX
	ANDL 136(SP), AX
	LEAQ (DI)(AX*8), R12
	LEAQ 4(R12), R13
	MOVL BP_NBCMP(R15), R15
	MOVQ $0, 16(SP)
	MOVL $999999999, 24(SP)     // offBaseNotFound
	ADDL $9, DX
	MOVL DX, 28(SP)             // matchEndIdx = curr + 8 + 1

	DUBTSEARCH(124(SP), 128(SP), 136(SP), 140(SP), 104(SP), fsloop, fsend, bad, fsendok, fsnobest, fsnotbetter, fssmallstop, fslarger, fslargestop, fscnt8, fscdiff, fsctail, fscdone)

fsend:
	MOVL  $0, (R13)
	MOVL  $0, (R12)
	MOVL  28(SP), AX            // matchEndIdx
	SUBL  $8, AX
	MOVQ  96(SP), R15
	MOVQ  BP_NEXT(R15), CX
	MOVL  AX, (CX)              // nextToUpdate = matchEndIdx - 8 (skip repetitive patterns)
	MOVQ  16(SP), AX
	MOVQ  AX, bestLength+16(FP)
	MOVL  24(SP), AX
	MOVL  AX, offBase+24(FP)
	RET

bad:
	MOVB $1, bad+28(FP)
	RET
