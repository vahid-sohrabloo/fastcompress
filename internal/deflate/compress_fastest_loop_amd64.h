// The body of the level 1 loop (compress_fastest_amd64.s), included once
// per hash order: HTORD is the order (15, HT_MATCHFINDER_HASH_ORDER, for
// fastestLoopAsm; less for the small-input variants, see small_input.go).
// Every hash is lz_hash >> (32 - HTORD) < 2^HTORD, so only the first
// 2^HTORD buckets are read or written.

	MOVQ pf+0(FP), DI
	MOVQ freqs+8(FP), R9
	MOVQ in_base+16(FP), SI
	MOVQ in_len+24(FP), R14
	MOVQ st+40(FP), AX
	LEAQ -258(SI)(R14*1), R14
	MOVQ 0(AX), BX
	ADDQ SI, BX
	MOVQ 8(AX), R13
	ADDQ SI, R13
	MOVQ 16(AX), CX
	ADDQ SI, CX
	MOVQ CX, blockend-8(SP)
	MOVQ 24(AX), R8
	LEAQ SEQ_OFF(DI)(R8*8), R8
	MOVL (R8), BP             // seq->litrunlen_and_length (the length is 0)
	LEAQ SEQ_END(DI), CX
	MOVQ CX, seqend-16(SP)
	MOVL 32(AX), R10
	ANDL $((1<<HTORD)-1), R10 // next_hash < 2^HTORD (the identity for the lz_hash Go passes)
	MOVL 36(AX), R11

step:
	CMPQ BX, R14
	JHI  done                 // fewer than DEFLATE_MAX_MATCH_LEN bytes remain
	MOVQ BX, CX
	SUBQ R13, CX              // cur_pos
	CMPL CX, $0x8000
	JNE  noslide
	SLIDE(slide1)
	ADDQ $0x8000, R13         // in_cur_base += MATCHFINDER_WINDOW_SIZE
	XORL CX, CX

noslide:
	// ht_matchfinder_longest_match
	LEAL    -0x8000(CX), R15
	MOVWQSX R15, R15          // cutoff
	MOVL    R10, AX           // hash = next_hash (< 2^15)
	MOVL    1(BX), R10
	IMUL3L  $0x1E35A7BD, R10, R10
	SHRL    $(32-HTORD), R10  // next_hash = lz_hash(in_next + 1)
	PREFETCHT0 (DI)(R10*4)    // prefetchw(&mf->hash_tab[next_hash])
	MOVWLZX (DI)(AX*4), DX    // cur_node = bucket[0] (zero-extended: gcc's movzwl)
	MOVW    CX, (DI)(AX*4)    // bucket[0] = cur_pos
	CMPW    DX, R15           // 16-bit mf_pos_t compare (gcc's cmp %r8w,%dx)
	JLE     literal
	MOVWQSX 2(DI)(AX*4), R12  // cur_node = bucket[1]
	MOVW    DX, 2(DI)(AX*4)   // bucket[1] = to_insert
	MOVWQSX DX, DX
	ADDQ    R13, DX           // matchptr
	MOVL    (BX), CX          // seq4
	CMPL    (DX), CX
	JNE     firstmiss

	// lz_extend(in_next, matchptr, 4, 258), its first word written out.
	MOVQ   4(DX), SI
	XORQ   4(BX), SI
	JZ     ext12
	TZCNTQ SI, SI             // nonzero: TZCNT (REP BSF) = BSF
	SHRL   $3, SI
	ADDL   $4, SI
	JMP    second

ext12:
	MOVL $12, SI              // 258 - 12 >= 32: four words, then the loop
	MOVQ (DX)(SI*1), AX
	XORQ (BX)(SI*1), AX
	JNZ  e1d0
	MOVQ 8(DX)(SI*1), AX
	XORQ 8(BX)(SI*1), AX
	JNZ  e1d8
	MOVQ 16(DX)(SI*1), AX
	XORQ 16(BX)(SI*1), AX
	JNZ  e1d16
	MOVQ 24(DX)(SI*1), AX
	XORQ 24(BX)(SI*1), AX
	JNZ  e1d24
	ADDL $32, SI

e1w:
	LEAL 8(SI), AX
	CMPL AX, $258
	JA   e1b
	MOVQ (DX)(SI*1), AX
	XORQ (BX)(SI*1), AX
	JNZ  e1d0
	ADDL $8, SI
	JMP  e1w

e1b:
	CMPL    SI, $258
	JAE     second
	MOVBLZX (DX)(SI*1), AX
	CMPB    AX, (BX)(SI*1)
	JNE     second
	INCL    SI
	JMP     e1b

e1d24:
	ADDL $8, SI

e1d16:
	ADDL $8, SI

e1d8:
	ADDL $8, SI

e1d0:
	TZCNTQ AX, AX
	SHRL   $3, AX
	ADDL   AX, SI

second:
	// The second candidate, if in range and length < nice_len: its first
	// 4 bytes and the 4 bytes ending at offset length must match.
	CMPQ R12, R15
	JLE  match
	CMPL SI, R11
	JAE  match
	ADDQ R13, R12             // matchptr
	CMPL (R12), CX
	JNE  match
	MOVL -3(R12)(SI*1), AX
	CMPL AX, -3(BX)(SI*1)
	JNE  match
	JMP  ext4

