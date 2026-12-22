//go:build amd64 && !appengine && !noasm && !purego && gc

package huf

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useHufAsm selects the assembly Huffman stream writer (baseline amd64);
// useHufBMI2 its BMI2 variant.
var useHufAsm, useHufBMI2 bool

func init() {
	cpu.RegisterAsm("huf", &useHufAsm, func() bool { return true })
	cpu.RegisterAsm("huf-bmi2", &useHufBMI2, func() bool { return cpu.X86.HasBMI2 })
}

// compress1XAsm encodes src backwards with the 256 codes at ct (CElt: code
// in the top bits, length in the low byte) into dst, as
// compress1XBodyGeneric, and returns the stream size or 0 if it did not
// fit. Its flushes differ from C's unrolled loops, which cannot change the
// bytes: the stream is the codes' bits in order, and whether it fits only
// depends on their total (HUF_flushBits clamps the write offset at
// len(dst)-8 and HUF_closeCStream fails once it is reached).
//
// Preconditions (checked by compress1XBody): len(dst) > 8; every code
// length is at most 12 (HUF_TABLELOG_MAX), so 4 codes fit after a flush.
//
//go:noescape
func compress1XAsm(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt) int

// compress1XAsmBMI2 is compress1XAsm using BMI2 (SHRX), with the same
// preconditions.
//
//go:noescape
func compress1XAsmBMI2(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt) int

// compress1XAsmBMI2x5 is compress1XAsmBMI2 flushing every 5 codes, for
// tableLog <= 11 (5 codes and the 7 bits left by a flush fit in 64).
//
//go:noescape
func compress1XAsmBMI2x5(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt) int

// compress1XAsmBMI2x10 is compress1XAsmBMI2x5 with 10 codes per loop
// iteration and unclamped flushes, for tableLog <= 11 and dstLen >=
// srcLen*tableLog/8 + 8 (C: HUF_tightCompressBound, below which C clamps).
//
//go:noescape
func compress1XAsmBMI2x10(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt) int

// compress1XAsmBMI2x10n is compress1XAsmBMI2x10 for tableLog <= 10, which
// needs no noise clearing.
//
//go:noescape
func compress1XAsmBMI2x10n(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt) int

// compress1XAsmVariant runs compress1XAsmBMI2x10n, compress1XAsmBMI2x10,
// compress1XAsmBMI2x5 or compress1XAsmBMI2 (by tableLog and dstLen) when
// BMI2 is on, else compress1XAsm.
func compress1XAsmVariant(dst *byte, dstLen int, src *byte, srcLen int, ct *CElt, tableLog uint32) int {
	if useHufBMI2 {
		if tableLog <= 11 {
			if dstLen >= srcLen*int(tableLog)>>3+8 {
				if tableLog <= 10 {
					return compress1XAsmBMI2x10n(dst, dstLen, src, srcLen, ct)
				}
				return compress1XAsmBMI2x10(dst, dstLen, src, srcLen, ct)
			}
			return compress1XAsmBMI2x5(dst, dstLen, src, srcLen, ct)
		}
		return compress1XAsmBMI2(dst, dstLen, src, srcLen, ct)
	}
	return compress1XAsm(dst, dstLen, src, srcLen, ct)
}
