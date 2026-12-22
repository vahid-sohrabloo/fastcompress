// The body of midCompressAsm and midCompressDictAsm (lz4mid_amd64.s),
// included after each TEXT line: MID_DICT adds the external dictionary and
// the attached one; without it the routine is the prefix-only loop.

#ifdef MID_DICT
	MOVQ $0, F_DHASH(SP)
	MOVQ d+104(FP), AX
	TESTQ AX, AX
	JEQ  noDictCtx
	MOVQ D_HASH(AX), BX
	MOVQ BX, F_DHASH(SP)
	MOVQ D_CHAIN(AX), BX
	MOVQ BX, F_DCHAIN(SP)
	MOVQ D_BASE(AX), BX
	MOVQ BX, F_DBASE(SP)
	MOVQ D_END(AX), BX
	MOVQ BX, F_DEND(SP)
	MOVQ D_MID(AX), BX
	MOVQ BX, F_DMID(SP)

noDictCtx:
	MOVQ lowLimit+96(FP), AX
	MOVQ AX, F_LOWLIM(SP)
	MOVQ dict+88(FP), BX
	SUBQ AX, BX
	MOVQ BX, F_DICTB(SP)
#endif
	MOVQ win_base+0(FP), R9
	MOVQ ip+24(FP), SI
	ADDQ R9, SI
	MOVQ SI, R8                  // anchor
	MOVQ iend+32(FP), AX
	ADDQ R9, AX                  // iend
	LEAQ -12(AX), R11            // mflimit
	LEAQ -5(AX), R12             // matchlimit
	LEAQ -8(AX), BX              // ilimit
	SUBQ R9, BX
	MOVQ prefixIdx+40(FP), R13
	ADDL R13, BX
	MOVQ BX, 16(SP)              // ilimitIdx
	SUBQ R13, R9                 // base: index i is at R9 + i
	MOVQ $0xcf1bbcdcbfa56300, R15
	MOVQ t+48(FP), R10
	MOVQ dst_base+56(FP), DI
	MOVQ DI, 48(SP)
	MOVQ dst_len+64(FP), BX
	ADDQ DI, BX
	MOVQ BX, 8(SP)               // dstEnd
	MOVQ olimit+80(FP), BX
	TESTQ BX, BX
	JGE  limited
	MOVQ $-1, BX
	JMP  olimitSet

limited:
	ADDQ DI, BX

olimitSet:
	MOVQ BX, 0(SP)

loop:
	CMPQ SI, R11
	JHI  done                    // ip > mflimit
	MOVQ SI, R14
	SUBQ R9, R14                 // ipIndex

	// search long match: LZ4MID_countMatch(ip, ipIndex, pos8), the
	// first 8 bytes compared here (most candidates differ within them);
	// the hash4 of ip in BX meanwhile
	MOVQ (SI), AX
	MOVQ AX, DX
	IMULQ R15, DX
	SHRQ $50, DX
	IMUL3L $-1640531535, AX, BX
	SHRL $18, BX
	MOVL 65536(R10)(DX*4), CX    // pos8
	MOVL R14, 65536(R10)(DX*4)
	MOVL R14, DX
	SUBL CX, DX                  // matchDistance
	CMPL DX, $65535
	JHI  short
	CMPL CX, R13
#ifdef MID_DICT
	JLO  dict8
#else
	JLO  short
#endif
	CMPQ SI, R11
	JHS  slow8                   // ip >= matchlimit - 7
	XORQ (R9)(CX*1), AX
	JEQ  slow8
	BSFQ AX, CX
	SHRL $3, CX                  // matchLength
	CMPL CX, $4
	JHS  found
	JMP  short

	// search short match
shortH:
	HASH4AT((SI), BX)

short:
	MOVL (R10)(BX*4), CX         // pos4
	MOVL R14, (R10)(BX*4)
	MOVL R14, DX
	SUBL CX, DX                  // matchDistance
	CMPL DX, $65535
	JHI  miss
	CMPL CX, R13
