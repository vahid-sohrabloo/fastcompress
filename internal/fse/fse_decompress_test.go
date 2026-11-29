package fse

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
)

// randomNorm returns a normalized distribution over maxSymbol+1 symbols at
// tableLog, built by the encoder from random counts (some zero).
func randomNorm(t *testing.T, r *rand.Rand, maxSymbol uint, tableLog *uint) []int16 {
	t.Helper()
	count := make([]uint32, maxSymbol+1)
	total := 0
	for i := range count {
		if r.IntN(4) != 0 {
			count[i] = uint32(r.IntN(1000))
		}
		total += int(count[i])
	}
	count[maxSymbol] += 1 // keep maxSymbol present
	count[0] += 1
	total += 2
	*tableLog = OptimalTableLog(*tableLog, total, maxSymbol)
	norm := make([]int16, maxSymbol+1)
	if _, err := NormalizeCount(norm, *tableLog, count, total, maxSymbol, total >= 2048); err != nil {
		t.Fatal(err)
	}
	return norm
}

// TestReadNCountRoundTrip checks ReadNCount against WriteNCount: the
// normalized counts, maxSymbol, tableLog and the header size, also for
// headers shorter than 8 bytes and with trailing data.
func TestReadNCountRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 2000; i++ {
		maxSymbol := uint(r.IntN(255) + 1)
		tableLog := uint(MinTableLog + r.IntN(MaxTableLog-MinTableLog+1))
		norm := randomNorm(t, r, maxSymbol, &tableLog)
		buf := make([]byte, NCountWriteBound(maxSymbol, tableLog))
		n, err := WriteNCount(buf, norm, maxSymbol, tableLog)
		if err != nil {
			t.Fatal(err)
		}
		hdr := append(buf[:n:n], bytes.Repeat([]byte{0xA5}, r.IntN(3)*7)...)
		var got [256]int16
		gotMax := uint(255)
		gotLog, size, err := ReadNCount(got[:], &gotMax, hdr)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if size != n || gotMax != maxSymbol || gotLog != tableLog {
			t.Fatalf("case %d: size %d max %d log %d, want %d %d %d", i, size, gotMax, gotLog, n, maxSymbol, tableLog)
		}
		for s := range got {
			want := int16(0)
			if uint(s) <= maxSymbol {
				want = norm[s]
			}
			if got[s] != want {
				t.Fatalf("case %d: norm[%d] = %d, want %d", i, s, got[s], want)
			}
		}
		// A too small maxSymbolValue is an error.
		small := maxSymbol - 1
		if _, _, err := ReadNCount(got[:], &small, hdr); err == nil && norm[maxSymbol] != 0 {
			t.Fatalf("case %d: maxSymbol %d accepted", i, maxSymbol-1)
		}
	}
	// Truncated headers fail.
	var got [256]int16
	m := uint(255)
	if _, _, err := ReadNCount(got[:], &m, nil); err == nil {
		t.Fatal("empty header accepted")
	}
}

// TestDecompressWkspRoundTrip decodes what Compress2 encodes.
func TestDecompressWkspRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < 500; i++ {
		n := 2 + r.IntN(300)
		alpha := 2 + r.IntN(16)
		src := make([]byte, n)
		for j := range src {
			// skewed distribution so FSE compresses
			src[j] = byte(min(r.IntN(alpha), r.IntN(alpha)))
		}
		dst := make([]byte, n+512)
		c, err := Compress2(dst, src, 255, 6)
		if err != nil {
			t.Fatal(err)
		}
		if c <= 1 {
			continue // not compressible or RLE
		}
		out := make([]byte, n+16)
		d, err := DecompressWksp(out, dst[:c], 6, DecompressWkspSizeU32(6, maxSymbolValue))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if !bytes.Equal(out[:d], src) {
			t.Fatalf("case %d: round trip mismatch", i)
		}
	}
}

