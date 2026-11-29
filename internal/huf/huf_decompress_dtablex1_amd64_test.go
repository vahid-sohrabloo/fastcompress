//go:build amd64 && !appengine && !noasm && !purego && gc

package huf

import (
	"math/rand/v2"
	"testing"
	"unsafe"

	"github.com/vahid-sohrabloo/fastcompress/internal/guardmem"
)

// readX1Both reads the table description src with the Go fill loops and with
// the assembly, into tables that start with the same garbage, and fails t
// unless both return the same and leave the same table. It reports whether
// the description was accepted, and its table log.
func readX1Both(t testing.TB, src []byte, maxTableLog uint) (bool, int) {
	t.Helper()
	read := func(on bool) (*DTable, int, error) {
		dt := new(DTable)
		dt.Init(maxTableLog)
		for i := range dt.x1 {
			dt.x1[i] = uint16(i*31 + 7)
		}
		old := useHufDTableX1Asm
		useHufDTableX1Asm = on
		defer func() { useHufDTableX1Asm = old }()
		n, err := ReadDTableX1(dt, src, 0)
		return dt, n, err
	}
	g, gn, gerr := read(false)
	a, an, aerr := read(true)
	if an != gn || aerr != gerr {
		t.Fatalf("%x: asm (%d, %v), Go (%d, %v)", src, an, aerr, gn, gerr)
	}
	if a.desc != g.desc || a.x1 != g.x1 {
		i := 0
		for ; i < len(a.x1) && a.x1[i] == g.x1[i]; i++ {
		}
		t.Fatalf("%x: tables differ: desc %+v / %+v, first entry %d", src, a.desc, g.desc, i)
	}
	return gerr == nil, int(g.desc.tableLog)
}

// directDescription returns a table description in the direct (4 bits per
// weight) representation: the weights of a random complete prefix code of
// depth at most maxDepth, with unused symbols among them.
func directDescription(rng *rand.Rand, maxDepth int) []byte {
	depths := []int{1, 1}
	for want := 2 + rng.IntN(1+min(120, 1<<maxDepth-2)); len(depths) < want; {
		i := rng.IntN(len(depths))
		if depths[i] >= maxDepth {
			if rng.IntN(8) == 0 {
				break
			}
			continue
		}
		depths[i]++
		depths = append(depths, depths[i])
	}
	deepest := 0
	for _, d := range depths {
		deepest = max(deepest, d)
	}
	var weights []byte
	for _, d := range depths {
		weights = append(weights, byte(deepest+1-d))
	}
	for k := rng.IntN(129 - len(weights)); k > 0; k-- {
		weights = append(weights, 0)
	}
	rng.Shuffle(len(weights), func(i, j int) { weights[i], weights[j] = weights[j], weights[i] })
	// the last weight is implied, and must not be 0
	last := len(weights) - 1
	for weights[last] == 0 {
		last--
	}
	weights = weights[:last]
	if len(weights) == 0 {
		weights = []byte{1}
	}
	src := []byte{byte(127 + len(weights))}
	for i := 0; i < len(weights); i += 2 {
		b := weights[i] << 4
		if i+1 < len(weights) {
			b |= weights[i+1]
		}
		src = append(src, b)
	}
	return src
}

func TestDTableX1AsmEquiv(t *testing.T) {
	if !useHufDTableX1Asm {
		t.Skip("assembly is off")
	}
	rng := rand.New(rand.NewPCG(3, 14))
	logs := map[int]int{}
	for iter := 0; iter < 20000; iter++ {
		src := directDescription(rng, 1+rng.IntN(TableLogMax))
		if ok, log := readX1Both(t, src, uint(TableLogMax-iter&1)); ok {
			logs[log]++
		}
	}
	// Descriptions the compressor writes, with up to 256 symbols.
	wksp := make([]byte, WorkspaceSize)
	for iter := 0; iter < 3000; iter++ {
		data := make([]byte, 64+rng.IntN(8000))
		alphabet := 2 + rng.IntN(255)
		for i := range data {
			data[i] = byte(min(rng.IntN(alphabet), rng.IntN(alphabet)))
		}
		dst := make([]byte, CompressBound(len(data)))
		rep := RepeatNone
		n, err := Compress4XRepeat(dst, data, 255, uint(5+rng.IntN(8)), wksp, nil, &rep, 0)
		if err != nil || n <= 1 {
			continue
		}
		if ok, log := readX1Both(t, dst[:n], TableLogMax); ok {
			logs[log]++
		}
	}
	t.Logf("tables by table log: %v", logs)
	for _, log := range []int{11, 12} {
		if logs[log] == 0 {
			t.Errorf("no table of log %d", log)
		}
	}
}