#ifdef MID_DICT
	JLO  dict4
#else
	JLO  miss
#endif
	CMPQ SI, R11
	JHS  slow4
	MOVQ (SI), AX
	XORQ (R9)(CX*1), AX
	JEQ  slow4
	BSFQ AX, CX
	SHRL $3, CX
	CMPL CX, $4
	JHS  found

miss:
#ifdef MID_DICT
	// no match: the attached dictionary, if any and in reach
	CMPQ F_DHASH(SP), $0
	JNE  dictSearch

skip:
#endif
	// no match: skip faster over incompressible data
	MOVQ SI, AX
	SUBQ R8, AX
	SHRQ $9, AX
	LEAQ 1(SI)(AX*1), SI
	JMP  loop

	// the rest of LZ4MID_countMatch: LZ4_count from ip (CX pos, DX
	// matchDistance), the result in CX
slow8:
	MOVQ DX, 32(SP)
	MOVQ SI, AX
	LEAQ (R9)(CX*1), BX
	CALL midCount<>(SB)
	MOVQ 32(SP), DX
	CMPL CX, $4
	JHS  found
	JMP  shortH

slow4:
	MOVQ DX, 32(SP)
	MOVQ SI, AX
	LEAQ (R9)(CX*1), BX
	CALL midCount<>(SB)
	MOVQ 32(SP), DX
	CMPL CX, $4
	JHS  found
	JMP  miss

#ifdef MID_DICT
dict8:
	MOVQ DX, 32(SP)
	XORL BX, BX
	DICTCOUNT(SI, CX, BX, dict8done)

dict8done:
	MOVQ BX, CX
	MOVQ 32(SP), DX
	CMPL CX, $4
	JHS  found
	JMP  shortH

dict4:
	MOVQ DX, 32(SP)
	XORL BX, BX
	DICTCOUNT(SI, CX, BX, dict4done)

dict4done:
	MOVQ BX, CX
	MOVQ 32(SP), DX
	CMPL CX, $4
	JHS  found
	JMP  miss

#endif

#ifdef MID_DICT
	// LZ4HC_searchExtDict(ip, ipIndex, ip, matchlimit, dictCtx,
	// gDictEndIndex = lowLimit, MINMATCH-1, 2)
dictSearch:
	MOVL R14, AX
	SUBL F_LOWLIM(SP), AX
	CMPL AX, $(65535-8)
	JHS  dictGone                // ipIndex - gDictEndIndex >= LZ4_DISTANCE_MAX - 8
	CMPQ F_DMID(SP), $0
	JNE  dictMid
	MOVL (SI), AX
	IMUL3L $-1640531535, AX, AX
	SHRL $17, AX                 // LZ4HC_hashPtr
	MOVQ F_DHASH(SP), BX
	MOVL (BX)(AX*4), CX          // dictMatchIndex
	MOVQ $3, 24(SP)              // currentBestML
	MOVQ $2, F_NB(SP)

dsLoop:
	MOVL CX, AX
	ADDL F_LOWLIM(SP), AX
	SUBL F_DEND(SP), AX          // matchIndex
	MOVL R14, DX
	SUBL AX, DX                  // ipIndex - matchIndex
	CMPL DX, $65535
	JHI  dsDone
	CMPQ F_NB(SP), $0
	JLE  dsDone
	DECQ F_NB(SP)
	MOVQ DX, F_DOFF(SP)
	MOVL CX, BX
	ADDQ F_DBASE(SP), BX         // matchPtr
	MOVL (BX), AX
	CMPL AX, (SI)
	JNE  dsNext
	MOVQ CX, F_DMI(SP)
	MOVL F_DEND(SP), AX
	SUBL CX, AX
	ADDQ SI, AX                  // vLimit = ip + dictEndOffset - dictMatchIndex
	CMPQ AX, R12
	CMOVQHI R12, AX
	MOVQ R12, F_R12(SP)
	MOVQ AX, R12
	LEAQ 4(SI), AX
	ADDQ $4, BX
	CALL midCount<>(SB)
	MOVQ F_R12(SP), R12
	ADDQ $4, CX                  // mlt
	CMPQ CX, 24(SP)
	JLE  dsRestore
	MOVQ CX, 24(SP)
	MOVQ F_DOFF(SP), AX
	MOVQ AX, 32(SP)

