// The body of greedyLoopAsm (hc_matchfinder_amd64.s), included once per
// pair of hash orders: HC3ORD / HC4ORD (15 / 16 for greedyLoopAsm, less for
// the small-input variants, see small_input.go). Every hash3 / hash4 is
// lz_hash >> (32 - HC3ORD) / (32 - HC4ORD), so only the first 2^HC3ORD /
// 2^HC4ORD heads are read or written. With MAXINS defined (the small-input
// variants), at most MAXINS positions of a match after its first are
// inserted (the window is then slid after the match if one of the skipped
// positions would have slid it).
// With NOBLOCKSPLIT defined (also the small-input variants), no block split
// statistics are gathered and the loop does not return for a split check.
// With HCBIAS defined the run is biased (matchfinder_bias.go), and without
// HC3ON there is no hash3 (hc_nohash3.go).

	MOVQ pg+0(FP), DI
	MOVQ freqs+8(FP), AX
	MOVQ AX, freqs-16(SP)
	MOVQ stats+16(FP), AX
	MOVQ AX, stats-24(SP)
	MOVQ in_base+24(FP), R9
	MOVQ in_len+32(FP), CX
	LEAQ (R9)(CX*1), DX
	MOVQ DX, inend-88(SP)
	SUBQ $258, DX
	MOVQ DX, limit-32(SP)
	MOVQ st+48(FP), AX
	MOVQ 0(AX), BX
	ADDQ R9, BX
	MOVQ 8(AX), R13
#ifdef HCBIAS
	MOVQ R13, CX
	NOTQ CX
	MOVQ CX, cutoff-96(SP)    // bias - 1 = -st.inCurBase - 1
#endif
	ADDQ R9, R13
	MOVQ 16(AX), CX
	ADDQ R9, CX
	MOVQ CX, blockbegin-80(SP)
	MOVQ 24(AX), CX
	ADDQ R9, CX
	MOVQ CX, blockend-40(SP)
	LEAQ GSEQ_END(DI), CX
	MOVQ CX, seqend-48(SP)
	MOVL 40(AX), R11
	ANDL $((1<<HC3ORD)-1), R11 // next_hashes[0] (masked: HCSEARCH258's entry condition)
	MOVL 44(AX), BP
	ANDL $((1<<HC4ORD)-1), BP // next_hashes[1]
	MOVL 48(AX), CX
	MOVL CX, minlen-56(SP)
	MOVL 52(AX), CX
	MOVL CX, nicelen-64(SP)
	MOVL 56(AX), CX
	MOVL CX, depth-60(SP)
	MOVQ 32(AX), R9
	LEAQ GSEQ_OFF(DI)(R9*8), R9 // seqp (R9 across positions)

gstep:
	CMPQ BX, limit-32(SP)
	JHI  gtail                // fewer than DEFLATE_MAX_MATCH_LEN bytes remain
	MOVL minlen-56(SP), R10
	DECL R10                  // best_len = min_len - 1
	MOVL depth-60(SP), R12
	HCSEARCH258(nicelen-64(SP), gns, gsl, gc4, gl4, ghv, gnb, gl5, gn5, gcd, ge8, ge1, gd24, gd16, gd8, gdd, ged, grl, got)

gchoose:
	// length >= min_len && (length > DEFLATE_MIN_MATCH_LEN || offset <= 4096)
	CMPL R10, minlen-56(SP)
	JB   gliteral
	MOVQ BX, AX
	SUBQ R8, AX               // offset
	CMPL R10, $3
	JA   gmatch
	CMPQ AX, $4096
	JA   gliteral

gmatch:
	// deflate_choose_match(c, length, offset, true, &seq)
	MOVL    $256, CX
	SUBL    AX, CX
	SHRL    $29, CX           // n = (256 - offset) >> 29
	LEAL    -1(AX), DX
	SHRL    CX, DX
	LEAQ    ·deflateOffsetSlot(SB), R8
	MOVBLZX (R8)(DX*1), DX
	LEAL    (DX)(CX*2), DX    // offset_slot
	MOVQ    freqs-16(SP), R8
	LEAQ    ·deflateLengthSlot(SB), CX
	MOVBLZX (CX)(R10*1), CX
	INCL    FREQ_LEN(R8)(CX*4) // litlen[DEFLATE_FIRST_LEN_SYM + length_slot]++
	INCL    FREQ_OFF(R8)(DX*4) // offset[offset_slot]++
#ifndef NOBLOCKSPLIT
	MOVQ    stats-24(SP), R8
	CMPL    R10, $9
	SBBL    CX, CX
	INCL    CX                // length >= 9
	INCL    OBS_MATCH(R8)(CX*4) // observe_match
	INCL    OBS_NUM(R8)
