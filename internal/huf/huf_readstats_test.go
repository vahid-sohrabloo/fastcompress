package huf

import (
	"math/rand/v2"
	"testing"
)

// readStatsRawRef is ReadStats for a raw (4-bit) header with the single
// histogram of C's loop.
func readStatsRawRef(src []byte) (rank [TableLogMax + 1]uint32, nbSymbols, tableLog uint32, ok bool) {
	oSize := int(src[0]) - 127
	var w [SymbolValueMax + 1]byte
	for n := 0; n < oSize; n += 2 {
		w[n], w[n+1] = src[1+n/2]>>4, src[1+n/2]&15
	}
	var total uint32
	for n := 0; n < oSize; n++ {
		if w[n] > TableLogMax {
			return rank, 0, 0, false
		}
		rank[w[n]]++
		total += (1 << w[n]) >> 1
	}
	if total == 0 {
		return rank, 0, 0, false
	}
	tableLog = uint32(len32(total))
	if tableLog > TableLogMax {
		return rank, 0, 0, false
	}
	rest := (uint32(1) << tableLog) - total
	last := uint32(len32(rest))
	if uint32(1)<<(last-1) != rest {
		return rank, 0, 0, false
	}
	rank[last]++
	if rank[1] < 2 || rank[1]&1 != 0 {
		return rank, 0, 0, false
	}
	return rank, uint32(oSize + 1), tableLog, true
}

func len32(x uint32) int {
	n := 0
	for x != 0 {
		x >>= 1
		n++
	}
	return n
}

// TestReadStatsHistogram checks ReadStats' weight counts against C's single
// histogram on raw headers, including weights above TableLogMax at every
// position of the four-way loop and its tail.
func TestReadStatsHistogram(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for iter := 0; iter < 50000; iter++ {
		oSize := 1 + r.IntN(128)
		src := make([]byte, 1+(oSize+1)/2)
		src[0] = byte(oSize + 127)
		maxW := 1 + r.IntN(8)
		for i := 1; i < len(src); i++ {
			src[i] = byte(r.IntN(maxW+1)<<4 | r.IntN(maxW+1))
		}
		if iter%7 == 0 { // a weight above TableLogMax
			i := 1 + r.IntN(len(src)-1)
			src[i] |= byte(13+r.IntN(3)) << (4 * r.IntN(2))
		}
		wantRank, wantNb, wantLog, wantOK := readStatsRawRef(src)
		var hw [SymbolValueMax + 1]byte
		var rank [TableLogMax + 1]uint32
		nb, log, size, err := ReadStats(hw[:], rank[:], src)
		if (err == nil) != wantOK {
			t.Fatalf("src %x: err %v, want ok %v", src, err, wantOK)
		}
		if err != nil {
			continue
		}
		if nb != wantNb || log != wantLog || size != len(src) || rank != wantRank {
			t.Fatalf("src %x: got %d %d %d %v, want %d %d %d %v", src, nb, log, size, rank, wantNb, wantLog, len(src), wantRank)
		}
	}
}