dsRestore:
	MOVQ F_DMI(SP), CX

dsNext:
	MOVQ F_DCHAIN(SP), BX
	MOVWLZX CX, AX
	MOVWLZX (BX)(AX*2), AX
	SUBL AX, CX                  // dictMatchIndex -= DELTANEXTU16
	JMP  dsLoop

dsDone:
	CMPQ 24(SP), $4
	JHS  encode
	JMP  skip

dictGone:
	MOVQ $0, F_DHASH(SP)         // out of reach for good: ipIndex only grows
	JMP  skip

	// LZ4MID_searchExtDict: the dictionary's hash8 then hash4 entry
dictMid:
	HASH8AT((SI), DX)
	MOVQ F_DHASH(SP), BX
	MOVL 65536(BX)(DX*4), CX     // l8
	MOVL CX, AX
	ADDL F_LOWLIM(SP), AX
	SUBL F_DEND(SP), AX          // m8Index
	MOVL R14, DX
	SUBL AX, DX
	CMPL DX, $65535
	JHI  dictMid4
	MOVQ DX, 32(SP)
	MOVQ CX, F_DMI(SP)
	MOVL F_DEND(SP), AX
	SUBL CX, AX
	ADDQ SI, AX                  // ip + safeLen
	CMPQ AX, R12
	CMOVQHI R12, AX
	MOVL CX, BX
	ADDQ F_DBASE(SP), BX
	MOVQ R12, F_R12(SP)
	MOVQ AX, R12
	MOVQ SI, AX
	CALL midCount<>(SB)
	MOVQ F_R12(SP), R12
	MOVQ CX, 24(SP)
	CMPQ CX, $4
	JHS  encode

dictMid4:
	HASH4AT((SI), DX)
	MOVQ F_DHASH(SP), BX
	MOVL (BX)(DX*4), CX          // l4
	MOVL CX, AX
	ADDL F_LOWLIM(SP), AX
	SUBL F_DEND(SP), AX
	MOVL R14, DX
	SUBL AX, DX
	CMPL DX, $65535
	JHI  skip
	MOVQ DX, 32(SP)
	MOVL F_DEND(SP), AX
	SUBL CX, AX
	ADDQ SI, AX
	CMPQ AX, R12
	CMOVQHI R12, AX
	MOVL CX, BX
	ADDQ F_DBASE(SP), BX
	MOVQ R12, F_R12(SP)
	MOVQ AX, R12
	MOVQ SI, AX
	CALL midCount<>(SB)
	MOVQ F_R12(SP), R12
	MOVQ CX, 24(SP)
	CMPQ CX, $4
	JHS  encode
	JMP  skip

#endif

found:
	// CX matchLength, DX matchDistance
	MOVQ CX, 24(SP)
	MOVQ DX, 32(SP)
	CMPL CX, $8
	JHS  encode
	CMPQ SI, R11
	JHS  encode                  // ip < mflimit only
	MOVQ 1(SI), AX
	MOVQ AX, BX
	IMULQ R15, BX
	SHRQ $50, BX                 // h8 at ip+1
	MOVL 65536(R10)(BX*4), CX    // pos8 at ip+1
	MOVQ BX, 56(SP)
	MOVQ CX, 64(SP)
	// ml2 = LZ4MID_countMatch(ip+1, ipIndex+1, pos8); 0 encodes
	LEAL 1(R14), DX
	SUBL CX, DX
	CMPL DX, $65535
	JHI  encode
	CMPL CX, R13
#ifdef MID_DICT
	JLO  ml2dict
#else
	JLO  encode
