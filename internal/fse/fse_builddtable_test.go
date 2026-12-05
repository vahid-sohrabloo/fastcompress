package fse

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// buildDTableRef is buildDTable with the general spread loop for every
// table, the form the fast spread must match.
func buildDTableRef(norm []int16, maxSV, tableLog uint32) ([]decodeEntry, error) {
	tableSize := uint32(1) << tableLog
	highThreshold := tableSize - 1
	td := make([]decodeEntry, tableSize)
	var symbolNext [maxSymbolValue + 1]uint16
	for s := uint32(0); s <= maxSV; s++ {
		if norm[s] == -1 {
			td[highThreshold].symbol = byte(s)
			highThreshold--
			symbolNext[s] = 1
		} else {
			symbolNext[s] = uint16(norm[s])
		}
	}
	if err := spreadSymbols(td, norm, maxSV+1, tableSize-1, tableSize>>1+tableSize>>3+3, highThreshold); err != nil {
		return nil, err
	}
	for u := range td {
		symbol := td[u].symbol
		nextState := uint32(symbolNext[symbol])
		symbolNext[symbol]++
		nb := tableLog - uint32(len32(nextState)-1)
		td[u] = decodeEntry{newState: uint16(nextState<<nb - tableSize), symbol: symbol, nbBits: byte(nb)}
	}
	return td, nil
}

func len32(x uint32) int {
	n := 0
	for x != 0 {
		x >>= 1
		n++
	}
	return n
}

// TestBuildDTableFastSpread checks the spread of tables without lowprob
// symbols (up to 64 cells) against the general loop, for random counts.
func TestBuildDTableFastSpread(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for iter := 0; iter < 20000; iter++ {
		tableLog := uint32(5 + r.IntN(3)) // 5..7: 7 takes the general loop
		tableSize := 1 << tableLog
		maxSV := uint32(1 + r.IntN(20))
		var norm [maxSymbolValue + 1]int16
		left := tableSize
		for s := uint32(0); s < maxSV && left > 0; s++ {
			v := r.IntN(left + 1)
			if r.IntN(4) == 0 {
				v = 0
			}
			norm[s] = int16(v)
			left -= v
		}
		norm[maxSV] = int16(left)
		if iter%11 == 3 { // counts that miss the table size: an error or the old wrap
			norm[r.IntN(int(maxSV)+1)] += int16(r.IntN(5) - 2)
		}
		if iter%5 == 0 { // some lowprob symbols: the general loop
			for s := uint32(0); s <= maxSV; s++ {
				if norm[s] == 1 && r.IntN(2) == 0 {
					norm[s] = -1
				}
			}
		}
		want, wantErr := buildDTableRef(norm[:], maxSV, tableLog)
		var dt dTable
		err := buildDTable(&dt, norm[:], maxSV, tableLog)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("norm %v log %d: err %v, want %v", norm[:maxSV+1], tableLog, err, wantErr)
		}
		if err == nil && !slices.Equal(dt.table, want) {
			t.Fatalf("norm %v log %d: table differs", norm[:maxSV+1], tableLog)
		}
	}
}

// TestBuildDTableShortCounts checks that counts short of the table size
// with no lowprob symbol are rejected through the fast path's fallback, and
// that a table below MinTableLog keeps the general loop's result.
func TestBuildDTableShortCounts(t *testing.T) {
	norm := [maxSymbolValue + 1]int16{20, 11}
	var dt dTable
	if err := buildDTable(&dt, norm[:], 1, 5); err != ErrGeneric {
		t.Errorf("short counts: %v, want %v", err, ErrGeneric)
	}
	tiny := [maxSymbolValue + 1]int16{1, 0}
	want, _ := buildDTableRef(tiny[:], 1, 0)
	if err := buildDTable(&dt, tiny[:], 1, 0); err != nil || !slices.Equal(dt.table, want) {
		t.Errorf("tableLog 0: %v %v, want %v", err, dt.table, want)
	}
}

// TestSpreadInOrderRejects checks that counts which are negative or do not
// sum to the table size leave the table to the general loop.
func TestSpreadInOrderRejects(t *testing.T) {
	var spread [1<<MaxTableLogForHuffHeader + 8]byte
	for _, c := range []struct {
		name string
		norm []int16
		ok   bool
	}{
		{"exact", []int16{20, 12}, true},
		{"negative", []int16{-2, 32}, false},
		{"over", []int16{20, 13}, false},
		{"short", []int16{20, 11}, false},
	} {
		if got := spreadInOrder(&spread, c.norm, uint32(len(c.norm)), 32); got != c.ok {
			t.Errorf("%s: %v, want %v", c.name, got, c.ok)
		}
	}
}