// TestDTableX1AsmGuard runs the assembly on a table of exactly the size it
// fills, between guard pages, and checks that a table one entry short is
// left to Go (which panics) rather than overrun.
func TestDTableX1AsmGuard(t *testing.T) {
	if !useHufDTableX1Asm {
		t.Skip("assembly is off")
	}
	rng := rand.New(rand.NewPCG(2, 71))
	for iter := 0; iter < 400; iter++ {
		var weights, symbols [SymbolValueMax + 1]byte
		var rankVal [TableLogMax + 1]uint32
		nbSymbols, tableLog, _, err := ReadStats(weights[:], rankVal[:], directDescription(rng, 1+rng.IntN(TableLogMax)))
		if err != nil {
			continue
		}
		size := 1 << tableLog
		var rankStart [16]uint32
		for n, next := 0, uint32(0); n <= int(tableLog); n++ {
			rankStart[n] = next
			next += rankVal[n]
		}
		for _, alloc := range []func(testing.TB, int) []byte{guardmem.After, guardmem.Before} {
			mem := alloc(t, 2*size)
			dt := unsafeUint16s(mem)
			starts := rankStart
			if !fillDTableX1Fits(dt, &rankVal, nbSymbols, tableLog) {
				t.Fatalf("log %d: the exact table does not fit", tableLog)
			}
			fillDTableX1(dt, &weights, &symbols, &rankVal, &starts, nbSymbols, tableLog)

			// The capacity ends with the length: the Go fill could otherwise
			// reslice into the omitted entry. No entry has the value 0xFFFF.
			dt[size-1] = 0xFFFF
			starts = rankStart
			if !panics(func() {
				fillDTableX1(dt[:size-1:size-1], &weights, &symbols, &rankVal, &starts, nbSymbols, tableLog)
			}) {
				t.Fatalf("log %d: filling a short table did not panic", tableLog)
			}
			if dt[size-1] != 0xFFFF {
				t.Fatalf("log %d: the entry after a short table was written", tableLog)
			}
		}
	}
}

// TestDTableX1FitsRejects checks that arguments outside the assembly's
// preconditions do not fit, even with room to spare in the table.
func TestDTableX1FitsRejects(t *testing.T) {
	dt := make([]uint16, 1<<TableLogMax)
	for _, c := range []struct {
		name                string
		rank, count         uint32 // rankVal[rank] = count
		nbSymbols, tableLog uint32
		fits                bool
	}{
		{name: "limits", nbSymbols: SymbolValueMax + 1, tableLog: TableLogMax, fits: true},
		{name: "too many symbols", nbSymbols: SymbolValueMax + 2, tableLog: TableLogMax},
		{name: "table log 0", nbSymbols: 2},
		{name: "table log too large", nbSymbols: 2, tableLog: TableLogMax + 1},
		{name: "counts too large", count: SymbolValueMax + 2, nbSymbols: 2, tableLog: TableLogMax},
		{name: "too many entries", rank: TableLogMax, count: 3, nbSymbols: 3, tableLog: TableLogMax},
	} {
		var rankVal [TableLogMax + 1]uint32
		rankVal[c.rank] = c.count
		if got := fillDTableX1Fits(dt, &rankVal, c.nbSymbols, c.tableLog); got != c.fits {
			t.Errorf("%s: fits = %v, want %v", c.name, got, c.fits)
		}
	}
}

// panics reports whether f panics.
func panics(f func()) (did bool) {
	defer func() { did = recover() != nil }()
	f()
	return false
}

func FuzzDTableX1AsmEquiv(f *testing.F) {
	rng := rand.New(rand.NewPCG(1, 6))
	for i := 1; i <= TableLogMax; i++ {
		f.Add(directDescription(rng, i), false)
	}
	f.Fuzz(func(t *testing.T, src []byte, small bool) {
		maxLog := uint(TableLogMax)
		if small {
			maxLog--
		}
		readX1Both(t, src, maxLog)
	})
}

// unsafeUint16s views b, of even length, as 16-bit table entries.
func unsafeUint16s(b []byte) []uint16 {
	return unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)
}