#endif
	LEAQ 1(SI), DX
	CMPQ DX, R11
	JHS  ml2slow                 // ip+1 >= matchlimit - 7
	XORQ (R9)(CX*1), AX
	JEQ  ml2slow
	BSFQ AX, CX
	SHRL $3, CX
	JMP  ml2done

ml2slow:
	LEAQ 1(SI), AX
	LEAQ (R9)(CX*1), BX
	CALL midCount<>(SB)
#ifdef MID_DICT
	JMP  ml2done

ml2dict:
	LEAQ 1(SI), DX
	XORL BX, BX
	DICTCOUNT(DX, CX, BX, ml2dictDone)

ml2dictDone:
	MOVQ BX, CX
#endif

ml2done:
	CMPQ CX, 24(SP)
	JLS  encode                  // ml2 <= matchLength
	MOVQ 64(SP), AX              // pos8
	CMPL AX, R14
	JEQ  encode                  // pos8 == ipIndex
	MOVQ 56(SP), DX              // h8
	LEAL 1(R14), BX
	MOVL BX, 65536(R10)(DX*4)
	INCQ SI
	MOVQ CX, 24(SP)
	SUBL AX, BX
	MOVQ BX, 32(SP)              // matchDistance = ipIndex + 1 - pos8

encode:
	// catch back
	MOVQ 32(SP), CX              // matchDistance
	MOVQ 24(SP), DX              // matchLength
	LEAQ (R9)(R13*1), BX
	ADDQ CX, BX                  // prefixPtr + matchDistance
	MOVQ SI, AX
	SUBQ CX, AX                  // ip - matchDistance

catchBack:
	CMPQ SI, R8
	JLS  catchDone
	CMPQ SI, BX
	JLS  catchDone               // (ip - prefixPtr) <= matchDistance
	MOVBLZX -1(AX), R14
	CMPB R14, -1(SI)
	JNE  catchDone
	DECQ SI
	DECQ AX
	INCQ DX
	JMP  catchBack

catchDone:
	MOVQ DX, 24(SP)

	// fill table with beginning of match
	MOVQ SI, R14
	SUBQ R9, R14                 // startMatchIdx
	HASH8AT(1(SI), DX)
	LEAL 1(R14), CX
	MOVL CX, 65536(R10)(DX*4)
	HASH8AT(2(SI), DX)
	LEAL 2(R14), CX
	MOVL CX, 65536(R10)(DX*4)
	HASH4AT(1(SI), DX)
	LEAL 1(R14), CX
	MOVL CX, (R10)(DX*4)

	// LZ4HC_encodeSequence(matchLength, matchDistance)
	MOVQ SI, CX
	SUBQ R8, CX                  // litLen
	MOVQ CX, AX
	MOVL $0x80808081, DX
	IMULQ DX, AX
	SHRQ $39, AX                 // litLen / 255
	LEAQ 9(DI)(CX*1), DX         // op+1 (token) + litLen + 2+1+LASTLITERALS
	ADDQ AX, DX
	CMPQ DX, 0(SP)
	JHI  fail
	MOVQ DI, R14                 // token
	INCQ DI
	CMPQ CX, $15
	JHS  litRun
	MOVQ CX, AX
	SHLQ $4, AX
	MOVB AL, (R14)
	JMP  copyLits

litRun:
	MOVB $0xF0, (R14)
	LEAQ -15(CX), AX
	LEAQ (DI)(AX*1), DX
	CMPQ DX, 8(SP)
	JHS  fail2

litRunLoop:
	CMPQ AX, $255
	JLO  litRunLast
	MOVB $255, (DI)
	INCQ DI
	SUBQ $255, AX
	JMP  litRunLoop

litRunLast:
	MOVB AL, (DI)
	INCQ DI

copyLits:
	LEAQ (DI)(CX*1), BX          // end of the literals in dst
	MOVQ R8, AX
	LEAQ 8(BX), DX
	CMPQ DX, 8(SP)
	JHI  exactLits

