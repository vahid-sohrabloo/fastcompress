package deflate

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
	"github.com/vahid-sohrabloo/fastcompress/internal/guardmem"
)

// biasTestInput returns n bytes with matches at all distances: pieces of
// earlier output and of a shared pool (so that successive inputs have much
// in common), and random bytes of a small alphabet.
func biasTestInput(r *rand.Rand, pool []byte, n int) []byte {
	b := make([]byte, 0, n)
	for len(b) < n {
		l := 1 + r.IntN(40)
		switch r.IntN(4) {
		case 0:
			for range l {
				b = append(b, byte('a'+r.IntN(6)))
			}
		case 1:
			if len(b) > 0 {
				p := r.IntN(len(b))
				for i := 0; i < l; i++ {
					b = append(b, b[p+i%(len(b)-p)])
				}
				break
			}
			fallthrough
		default:
			p := r.IntN(len(pool) - l)
			b = append(b, pool[p:p+l]...)
		}
	}
	return b[:n]
}

// TestHcBiasMatchesUnbiased: levels 2..9 on a reused compressor, whose small
// inputs are run biased (matchfinder_bias.go), give the output of the Go
// loops (never biased) for every input of a long series: inputs repeated
// (the hash tables then hold the same positions of the last run, below the
// bias), inputs sharing most of their bytes, lengths around hcBiasMax and
// around the sparse-reset and rows limits, biases that end exactly at
// MATCHFINDER_WINDOW_SIZE, and larger inputs in between (not biased, with
// and without a window slide). The inputs sit flush against a guard page,
// after their end and before their start in turn. After every run the hash
// table entries are below the bound the next bias is taken from.
func TestHcBiasMatchesUnbiased(t *testing.T) {
	const maxIn = 80 << 10
	inAfter := guardmem.After(t, maxIn)
	inBefore := guardmem.Before(t, maxIn)
	r := rand.New(rand.NewPCG(7, 41))
	pool := make([]byte, 600)
	for i := range pool {
		pool[i] = byte(r.IntN(256))
	}
	sizes := []int{4096, 4096, 4096, 4096, 4096, 4096, 4096, 4096, 4096, hcBiasMax, hcBiasMax, hcBiasMax, hcBiasMax,
		hcBiasMax, hcBiasMax + 1, 1, 60, 300, hcSparseClearMax, hcSparseClearMax + 1, 40000, 5000, 5000, 70000, 3000,
		hcBiasMax - 1, hcBiasMax - 1, hcBiasMax - 1, hcBiasMax - 1, 6, 0}
	rounds := 150
	if testing.Short() {
		rounds = 40
	}
	for level := 2; level <= 9; level++ {
		c := mustCompressor(t, level)
		ref := mustCompressor(t, level)
		dst := make([]byte, c.CompressBound(maxIn))
		refDst := make([]byte, len(dst))
		var last []byte
		biased := 0
		for i := 0; i < rounds+len(sizes); i++ {
			var n int
			if i < len(sizes) {
				n = sizes[i]
			} else if n = r.IntN(hcBiasMax + 600); r.IntN(25) == 0 {
				n = r.IntN(maxIn)
			}
			data := biasTestInput(r, pool, n)
			if len(last) > 0 && r.IntN(3) == 0 { // the last input again, or its start
				data = last[:min(len(last), max(n, 1))]
			}
			last = data
			in := inAfter[maxIn-len(data):]
			if i%2 == 1 {
				in = inBefore[:len(data):len(data)]
			}
			copy(in, data)
			var want int
			withDeflateAsm(false, func() { want = ref.Compress(refDst, data) })
			got := c.Compress(dst, in)
			if got != want || !bytes.Equal(dst[:got], refDst[:want]) {
				t.Fatalf("level %d, input %d (%d bytes): output differs from the Go loop's (%d vs %d bytes)", level, i,
					len(data), got, want)
			}
			pg := c.pg
			if pg.hcLeft != 0 || pg.rowLeft != 0 {
				biased++
			}
			if !hcBiasAsm && (pg.hcLeft != 0 || pg.rowLeft != 0) {
				t.Fatalf("level %d: a biased run without the assembly loops", level)
			}
			checkBiasBound(t, level, i, pg.hcMf.hash3Tab[:], pg.hcMf.hash4Tab[:], pg.hcLeft)
			if pg.rowMf != nil {
				checkBiasBound(t, level, i, pg.rowMf.hash3Tab[:], pg.rowMf.hash4Tab[:], pg.rowLeft)
			}
		}
		if hcBiasAsm && biased < rounds/2 {
			t.Fatalf("level %d: only %d runs left a bias", level, biased)
		}
	}
}

// checkBiasBound fails if a hash table entry is not below
// MATCHFINDER_WINDOW_SIZE - left (left 0: no bound).
func checkBiasBound(t *testing.T, level, input int, hash3, hash4 []mfPos, left int) {
	t.Helper()
	if left == 0 {
		return
	}
	for _, tab := range [][]mfPos{hash3, hash4} {
		for _, v := range tab {
			if int(v) >= matchfinderWindowSize-left {
				t.Fatalf("level %d, input %d: hash table entry %d with %d positions left", level, input, v, left)
			}
		}
	}
}

// TestHcBiasMatchLibdeflate: levels 2..9 on a reused compressor give
// libdeflate's output for every input of a series of small inputs (biased
// runs with the assembly loops): generated inputs with much in common, and,
// where the Silesia corpus is present, the first 64 KiB of each file in
// pieces of 4 KiB and of 1500 bytes.
func TestHcBiasMatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	r := rand.New(rand.NewPCG(8, 42))
	pool := make([]byte, 600)
	for i := range pool {
		pool[i] = byte(r.IntN(256))
	}
	var inputs [][]byte
	count := 120
	if testing.Short() {
		count = 30
	}
	for i := range count {
		data := biasTestInput(r, pool, r.IntN(hcBiasMax+1))
		if i > 0 && r.IntN(3) == 0 {
			last := inputs[i-1]
			data = last[:min(len(last), len(data)+1)]
		}
		inputs = append(inputs, data)
	}
	files, _ := filepath.Glob(filepath.Join("..", "..", "bench", "corpus", "silesia", "*"))
	if testing.Short() && len(files) > 3 {
		files = files[:3]
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b = b[:min(len(b), 64<<10)]
		for _, piece := range []int{4096, 1500} {
			for p := 0; p < len(b); p += piece {
				inputs = append(inputs, b[p:min(p+piece, len(b))])
			}
		}
	}
	for level := 2; level <= 9; level++ {
		recs := make([]ldBatchRec, len(inputs))
		for i, data := range inputs {
			recs[i] = ldBatchRec{level: level, capBytes: -1, data: data}
		}
		want := ldCompressBatch(t, recs)
		c := mustCompressor(t, level)
		dst := make([]byte, c.CompressBound(hcBiasMax))
		for i, data := range inputs {
			if got := dst[:c.Compress(dst, data)]; !bytes.Equal(got, want[i]) {
				t.Fatalf("level %d, input %d (%d bytes): output differs from libdeflate's (%d vs %d bytes)", level, i,
					len(data), len(got), len(want[i]))
			}
		}
	}
}
