package deflate

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

// asHC returns the hcMatchfinder whose tables mf stands for: the same hash
// tables, and as next_tab the low link of every row.
func (mf *hcRowMatchfinder) asHC() *hcMatchfinder {
	hc := &hcMatchfinder{hash3Tab: mf.hash3Tab, hash4Tab: mf.hash4Tab}
	for i, r := range mf.rowTab {
		hc.nextTab[i] = mfPos(uint16(r))
	}
	return hc
}

// TestHcRowsEquiv runs the same searches and skips on hcMatchfinder, on
// hcRowMatchfinder and on its assembly search (hcRowLongestMatchAsmForTest,
// the Go method in builds without it): every result, *inBase and
// nextHashes must be equal, and the tables (hcMatchfinder's next_tab being
// the low link of each row) at every slide and at the end. Inputs of several
// windows of random, low-entropy, periodic and record data; depths from 1
// to 600, best lengths 0..6 and from earlier results, nice lengths up to
// 258 and max lengths cut near the end of the input.
func TestHcRowsEquiv(t *testing.T) {
	r := rand.New(rand.NewPCG(31, 41))
	n := 3*matchfinderWindowSize + 1000
	if testing.Short() {
		n = 2*matchfinderWindowSize + 500
	}
	var inputs [][]byte
	rnd := make([]byte, n)
	low := make([]byte, n)
	per := make([]byte, n)
	for i := range rnd {
		rnd[i] = byte(r.Uint32())
		low[i] = "ab"[r.IntN(2)]
		per[i] = "abcdefgh"[i%(3+i/5000%6)]
	}
	inputs = append(inputs, rnd, low, per, structuredInput(7, n), hcRecords(r, n, 30), jsonLike(9, n))
	depths := []uint32{1, 2, 3, 4, 5, 7, 8, 9, 16, 35, 100, 300, 600}
	hc := new(hcMatchfinder)
	rows := new(hcRowMatchfinder)
	asm := new(hcRowMatchfinder)
	for k, in := range inputs {
		hc.init()
		rows.init()
		asm.init()
		poisonRows(rows)
		poisonRows(asm)
		*hc = *rows.asHC()
		var bh, br, ba int
		var nh, nr, na [2]uint32
		same := func(where string, p int) {
			t.Helper()
			if *rows.asHC() != *hc || *rows != *asm {
				t.Fatalf("input %d, %s at %d: tables differ", k, where, p)
			}
		}
		for p := 0; p < len(in); {
			if r.IntN(8) == 0 {
				c := uint32(1 + r.IntN(8))
				if r.IntN(4) == 0 {
					c = uint32(1 + r.IntN(300))
				}
				hc.skipBytes(in, &bh, p, len(in), c, &nh)
				rows.skipBytes(in, &br, p, len(in), c, &nr)
				asm.skipBytes(in, &ba, p, len(in), c, &na)
				p += int(c)
			} else {
				maxLen := uint32(min(258, len(in)-p))
				niceLen := min(maxLen, uint32(3+r.IntN(256)))
				bestLen := uint32(r.IntN(7))
				depth := depths[r.IntN(len(depths))]
				l1, o1 := hc.longestMatch(in, &bh, p, bestLen, maxLen, niceLen, depth, &nh)
				l2, o2 := rows.longestMatch(in, &br, p, bestLen, maxLen, niceLen, depth, &nr)
				l3, o3 := hcRowLongestMatchAsmForTest(asm, in, &ba, p, bestLen, maxLen, niceLen, depth, &na)
				if l1 != l2 || o1 != o2 || l1 != l3 || o1 != o3 {
					t.Fatalf("input %d at %d (best %d max %d nice %d depth %d): hc %d/%d, rows %d/%d, asm %d/%d",
						k, p, bestLen, maxLen, niceLen, depth, l1, o1, l2, o2, l3, o3)
				}
				p++
			}
			if bh != br || bh != ba || nh != nr || nh != na {
				t.Fatalf("input %d at %d: inBase %d %d %d, nextHashes %v %v %v", k, p, bh, br, ba, nh, nr, na)
			}
			if p-bh >= matchfinderWindowSize-2 && p-bh <= matchfinderWindowSize {
				same("near a slide", p)
			}
		}
		same("end", len(in))
	}
}

