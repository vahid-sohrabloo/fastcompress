//go:build amd64 && !appengine && !noasm && !purego && gc

package lz4

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useDecAsm selects the assembly fast loop of the block decoder (baseline
// amd64 instructions only).
var useDecAsm bool

func init() {
	cpu.RegisterAsm("decodeFast", &useDecAsm, func() bool { return true })
}

// decodeFastAsm runs decompressGeneric's fast loop for a block without
// external dictionary (lz4_decompress_amd64.s has the statuses and the
// bounds proof).
//
//go:noescape
func decodeFastAsm(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int)

// decodeFastPrefix64kAsm is decodeFastAsm with op - lowPrefix >= 65535 (C:
// withPrefix64k): every match lies in the history, unchecked.
//
//go:noescape
func decodeFastPrefix64kAsm(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int)

// decodeFastEarlyAsm is decodeFastAsm with the match of a short sequence
// loaded before the literals are stored; faster on runs of short sequences
// (integer columns), slower when long matches are frequent.
//
//go:noescape
func decodeFastEarlyAsm(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int)

// earlySampleMin is the smallest input shortSequences looks at (the sample
// costs a few ns per block).
const earlySampleMin = 4096

// shortSequences reports whether the 16 sequences after the block's first
// have literal and match lengths without extension bytes.
func shortSequences(src []byte) bool {
	if len(src) < earlySampleMin {
		return false
	}
	t := int(src[0])
	ip := 1
	ll := t >> mlBits
	if ll == runMask {
		if src[1] == 255 {
			return false
		}
		ll += int(src[1])
		ip = 2
	}
	if t&mlMask == mlMask {
		return false
	}
	ip += ll + 2
	// ip <= 274 here and grows by at most 17 per sequence
	for i := 0; i < 16; i++ {
		t := src[ip]
		if t >= runMask<<mlBits || t&mlMask == mlMask {
			return false
		}
		ip += 1 + int(t>>mlBits) + 2
	}
	return true
}

// decodeFastStart runs the fast loop of a block with less than 64 KB of
// history.
func decodeFastStart(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int) {
	if shortSequences(src) {
		return decodeFastEarlyAsm(src, out, ip, op, oend, lowPrefix)
	}
	return decodeFastAsm(src, out, ip, op, oend, lowPrefix)
}