copyLits8:
	MOVQ (AX), DX
	MOVQ DX, (DI)
	ADDQ $8, AX
	ADDQ $8, DI
	CMPQ DI, BX
	JLO  copyLits8
	MOVQ BX, DI
	JMP  offsetOut

exactLits:
	CMPQ DI, BX
	JHS  offsetOut
	MOVB (AX), DX
	MOVB DX, (DI)
	INCQ AX
	INCQ DI
	JMP  exactLits

offsetOut:
	// offset
	LEAQ 2(DI), AX
	CMPQ AX, 8(SP)
	JHI  fail2
	MOVQ 32(SP), AX
	MOVW AX, (DI)
	ADDQ $2, DI

	// match length
	MOVQ 24(SP), CX
	SUBQ $4, CX                  // mlCode
	MOVQ CX, AX
	MOVL $0x80808081, DX
	IMULQ DX, AX
	SHRQ $39, AX                 // mlCode / 255
	LEAQ 6(DI)(AX*1), DX         // op + mlCode/255 + 1+LASTLITERALS
	CMPQ DX, 0(SP)
	JHI  failML
	LEAQ 2(DI)(AX*1), DX
	CMPQ DX, 8(SP)
	JHI  fail2
	CMPQ CX, $15
	JHS  mlRun
	ADDB CL, (R14)
	JMP  mlDone

mlRun:
	ADDB $15, (R14)
	SUBQ $15, CX

mlRunLoop:
	CMPQ CX, $255
	JLO  mlRunLast
	MOVB $255, (DI)
	INCQ DI
	SUBQ $255, CX
	JMP  mlRunLoop

mlRunLast:
	MOVB CL, (DI)
	INCQ DI

mlDone:
	ADDQ 24(SP), SI              // ip += matchLength
	MOVQ SI, R8                  // anchor = ip

	// fill table with end of match
	MOVQ SI, R14
	SUBQ R9, R14                 // endMatchIdx
	LEAL -2(R14), AX
	CMPL AX, 16(SP)
	JHS  loop                    // pos_m2 >= ilimitIdx
	MOVQ R14, AX
	SUBQ R13, AX
	CMPQ AX, $5
	JLE  noM5                    // ip - prefixPtr <= 5
	HASH8AT(-5(SI), DX)
	LEAL -5(R14), CX
	MOVL CX, 65536(R10)(DX*4)

noM5:
	HASH8AT(-3(SI), DX)
	LEAL -3(R14), CX
	MOVL CX, 65536(R10)(DX*4)
	HASH8AT(-2(SI), DX)
	LEAL -2(R14), CX
	MOVL CX, 65536(R10)(DX*4)
	HASH4AT(-2(SI), DX)
	LEAL -2(R14), CX
	MOVL CX, (R10)(DX*4)
	HASH4AT(-1(SI), DX)
	LEAL -1(R14), CX
	MOVL CX, (R10)(DX*4)
	JMP  loop

done:
	MOVQ win_base+0(FP), AX
	SUBQ AX, SI
	MOVQ SI, nip+112(FP)
	SUBQ AX, R8
	MOVQ R8, anchor+120(FP)
	MOVQ 48(SP), AX
	SUBQ AX, DI
	MOVQ DI, op+128(FP)
	MOVQ $0, status+136(FP)
	RET

failML:
	MOVQ R14, DI                 // op before the sequence

fail:
	MOVQ win_base+0(FP), AX
	SUBQ AX, SI
	MOVQ SI, nip+112(FP)
	SUBQ AX, R8
	MOVQ R8, anchor+120(FP)
	MOVQ 48(SP), AX
	SUBQ AX, DI
	MOVQ DI, op+128(FP)
	MOVQ 24(SP), AX
	MOVQ AX, ml+144(FP)
	MOVQ 32(SP), AX
	MOVQ AX, md+152(FP)
	MOVQ $1, status+136(FP)
	RET

fail2:
	MOVQ $2, status+136(FP)
	RET