// TestHcRowsCompressEquiv: Compress and CompressChunk (with a history) at
// levels 5..9 give the same output with the rows (useHCRows; the assembly
// loop on and off, hcRowsGo) as without, on inputs of up to several windows, with one
// compressor reused across the inputs and the modes.
func TestHcRowsCompressEquiv(t *testing.T) {
	saved, savedGo := useHCRows, hcRowsGo
	defer func() { useHCRows, hcRowsGo = saved, savedGo }()
	hcRowsGo = true
	r := rand.New(rand.NewPCG(5, 9))
	var inputs [][]byte
	for _, n := range []int{100, 3000, matchfinderWindowSize + 7, 150000} {
		inputs = append(inputs, structuredInput(uint64(n), n), hcRecords(r, n, 300), jsonLike(uint64(n), n))
	}
	for level := 5; level <= 9; level++ {
		c := mustCompressor(t, level)
		for i, in := range inputs {
			h := len(in) / 3
			var want, wantChunk []byte
			for k, mode := range []struct{ rows, asm bool }{{false, true}, {true, true}, {true, false}, {false, false}} {
				useHCRows = mode.rows
				var got, gotChunk []byte
				withDeflateAsm(mode.asm, func() {
					got = compressAt(t, c, in)
					dst := make([]byte, c.CompressChunkBound(len(in)))
					gotChunk = dst[:c.CompressChunk(dst, in[:h], in[h:], true)]
				})
				if k == 0 {
					want, wantChunk = got, gotChunk
					continue
				}
				if !bytes.Equal(got, want) || !bytes.Equal(gotChunk, wantChunk) {
					t.Fatalf("level %d input %d (%d bytes), rows %v asm %v: output differs", level, i, len(in),
						mode.rows, mode.asm)
				}
			}
		}
	}
}

// TestHcRowsSwitch: one reused Compressor per level 5..9 alternates inputs
// below and above hcRowsMinInput (so between hcMatchfinder, sparse-cleared
// after small inputs, and the rows), and a CompressChunk stream crosses the
// threshold with its history; every output must equal that of a Compressor
// without the rows run through the same sequence.
func TestHcRowsSwitch(t *testing.T) {
	saved, savedGo := useHCRows, hcRowsGo
	defer func() { useHCRows, hcRowsGo = saved, savedGo }()
	hcRowsGo = true
	sizes := []int{100, 2559, 2560, 2561, 2600, 50000, 70000, 40, 2000, 3000, 1000, 40000, 2560, 2561}
	src := structuredInput(77, 70000)
	for level := 5; level <= 9; level++ {
		rows, plain := mustCompressor(t, level), mustCompressor(t, level)
		for round := range 2 {
			for i, n := range sizes {
				in := src[i*31 : i*31+n]
				if i%2 == 1 {
					in = jsonLike(uint64(i+round), n)
				}
				useHCRows = true
				got := compressAt(t, rows, in)
				useHCRows = false
				want := compressAt(t, plain, in)
				if !bytes.Equal(got, want) {
					t.Fatalf("level %d round %d input %d (%d bytes): output differs", level, round, i, n)
				}
			}
		}
		// A stream of chunks: the first ones (history included) under the
		// threshold, then over it.
		for _, step := range []int{500, 1200} {
			for end := step; end <= 12000; end += step {
				h := max(0, end-step-3000)
				dst := make([]byte, rows.CompressChunkBound(step))
				useHCRows = true
				got := bytes.Clone(dst[:rows.CompressChunk(dst, src[h:end-step], src[end-step:end], false)])
				useHCRows = false
				want := dst[:plain.CompressChunk(dst, src[h:end-step], src[end-step:end], false)]
				if !bytes.Equal(got, want) {
					t.Fatalf("level %d chunk step %d ending at %d: output differs", level, step, end)
				}
			}
		}
	}
}
