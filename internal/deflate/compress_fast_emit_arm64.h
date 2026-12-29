// A match of the search loops of the small-input tuning
// (compress_fastest_small_arm64.s, compress_fast3_arm64.s,
// compress_fast5_arm64.s): its extension backwards over the literals not
// output yet, its sequence, and the symbol counts of the literals before it
// and of the match. Ends before the label nocount, which the including body
// defines. With EMIT_COUNT defined R21 == 0 leaves out the counts.
//
// In: R12 = &in[t], R14 = &in[s], R13 t, R6 s, R8 l; R1 freqs, R2 &seqs[seq]
// (advanced), R3 &in[0], R7 nextEmit, R22 matched (updated); EMIT_OSLOT and
// EMIT_LSLOT are the registers of deflateOffsetSlot and deflateLengthSlot.
// R13, R6 and R8 are updated. Clobbers R12, R14, R15, R17, R25.

back:
	// Backwards over the literals not output yet.
	CBZ   R13, backdone          // t == 0
	CMP   R7, R6
	BLE   backdone               // s <= nextEmit
	CMP   $258, R8
	BGE   backdone
	MOVBU -1(R12), R17
	MOVBU -1(R14), R25
	CMPW  R17, R25
	BNE   backdone
	SUB   $1, R12, R12
	SUB   $1, R14, R14
	SUB   $1, R13, R13
	SUB   $1, R6, R6
	ADD   $1, R8, R8
	JMP   back

backdone:
	// The sequence: literal run s - nextEmit, length l, offset s - t.
	SUB   R13, R6, R12           // offset
	SUB   R7, R6, R15            // literal run
	ORRW  R8<<23, R15, R15
	MOVW  R15, (R2)
	MOVH  R12, 4(R2)
	// deflateGetOffsetSlot(offset)
	MOVW  $256, R15
	SUBW  R12, R15, R15
	LSRW  $29, R15, R15          // n
	SUBW  $1, R12, R17
	LSRW  R15, R17, R17
	MOVBU (EMIT_OSLOT)(R17), R17
	ADDW  R15<<1, R17, R17       // offsetSlot
	MOVH  R17, 6(R2)
	ADD   $8, R2, R2
	MOVW  ZR, (R2)               // seqs[seq].litrunlenAndLength = 0
	ADD   R8, R22, R22           // matched += l
#ifdef EMIT_COUNT
	CBZW  R21, nocount
#endif
	ADD   $FREQ_OFF, R1, R15
	MOVWU (R15)(R17<<2), R25
	ADDW  $1, R25, R25
	MOVW  R25, (R15)(R17<<2)
	MOVBU (EMIT_LSLOT)(R8), R17
	ADD   $FREQ_LEN, R1, R15
	MOVWU (R15)(R17<<2), R25
	ADDW  $1, R25, R25
	MOVW  R25, (R15)(R17<<2)
	// The literals [nextEmit, s), up to &in[s] (R14).
	ADD   R3, R7, R12
	CMP   R14, R12
	BHS   nocount

litloop:
	MOVBU.P 1(R12), R15
	MOVWU (R1)(R15<<2), R17
	ADDW  $1, R17, R17
	MOVW  R17, (R1)(R15<<2)
	CMP   R14, R12
	BLO   litloop