#endif
	MOVL    R10, CX
	SHLL    $23, CX
	ORL     CX, (R9)          // litrunlen_and_length |= length << SEQ_LENGTH_SHIFT
	MOVW    AX, 4(R9)
	MOVW    DX, 6(R9)
	ADDQ    $8, R9            // seq++
	MOVL    $0, (R9)
	MOVQ    R9, seqp-8(SP)    // spilled: the skip uses R9

	// hc_matchfinder_skip_bytes(in_next + 1, length - 1)
	LEAQ 5(BX)(R10*1), CX
	CMPQ CX, inend-88(SP)
	JHI  gskipdone            // count + 5 > in_end - (in_next + 1)
	LEAQ 1(BX), CX
	SUBQ R13, CX              // cur_pos
	LEAL -1(R10), R12         // count
#ifdef MAXINS
	// not in C (small-input variants): at most MAXINS positions inserted.
	CMPL R12, $MAXINS
	JBE  gskipcnt
	MOVL $MAXINS, R12
gskipcnt:
#endif

	// Two positions per step, cur_pos and cur_pos + 1, while both are
	// left and neither needs a slide (cur_pos + 2 <= min(end, 0x8000)),
	// then one per step with the slide check. A stored cur_pos is < 0x8000,
	// so next_tab needs no masking. A step loads both hash4 buckets before
	// its stores; the second one is cur_pos if both hashes are equal (what
	// C's load after the first store reads), so the tables end as C's. The
	// bytes of position p are at in_cur_base + p (R13 + CX). The 16-bit
	// table loads are zero-extending (a 16-bit MOVW into a register merges
	// with its old value: a dependency from one position's load to the
	// next).
	ADDL    CX, R12           // end = cur_pos + count
	MOVL    $0x8000, R15
	CMPL    R12, R15
	CMOVLLT R12, R15
	SUBL    $2, R15           // a pair step while cur_pos <= min(end, 0x8000) - 2
	CMPL    CX, R15
	JGT     gskiprest

gskippair:
	MOVL    1(R13)(CX*1), R14 // the bytes of cur_pos + 1
	MOVL    2(R13)(CX*1), SI  // the bytes of cur_pos + 2 (the next hashes)
	IMUL3L  $0x1E35A7BD, R14, R9
	SHRL    $(32-HC4ORD), R9  // hash4 of cur_pos + 1
#ifdef HC3ON
	ANDL    $0xFFFFFF, R14
	IMUL3L  $0x1E35A7BD, R14, R8
	SHRL    $(32-HC3ORD), R8  // hash3 of cur_pos + 1
#endif
	MOVWLZX HASH4_OFF(DI)(BP*2), AX
	MOVWLZX HASH4_OFF(DI)(R9*2), DX
	CMPL    R9, BP
	CMOVLEQ CX, DX
#ifdef HC3ON
	MOVW    CX, (DI)(R11*2)   // hash3_tab[hash3] = cur_pos
#endif
	MOVW    AX, NEXT_OFF(DI)(CX*2) // next_tab[cur_pos] = hash4_tab[hash4]
	MOVW    CX, HASH4_OFF(DI)(BP*2) // hash4_tab[hash4] = cur_pos
	LEAL    1(CX), AX
#ifdef HC3ON
	MOVW    AX, (DI)(R8*2)
#endif
	MOVW    DX, NEXT_OFF+2(DI)(CX*2)
	MOVW    AX, HASH4_OFF(DI)(R9*2)
	IMUL3L  $0x1E35A7BD, SI, BP
	SHRL    $(32-HC4ORD), BP
#ifdef HC3ON
	ANDL    $0xFFFFFF, SI
	IMUL3L  $0x1E35A7BD, SI, R11
	SHRL    $(32-HC3ORD), R11
#endif
	ADDL    $2, CX
	CMPL    CX, R15
	JLE     gskippair

gskiprest:
	SUBL CX, R12              // the positions left
	JEQ  gskipend
	LEAQ 1(R13)(CX*1), SI     // the bytes hashed next

gskip1:
	CMPL CX, $0x8000
	JNE  gskipns
	HCSLIDE(gslide)
	ADDQ $0x8000, R13
	XORL CX, CX

gskipns:
#ifdef HC3ON
	MOVW    CX, (DI)(R11*2)   // hash3_tab[hash3] = cur_pos
#endif
	MOVWLZX HASH4_OFF(DI)(BP*2), AX
	MOVW    AX, NEXT_OFF(DI)(CX*2) // next_tab[cur_pos] = hash4_tab[hash4]
	MOVW    CX, HASH4_OFF(DI)(BP*2) // hash4_tab[hash4] = cur_pos
	MOVL    (SI), R14
	INCQ    SI
	IMUL3L  $0x1E35A7BD, R14, BP
	SHRL    $(32-HC4ORD), BP