firstmiss:
	XORL SI, SI               // length = 0
	CMPQ R12, R15
	JLE  literal
	ADDQ R13, R12             // matchptr
	CMPL (R12), CX
	JNE  literal

ext4:
	// R15 = lz_extend(in_next, matchptr, 4, 258); taken if > length.
	MOVL $4, R15
	MOVQ (R12)(R15*1), AX
	XORQ (BX)(R15*1), AX
	JNZ  e2d0
	MOVQ 8(R12)(R15*1), AX
	XORQ 8(BX)(R15*1), AX
	JNZ  e2d8
	MOVQ 16(R12)(R15*1), AX
	XORQ 16(BX)(R15*1), AX
	JNZ  e2d16
	MOVQ 24(R12)(R15*1), AX
	XORQ 24(BX)(R15*1), AX
	JNZ  e2d24
	ADDL $32, R15

e2w:
	LEAL 8(R15), AX
	CMPL AX, $258
	JA   e2b
	MOVQ (R12)(R15*1), AX
	XORQ (BX)(R15*1), AX
	JNZ  e2d0
	ADDL $8, R15
	JMP  e2w

e2b:
	CMPL    R15, $258
	JAE     e2done
	MOVBLZX (R12)(R15*1), AX
	CMPB    AX, (BX)(R15*1)
	JNE     e2done
	INCL    R15
	JMP     e2b

e2d24:
	ADDL $8, R15

e2d16:
	ADDL $8, R15

e2d8:
	ADDL $8, R15

e2d0:
	TZCNTQ AX, AX
	SHRL   $3, AX
	ADDL   AX, R15

e2done:
	CMPL R15, SI
	JBE  match
	MOVL R15, SI
	MOVQ R12, DX

match:
	// deflate_choose_match(c, length, offset, false, &seq)
	MOVQ    BX, AX
	SUBQ    DX, AX            // offset
	MOVL    $256, CX
	SUBL    AX, CX
	SHRL    $29, CX           // n = (256 - offset) >> 29
	LEAL    -1(AX), R12
	SHRL    CX, R12
	LEAQ    ·deflateOffsetSlot(SB), R15
	MOVBLZX (R15)(R12*1), R12
	LEAL    (R12)(CX*2), R12  // offset_slot
	LEAQ    ·deflateLengthSlot(SB), R15
	MOVBLZX (R15)(SI*1), R15
	INCL    FREQ_LEN(R9)(R15*4) // litlen[DEFLATE_FIRST_LEN_SYM + length_slot]++
	INCL    FREQ_OFF(R9)(R12*4) // offset[offset_slot]++
	MOVL    SI, R15
	SHLL    $23, R15
	ORL     BP, R15
	MOVL    R15, (R8)         // litrunlen_and_length |= length << SEQ_LENGTH_SHIFT
	MOVW    AX, 4(R8)
	MOVW    R12, 6(R8)
	ADDQ    $8, R8            // seq++
	XORL    BP, BP            // seq->litrunlen_and_length = 0

	// ht_matchfinder_skip_bytes(in_next + 1, length - 1)
	LEAQ 5(BX)(SI*1), CX
	LEAQ 258(R14), R15        // in_end
	CMPQ CX, R15
	JHI  skipdone             // count + 5 > in_end - (in_next + 1)
	LEAQ 1(BX), CX
	SUBQ R13, CX              // pos
	LEAQ -2(CX)(SI*1), R15
	CMPQ R15, $0x8000
	JLT  skipnoslide          // pos + count - 1 < MATCHFINDER_WINDOW_SIZE
	SLIDE(slide2)
	ADDQ $0x8000, R13
	SUBQ $0x8000, CX

skipnoslide:
	LEAQ 2(BX), R15           // the bytes hashed next
	LEAL -1(SI), R12          // count

skiploop:
	MOVWLZX (DI)(R10*4), DX
	MOVW   DX, 2(DI)(R10*4)   // bucket[1] = bucket[0]
	MOVW   CX, (DI)(R10*4)    // bucket[0] = pos
	MOVL   (R15), R10
	IMUL3L $0x1E35A7BD, R10, R10
	SHRL   $(32-HTORD), R10
	INCQ   R15
	INCL   CX
	DECL   R12
	JNZ    skiploop
	PREFETCHT0 (DI)(R10*4)    // prefetchw(&mf->hash_tab[hash])

skipdone:
	ADDQ SI, BX               // in_next += length
	JMP  endcheck

literal:
	// deflate_choose_literal(c, *in_next++, false, seq)
	MOVBLZX (BX), AX
	INCL    (R9)(AX*4)
	INCL    BP
	INCQ    BX

endcheck:
	// in_next < in_max_block_end && seq < &sequences[FAST_SEQ_STORE_LENGTH]
	CMPQ BX, blockend-8(SP)
	JAE  done
	CMPQ R8, seqend-16(SP)
	JB   step

done:
	MOVL BP, (R8)
	MOVQ in_base+16(FP), SI
	MOVQ st+40(FP), AX
	SUBQ SI, BX
	MOVQ BX, 0(AX)
	SUBQ SI, R13
	MOVQ R13, 8(AX)
	LEAQ SEQ_OFF(DI), CX
	SUBQ CX, R8
	SHRQ $3, R8
	MOVQ R8, 24(AX)
	MOVL R10, 32(AX)
	RET
