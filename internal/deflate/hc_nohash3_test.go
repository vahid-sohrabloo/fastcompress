package deflate

import (
	"bytes"
	"encoding/binary"
	"math/rand/v2"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
)

// noH3TestInput returns n bytes in segments of 2000 to 73000 bytes,
// alternately of 16 different bytes (min_len >= 4: blocks without hash3) and
// of all 256 (min_len 3), a third of both made of copies of 1 to 12 earlier
// bytes from up to 3000 or up to 40000 bytes back: the length 3 matches of
// a segment of the second kind reach into the one before, whose positions
// rebuildHash3 inserted.
func noH3TestInput(r *rand.Rand, n int) []byte {
	b := make([]byte, 0, n)
	text := r.IntN(2) == 0
	for len(b) < n {
		end := min(n, len(b)+[]int{2000, 5000, 9000, 12000, 30000, 70000}[r.IntN(6)]+r.IntN(3000))
		for len(b) < end {
			l := 1 + r.IntN(12)
			switch {
			case len(b) > 8 && r.IntN(3) == 0:
				d := 1 + r.IntN(min(len(b), 3000))
				if r.IntN(2) == 0 {
					d = 1 + r.IntN(min(len(b), 40000))
				}
				for range l {
					b = append(b, b[len(b)-d])
				}
			case text:
				for range l {
					b = append(b, "etaoin shrdlu,.\n"[r.IntN(16)])
				}
			default:
				for range l {
					b = append(b, byte(r.IntN(256)))
				}
			}
		}
		text = !text
	}
	return b[:n]
}

// noH3TestInputs returns inputs of up to 300 KiB (window slides while
// hash3 is left out, more than a window without it) and a few short ones.
func noH3TestInputs() [][]byte {
	r := rand.New(rand.NewPCG(31, 5))
	count := 40
	if testing.Short() {
		count = 12
	}
	var inputs [][]byte
	for i := range count {
		n := 10000 + r.IntN(290000)
		if i%5 == 4 {
			n = r.IntN(12000)
		}
		inputs = append(inputs, noH3TestInput(r, n))
	}
	return inputs
}

// TestHcNoH3MatchesGo: levels 2..4 with the assembly loops, which leave
// hash3 out of the blocks with min_len >= 4 (hc_nohash3.go), give the
// output of the Go loop (which never does) on inputs whose blocks alternate
// between min_len >= 4 and min_len 3; both kinds of block and the rebuild
// must occur.
func TestHcNoH3MatchesGo(t *testing.T) {
	inputs := noH3TestInputs()
	for level := 2; level <= 4; level++ {
		c := mustCompressor(t, level)
		ref := mustCompressor(t, level)
		for i, data := range inputs {
			dst := make([]byte, c.CompressBound(len(data)))
			refDst := make([]byte, len(dst))
			var want int
			withDeflateAsm(false, func() { want = ref.Compress(refDst, data) })
			got := c.Compress(dst, data)
			if got != want || !bytes.Equal(dst[:got], refDst[:want]) {
				t.Fatalf("level %d, input %d (%d bytes): output differs from the Go loop's (%d vs %d bytes)", level, i,
					len(data), got, want)
			}
		}
	}
}

// TestHcNoH3MatchLibdeflate: the same inputs give libdeflate's output.
func TestHcNoH3MatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	inputs := noH3TestInputs()
	for level := 2; level <= 4; level++ {
		recs := make([]ldBatchRec, len(inputs))
		for i, data := range inputs {
			recs[i] = ldBatchRec{level: level, capBytes: -1, data: data}
		}
		want := ldCompressBatch(t, recs)
		c := mustCompressor(t, level)
		for i, data := range inputs {
			dst := make([]byte, c.CompressBound(len(data)))
			if got := dst[:c.Compress(dst, data)]; !bytes.Equal(got, want[i]) {
				t.Fatalf("level %d, input %d (%d bytes): output differs from libdeflate's (%d vs %d bytes)", level, i,
					len(data), len(got), len(want[i]))
			}
		}
	}
}

// noH3Pos0Input returns an input that starts with the k-th 4 bytes whose
// hash4 is 0 (and whose hash3 is not), goes on with 12000 bytes of alpha
// different ones (a block with min_len >= 4 if alpha is below 76: exactly 4
// from 36, where a search still looks at the hash3 bucket) and 18000 of
// many more (min_len 3), and has its first 4 bytes again at q and nowhere else the hash3 of
// its first 3; ok is false if there is no such input for k. C inserts
// position 0 at hash 0 in both tables (next_hashes starts as {0, 0}), so the
// search at q finds it only if the hash3 bucket of q holds a position in
// range, which here it does not.
func noH3Pos0Input(r *rand.Rand, k uint32, q, alpha int) (in []byte, ok bool) {
	inv := uint32(1) // of the multiplier of lzHash, mod 2^32
	for range 5 {
		inv *= 2 - 0x1E35A7BD*inv
	}
	seq := k * inv // seq * multiplier = k < 2^16: hash4 0
	x := lzHash(seq&0xFFFFFF, hcMatchfinderHash3Order)
	if x == 0 {
		return nil, false
	}
	in = binary.LittleEndian.AppendUint32(nil, seq)
	for len(in) < 12000 {
		in = append(in, byte(' '+r.IntN(alpha)))
	}
	for len(in) < 30000 {
		in = append(in, byte(100+min(r.IntN(120), r.IntN(120), r.IntN(120))))
	}
	binary.LittleEndian.PutUint32(in[q:], seq)
	for p := 1; p < q+8; p++ {
		if p != q && lzHash(loadLE32(in, p)&0xFFFFFF, hcMatchfinderHash3Order) == x {
			return nil, false
		}
	}
	return in, true
}