#ifdef HC3ON
	ANDL    $0xFFFFFF, R14
	IMUL3L  $0x1E35A7BD, R14, R11
	SHRL    $(32-HC3ORD), R11
#endif
	INCL    CX
	DECL    R12
	JNZ     gskip1

gskipend:
#ifdef MAXINS
	// If positions were left out, the hashes of the bytes after the match
	// (in_next + length + 4 <= in_end: the skip condition).
	CMPL   R10, $(MAXINS+1)
	JBE    gskipdone
	MOVL   (BX)(R10*1), R14
	MOVL   R14, BP
	ANDL   $0xFFFFFF, R14
	IMUL3L $0x1E35A7BD, R14, R11
	IMUL3L $0x1E35A7BD, BP, BP
	SHRL   $(32-HC3ORD), R11
	SHRL   $(32-HC4ORD), BP
	// The slide that the insertion of the skipped positions would have
	// done (one at cur_pos 0x8000, i.e. in_next + length - in_cur_base >
	// 0x8000; nothing is written to the tables in between, so sliding
	// here leaves them the same).
	LEAQ   (BX)(R10*1), CX
	SUBQ   R13, CX
	CMPQ   CX, $0x8000
	JLE    gskipdone
	HCSLIDE(gmslide)
	ADDQ   $0x8000, R13
#endif

gskipdone:
	MOVQ seqp-8(SP), R9
	ADDQ R10, BX              // in_next += length
	CMPQ R9, seqend-48(SP)
	JB   gendcheck            // (only a match advances seq)
	JMP  gdone

gliteral:
	// deflate_choose_literal(c, *in_next++, true, seq)
	MOVBLZX (BX), AX
	MOVQ    freqs-16(SP), R8
	INCL    (R8)(AX*4)
#ifndef NOBLOCKSPLIT
	MOVL    AX, CX
	SHRL    $5, CX
	ANDL    $6, CX
	ANDL    $1, AX
	ORL     AX, CX            // ((lit >> 5) & 0x6) | (lit & 1)
	MOVQ    stats-24(SP), R8
	INCL    (R8)(CX*4)        // observe_literal
	INCL    OBS_NUM(R8)
#endif
	INCL    (R9)
	INCQ    BX

gendcheck:
	CMPQ BX, blockend-40(SP)
	JAE  gdone
#ifdef NOBLOCKSPLIT
	JMP  gstep                // no block splitting: no statistics
#endif
	// ready_to_check_block(&c->split_stats, in_block_begin, in_next, in_end)
	MOVQ stats-24(SP), CX
	CMPL OBS_NUM(CX), $512
	JB   gstep
	MOVQ BX, CX
	SUBQ blockbegin-80(SP), CX
	CMPQ CX, $5000
	JLT  gstep
	MOVQ inend-88(SP), CX
	SUBQ BX, CX
	CMPQ CX, $5000
	JLT  gstep

gdone:
	MOVQ st+48(FP), AX
	LEAQ GSEQ_OFF(DI), DX
	SUBQ DX, R9
	SHRQ $3, R9
	MOVQ R9, 32(AX)           // st.seq (R9 is stored only here)
	MOVQ in_base+24(FP), R9
	SUBQ R9, BX
	MOVQ BX, 0(AX)
	SUBQ R9, R13
	MOVQ R13, 8(AX)
	MOVL R11, 40(AX)
	MOVL BP, 44(AX)
	RET

	// Fewer than DEFLATE_MAX_MATCH_LEN bytes remain (in_next < in_end:
	// in_next < in_max_block_end): adjust_max_and_nice_len, max_len =
	// in_end - in_next and nice_len = min(nice_len, max_len) (C's nice_len
	// only decreases, as max_len does, so this is its value), and the
	// search with them (HCSEARCH: its max_len < 5 exit, lz_extend up to
	// max_len), then the same choice and skip as above.
gtail:
	MOVQ    inend-88(SP), CX
	SUBQ    BX, CX
	MOVL    CX, maxlen-72(SP)
	MOVL    nicelen-64(SP), DX
	CMPL    DX, CX
	CMOVLHI CX, DX
	MOVL    DX, tnice-68(SP)
	MOVL    minlen-56(SP), R10
	DECL    R10
	MOVL    depth-60(SP), R12
	HCSEARCH(maxlen-72(SP), tnice-68(SP), gtns, gtsl, gtc4, gtl4, gthv, gtnb, gtl5, gtn5, gtcd, gte8, gte1, gtd24, gtd16, gtd8, gtdd, gted, gtrl, gtot)
	JMP     gchoose