// TestDecompressWkspSizeU32 pins FSE_DECOMPRESS_WKSP_SIZE_U32 at the
// HUF_readStats budget, (6, HUF_TABLELOG_MAX-1) = 219 U32, and at its
// limits: tableLog 6 fits maxSymbolValue 11, tableLog 5 fits 91.
func TestDecompressWkspSizeU32(t *testing.T) {
	const budget = 219
	if got := DecompressWkspSizeU32(6, 11); got != budget {
		t.Fatalf("(6, 11) = %d, want %d", got, budget)
	}
	if DecompressWkspSizeU32(6, 12) <= budget || DecompressWkspSizeU32(5, 91) > budget || DecompressWkspSizeU32(5, 92) <= budget {
		t.Fatal("budget limits differ from C")
	}
}

// TestReadNCountLongZeroRun reads headers that end in a run of zero counts
// long enough to need many repeat codes within the last bytes.
func TestReadNCountLongZeroRun(t *testing.T) {
	const tableLog = MinTableLog
	for last := uint(40); last <= maxSymbolValue; last++ {
		norm := make([]int16, last+1)
		norm[0], norm[last] = (1<<tableLog)-1, 1
		buf := make([]byte, NCountWriteBound(last, tableLog))
		n, err := WriteNCount(buf, norm, last, tableLog)
		if err != nil {
			t.Fatal(err)
		}
		var got [maxSymbolValue + 1]int16
		gotMax := uint(maxSymbolValue)
		gotLog, size, err := ReadNCount(got[:], &gotMax, buf[:n])
		if err != nil {
			t.Fatalf("last symbol %d: %v", last, err)
		}
		if size != n || gotMax != last || gotLog != tableLog || !slices.Equal(got[:last+1], norm) {
			t.Fatalf("last symbol %d: size %d max %d log %d, want %d %d %d", last, size, gotMax, gotLog, n, last, tableLog)
		}
	}
}

// TestBuildDTableRejects checks the limits buildDTable enforces.
func TestBuildDTableRejects(t *testing.T) {
	for _, c := range []struct {
		name            string
		second          int16 // norm[1]; norm[0] is 16
		maxSV, tableLog uint32
		want            error
	}{
		{"valid", 16, 1, 5, nil},
		{"maxSymbol too large", 16, maxSymbolValue + 1, 5, ErrMaxSymbolTooLarge},
		{"tableLog too large", 16, 1, MaxTableLog + 1, ErrTableLogTooLarge},
		{"counts short of the table", 15, 1, 5, ErrGeneric},
	} {
		norm := [maxSymbolValue + 1]int16{16, c.second}
		var dt dTable
		if err := buildDTable(&dt, norm[:], c.maxSV, c.tableLog); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// TestDecompressWkspLimits checks that a table above maxLog or above the
// workspace budget is rejected.
func TestDecompressWkspLimits(t *testing.T) {
	src := bytes.Repeat([]byte("aaaaaaaabbbbcccdde"), 40)
	buf := make([]byte, len(src)+512)
	n, err := Compress2(buf, src, 255, 6)
	if err != nil || n <= 1 {
		t.Fatalf("compress: %d, %v", n, err)
	}
	var norm [maxSymbolValue + 1]int16
	maxSV := uint(maxSymbolValue)
	log, _, err := ReadNCount(norm[:], &maxSV, buf[:n])
	if err != nil {
		t.Fatal(err)
	}
	need := DecompressWkspSizeU32(log, maxSV)
	out := make([]byte, len(src))
	if d, err := DecompressWksp(out, buf[:n], log, need); err != nil || !bytes.Equal(out[:d], src) {
		t.Fatalf("at the limits: %d bytes, %v", d, err)
	}
	if _, err := DecompressWksp(out, buf[:n], log-1, need); !errors.Is(err, ErrTableLogTooLarge) {
		t.Errorf("maxLog %d: %v", log-1, err)
	}
	if _, err := DecompressWksp(out, buf[:n], log, need-1); !errors.Is(err, ErrTableLogTooLarge) {
		t.Errorf("workspace one short: %v", err)
	}
}
