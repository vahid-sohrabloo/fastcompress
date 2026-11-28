//go:build amd64 && !appengine && !noasm && !purego && gc

package huf

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useHufDTableX1Asm selects the assembly sort and fill of the single-symbol
// decoding table (baseline amd64).
var useHufDTableX1Asm bool

func init() {
	cpu.RegisterAsm("huf.fillDTableX1", &useHufDTableX1Asm, func() bool { return true })
}

// fillDTableX1Asm is fillDTableX1Go. It stores each table entry run with
// 16-, 32-, 64- or 128-bit stores. Preconditions (checked by
// fillDTableX1Fits): nbSymbols <= 256, 1 <= tableLog <= TableLogMax, the
// counts rankVal[0..tableLog] add up to at most 256, and dt has room for
// rankVal[w] << (w-1) entries of every weight w in 1..tableLog.
//
//go:noescape
func fillDTableX1Asm(dt *uint16, huffWeight, symbols *byte, rankVal, rankStart *uint32, nbSymbols, tableLog uint)

// fillDTableX1Fits reports whether the arguments meet fillDTableX1Asm's
// preconditions.
func fillDTableX1Fits(dt []uint16, rankVal *[TableLogMax + 1]uint32, nbSymbols, tableLog uint32) bool {
	if nbSymbols > SymbolValueMax+1 || tableLog-1 > TableLogMax-1 {
		return false
	}
	symbols, entries := uint64(rankVal[0]), uint64(0)
	for w := uint32(1); w <= tableLog; w++ {
		symbols += uint64(rankVal[w&0xF])
		entries += uint64(rankVal[w&0xF]) << (w - 1)
	}
	return symbols <= SymbolValueMax+1 && entries <= uint64(len(dt))
}

// fillDTableX1 is fillDTableX1Go, in assembly when it is on.
func fillDTableX1(dt []uint16, huffWeight, symbols *[SymbolValueMax + 1]byte, rankVal *[TableLogMax + 1]uint32,
	rankStart *[16]uint32, nbSymbols, tableLog uint32) {
	if !useHufDTableX1Asm || len(dt) == 0 || !fillDTableX1Fits(dt, rankVal, nbSymbols, tableLog) {
		fillDTableX1Go(dt, huffWeight, symbols, rankVal, rankStart, nbSymbols, tableLog)
		return
	}
	fillDTableX1Asm(&dt[0], &huffWeight[0], &symbols[0], &rankVal[0], &rankStart[0], uint(nbSymbols), uint(tableLog))
}
