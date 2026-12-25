//go:build amd64 && !appengine && !noasm && !purego && gc

package lz4

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// uint64Column returns n little-endian uint64 values, each the previous one
// plus a step below maxStep.
func uint64Column(n int, maxStep uint64) []byte {
	b := make([]byte, 8*n)
	v, x := uint64(1)<<40, uint64(88172645463325252)
	for i := 0; i < n; i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		v += 1 + x%maxStep
		binary.LittleEndian.PutUint64(b[8*i:], v)
	}
	return b
}

// TestDecodeFastEarlyColumn checks that blocks of integer columns take
// decodeFastEarlyAsm and decode to their input.
func TestDecodeFastEarlyColumn(t *testing.T) {
	for _, maxStep := range []uint64{1, 200, 70000} {
		in := uint64Column(1<<16, maxStep)
		dst := make([]byte, CompressBound(len(in)))
		n := CompressDefault(dst, in)
		if !shortSequences(dst[:n]) {
			t.Errorf("step < %d: shortSequences = false", maxStep)
		}
		out := make([]byte, len(in))
		withAsm(t, true, func() {
			m, err := DecompressSafe(out, dst[:n])
			if err != nil || !bytes.Equal(out[:m], in) {
				t.Errorf("step < %d: %d bytes, %v", maxStep, m, err)
			}
		})
	}
}

// TestShortSequencesWorstCase: the block that makes shortSequences read
// furthest (the longest first literal run with one extension byte, then 16
// tokens with 14 literals each: the last one at index 528), cut at every
// length, with no spare capacity. A length below earlySampleMin must give
// false without a read out of range; the decoder must not panic either.
func TestShortSequencesWorstCase(t *testing.T) {
	b := append([]byte{0xF0, 254}, make([]byte, 269+2)...)
	last := 0
	for i := 0; i < 16; i++ {
		last = len(b)
		b = append(b, 0xE0)
		b = append(b, make([]byte, 14+2)...)
	}
	if last != 528 {
		t.Fatalf("last token at index %d", last)
	}
	b = append(b, make([]byte, earlySampleMin)...)
	out := make([]byte, 4*len(b))
	for n := 0; n <= len(b); n++ {
		src := b[:n:n]
		if got := shortSequences(src); got != (n >= earlySampleMin) {
			t.Errorf("%d bytes: shortSequences = %v", n, got)
		}
		withAsm(t, true, func() { DecompressSafe(out, src) })
	}
}

// FuzzDecodeFastEarlyAsmEquiv runs decodeFastEarlyAsm and decodeFastAsm on
// arbitrary input, into any capacity and after a short prefix: the results
// and the decoded bytes must be equal.
func FuzzDecodeFastEarlyAsmEquiv(f *testing.F) {
	for i, b := range fuzzBlocks(f) {
		f.Add(uint32(i*7919), uint16(i*31), b)
	}
	for i, maxStep := range []uint64{1, 200, 70000} {
		in := uint64Column(2000, maxStep)
		dst := make([]byte, CompressBound(len(in)))
		n := CompressDefault(dst, in)
		f.Add(uint32(len(in)-100*i), uint16(i), dst[:n])
	}
	f.Fuzz(func(t *testing.T, capa uint32, prefix uint16, src []byte) {
		c := fastloopSafeDistance + int(capa%(1<<20))
		p := int(prefix % 2048)
		if len(src) == 0 {
			return
		}
		type result struct {
			out                          []byte
			nip, nop, offset, ml, status int
		}
		run := func(dec func(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int)) (r result) {
			r.out = make([]byte, p+c)
			for i := 0; i < p; i++ {
				r.out[i] = byte(i * 7)
			}
			r.nip, r.nop, r.offset, r.ml, r.status = dec(src, r.out, 0, p, p+c, 0)
			return r
		}
		a, b := run(decodeFastAsm), run(decodeFastEarlyAsm)
		if a.status != b.status {
			t.Fatalf("status %d, early %d", a.status, b.status)
		}
		if a.status > 1 {
			return
		}
		if a.nip != b.nip || a.nop != b.nop || !bytes.Equal(a.out[:a.nop], b.out[:b.nop]) {
			t.Fatalf("ip %d op %d, early ip %d op %d (or other bytes)", a.nip, a.nop, b.nip, b.nop)
		}
		if a.status == 1 && (a.offset != b.offset || a.ml != b.ml) {
			t.Fatalf("pending match %d %d, early %d %d", a.offset, a.ml, b.offset, b.ml)
		}
	})
}