// TestHcNoH3Pos0MatchLibdeflate: levels 2..4 give libdeflate's output (and
// the Go loop's) when the first 4 bytes of the input, which C inserts at
// hash 0 whatever their hashes, come again where no other position has
// their hash3: in a block with min_len 4 (C stops at the empty hash3
// bucket; a search without hash3 would find position 0 in the hash4 chain)
// and in a later block with min_len 3 (the same empty bucket). The rebuilt
// hash3_tab is not checked here: TestRebuildHash3 does that.
func TestHcNoH3Pos0MatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	r := rand.New(rand.NewPCG(1, 2))
	var inputs [][]byte
	for _, v := range [][2]int{{6000, 50}, {6000, 16}, {24000, 50}, {24000, 16}} {
		for k, n := uint32(1), 0; k < 400 && n < 30; k++ {
			if in, ok := noH3Pos0Input(r, k, v[0], v[1]); ok {
				inputs = append(inputs, in)
				n++
			}
		}
		inputs = append(inputs, noH3TestInput(r, 20000))
	}
	for level := 2; level <= 4; level++ {
		recs := make([]ldBatchRec, len(inputs))
		for i, data := range inputs {
			recs[i] = ldBatchRec{level: level, capBytes: -1, data: data}
		}
		want := ldCompressBatch(t, recs)
		c := mustCompressor(t, level)
		ref := mustCompressor(t, level)
		for i, data := range inputs {
			dst := make([]byte, c.CompressBound(len(data)))
			refDst := make([]byte, len(dst))
			var goLen int
			withDeflateAsm(false, func() { goLen = ref.Compress(refDst, data) })
			if !bytes.Equal(refDst[:goLen], want[i]) {
				t.Fatalf("level %d, input %d: the Go loop's output differs from libdeflate's (%d vs %d bytes)", level, i, goLen,
					len(want[i]))
			}
			if got := dst[:c.Compress(dst, data)]; !bytes.Equal(got, want[i]) {
				t.Errorf("level %d, input %d (first 4 bytes % x): output differs from libdeflate's (%d vs %d bytes)", level, i,
					data[:4], len(got), len(want[i]))
			}
		}
	}
}

// hash3TabModel returns hash3_tab as a C run over in leaves it before the
// search at end, and the input position of its matchfinder position 0: the
// table starts at MATCHFINDER_INITVAL, slides when a position reaches
// MATCHFINDER_WINDOW_SIZE (entries lowered by it, not below
// MATCHFINDER_INITVAL), and takes every position p with p + 5 <= len(in)
// under the hash3 of its bytes, position 0 under 0 (next_hashes starts as
// {0, 0}). Positions from noFrom on are passed without being inserted.
func hash3TabModel(in []byte, end, noFrom int) (tab []mfPos, inBase int) {
	tab = make([]mfPos, 1<<hcMatchfinderHash3Order)
	for h := range tab {
		tab[h] = matchfinderInitval
	}
	for p := 0; p < end; p++ {
		if p-inBase == matchfinderWindowSize {
			for h, v := range tab {
				tab[h] = mfPos(max(int(v)-matchfinderWindowSize, int(matchfinderInitval)))
			}
			inBase += matchfinderWindowSize
		}
		if p+5 > len(in) || p >= noFrom {
			continue
		}
		h := uint32(0)
		if p > 0 {
			h = lzHash(loadLE32(in, p)&0xFFFFFF, hcMatchfinderHash3Order)
		}
		tab[h] = mfPos(p - inBase)
	}
	return tab, inBase
}

// TestRebuildHash3: after rebuildHash3 over the positions a run passed
// without hash3, a search at end sees in every bucket of hash3_tab what it
// sees after a C run (hash3TabModel: position 0 at hash 0, window slides):
// the same position, or one out of range in both. The returned hash is the
// next search's. The longer inputs pass more than two windows without
// hash3; inserting their positions before the last window would leave
// entries that have wrapped around in mf_pos_t.
func TestRebuildHash3(t *testing.T) {
	r := rand.New(rand.NewPCG(32, 6))
	for _, n := range []int{0, 3, 4, 5, 9, 100, 5000, 32768, 32769, 50000, 65536, 100000, 150000} {
		in := noH3TestInput(r, n)
		for _, from := range []int{0, n / 3, n} {
			for _, end := range []int{from, (from + n) / 2, n} {
				want, inBase := hash3TabModel(in, end, end)
				start, _ := hash3TabModel(in, end, from)
				var got hcMatchfinder
				copy(got.hash3Tab[:], start)
				next := got.rebuildHash3(in, inBase, from, end, 12345)
				wantNext := uint32(12345)
				if n-end >= 4 {
					wantNext = lzHash(loadLE32(in, end)&0xFFFFFF, hcMatchfinderHash3Order)
				}
				cutoff := end - inBase - matchfinderWindowSize
				for h := range want {
					w, g := want[h], got.hash3Tab[h]
					if w != g && (int(w) > cutoff || int(g) > cutoff) {
						t.Fatalf("n %d, from %d, end %d: bucket %d holds %d, want %d (cutoff %d)", n, from, end, h, g, w, cutoff)
					}
				}
				if next != wantNext {
					t.Fatalf("n %d, from %d, end %d: next hash %d, want %d", n, from, end, next, wantNext)
				}
			}
		}
	}
}
